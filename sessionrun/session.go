// Package sessionrun drives one session headless: create or resume the
// conversation, run the prompt through the agent, emit the run's events, and
// persist the transcript and the trajectory at the end. It is the seam below the
// service's transport (docs/service-mode.md, S1), so a service, an IDE adapter or
// a test drives a run without the TUI.
package sessionrun

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/types"
)

// Request is one run: which session to create or resume, what to ask, and the
// boundary the run may write under.
type Request struct {
	// SessionID resumes an existing session. Empty creates one named
	// API-<YYYYMMDD-HHMMSS>-<4 hex> in the store's directory.
	SessionID string
	// Prompt is the text submitted. It must not be empty.
	Prompt string
	// Mode is "build" (the default) or "plan"; anything else is refused before
	// a session or an agent exists.
	Mode string
	// ProjectRoot is the run's one writable root. Empty uses this process's
	// working directory. The request cannot widen the boundary after the run
	// starts: the policy is frozen onto the run's context.
	ProjectRoot string
	// Grants are directories added to the run's writable roots for this run
	// only, already canonical and approved by the caller's own policy (the
	// service validates them against its operator roots before they arrive).
	Grants []string
}

// Observer receives a run's stream. Tool events arrive from the tool-execution
// goroutines, so a consumer that appends to shared state has to serialize the
// calls itself.
type Observer struct {
	Text      func(text string)
	Reasoning func(text string)
	Tool      func(event types.RunEvent)
	Usage     func(usage types.Usage)
	Cost      func(event types.CostEvent)
	// Start is called once the session and the agent exist, before the first
	// provider call, with what a client needs to label the run.
	Start func(info RunInfo)
}

// RunInfo names a run that is starting: the session it belongs to, the boundary
// it may write under, and the model that will answer.
type RunInfo struct {
	SessionID   string
	Mode        string // "build" or "plan", the request's spelling
	ProjectRoot string
	Provider    string
	Model       string
	Grants      []string
}

// Result is one finished run: the agent's answer, stop reason and steps, and the
// session the run belongs to (created for this run, or resumed).
type Result struct {
	agent.RunResult
	SessionID string
}

// callbacks renders the observer as the agent's stream callbacks. The result is
// never nil, which is also what keeps a headless run from printing its answer to
// the process's stdout.
func (o Observer) callbacks() *types.StreamCallbacks {
	cb := &types.StreamCallbacks{}
	if o.Text != nil {
		cb.OnTextDelta = o.Text
	}
	if o.Reasoning != nil {
		cb.OnReasoningDelta = o.Reasoning
	}
	if o.Tool != nil {
		cb.OnRunEvent = o.Tool
	}
	if o.Usage != nil {
		cb.OnUsage = o.Usage
	}
	if o.Cost != nil {
		cb.OnCost = o.Cost
	}
	return cb
}

// Session runs requests against one session store. The agent is built per run by
// the factory, because a run's history, callbacks and run id all live on the
// agent.
type Session struct {
	store    *session.Store
	newAgent func() *agent.Agent
	now      func() time.Time
}

// New returns a runner for store, building each run's agent with newAgent.
func New(store *session.Store, newAgent func() *agent.Agent) *Session {
	return &Session{store: store, newAgent: newAgent, now: time.Now}
}

// Run creates or resumes the session, runs the prompt, and persists the
// transcript. A cancelled run reports cancelled and persists what the agent had
// already recorded; the turn it was in the middle of is not in the transcript,
// which is the TUI's behaviour too.
func (s *Session) Run(ctx context.Context, req Request, obs Observer) (Result, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return Result{}, fmt.Errorf("sessionrun: empty prompt")
	}
	policy, err := policyFor(req)
	if err != nil {
		return Result{}, err
	}
	sess, err := s.loadOrCreate(req.SessionID)
	if err != nil {
		return Result{}, err
	}

	ag := s.newAgent()
	if ag == nil {
		return Result{}, fmt.Errorf("sessionrun: the agent factory returned nil")
	}
	ag.SessionStore = sess
	// A new session starts from an empty context even when the agent object is
	// reused; a resumed one from its transcript.
	ag.History = agent.HistoryFromSession(sess.Messages)
	ag.StreamCallbacks = obs.callbacks()

	ctx = types.WithSandboxPolicy(ctx, policy)
	if obs.Start != nil {
		obs.Start(RunInfo{
			SessionID:   sess.ID,
			Mode:        requestMode(req.Mode),
			ProjectRoot: policy.ProjectRoot,
			Provider:    providerName(ag),
			Model:       modelName(ag),
			Grants:      append([]string(nil), req.Grants...),
		})
	}
	result, runErr := ag.RunWithOutcome(ctx, req.Prompt, nil)

	// The agent flushes after every completed turn; this flush is what leaves a
	// session on disk for a run that ended before one (a cancel, a provider
	// error). A run error stays the reported one.
	if err := sess.Flush(); err != nil && runErr == nil {
		return Result{RunResult: result, SessionID: sess.ID}, fmt.Errorf("sessionrun: flush session: %w", err)
	}
	return Result{RunResult: result, SessionID: sess.ID}, runErr
}

// requestMode normalises the request's mode spelling for the start callback.
func requestMode(mode string) string {
	if mode == "" {
		return "build"
	}
	return mode
}

// providerName is the route the agent answers through, for the run's label.
func providerName(ag *agent.Agent) string {
	if ag.Provider == nil {
		return ""
	}
	return ag.Provider.Name()
}

// modelName is the model the agent will ask for, empty when it follows the
// provider's default.
func modelName(ag *agent.Agent) string {
	if ag.Config == nil {
		return ""
	}
	return ag.Config.Model
}

// loadOrCreate returns the session to run against: the file for a resume, a new
// session named API-<stamp>-<4 hex> otherwise.
func (s *Session) loadOrCreate(id string) (*session.Session, error) {
	if id != "" {
		sess, err := s.store.Load(id)
		if err != nil {
			return nil, fmt.Errorf("sessionrun: load session %q: %w", id, err)
		}
		return sess, nil
	}
	return s.store.Create(s.newID()), nil
}

// newID names a new session. The random suffix keeps two runs started in one
// second apart; the TUI's timestamp ids do not need it because a person starts
// one at a time.
func (s *Session) newID() string {
	stamp := s.now().Format("20060102-150405")
	var suffix [2]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		// A collision would overwrite a transcript, so a failed read falls back
		// to a value that still differs within a second rather than to a shared
		// name.
		return fmt.Sprintf("API-%s-%06d", stamp, s.now().Nanosecond()%1000000)
	}
	return fmt.Sprintf("API-%s-%s", stamp, hex.EncodeToString(suffix[:]))
}

// policyFor freezes the request into the run's sandbox policy. The project root
// is canonical before it is frozen: Seatbelt and the path fence both match the
// path the kernel resolves.
func policyFor(req Request) (types.SandboxPolicy, error) {
	mode := types.SandboxWorkspaceWrite
	switch req.Mode {
	case "", "build":
	case "plan":
		mode = types.SandboxReadOnly
	default:
		return types.SandboxPolicy{}, fmt.Errorf("sessionrun: unknown mode %q", req.Mode)
	}

	root := req.ProjectRoot
	if root == "" {
		wd, err := os.Getwd()
		if err != nil {
			return types.SandboxPolicy{}, fmt.Errorf("sessionrun: working directory: %w", err)
		}
		root = wd
	}
	resolved, err := canonicalRoot(root)
	if err != nil {
		return types.SandboxPolicy{}, err
	}

	policy := types.SandboxPolicy{
		Mode:        mode,
		ProjectRoot: resolved,
		Source:      "sessionrun",
	}
	if mode == types.SandboxWorkspaceWrite {
		policy.Roots = []string{resolved}
		for _, grant := range req.Grants {
			canonical, err := canonicalRoot(grant)
			if err != nil {
				return types.SandboxPolicy{}, err
			}
			if canonical != resolved {
				policy.Roots = append(policy.Roots, canonical)
			}
		}
	}
	return policy, nil
}

func canonicalRoot(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("sessionrun: project root %q: %w", root, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("sessionrun: project root %q: %w", root, err)
	}
	return resolved, nil
}
