package sessionrun

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/types"
)

// factory builds one agent per run, the way a service composes a run: the
// provider and the tool set are fixed, the run's state is not.
func factory(provider agent.LLMProvider, tools ...agent.Tool) func() *agent.Agent {
	return func() *agent.Agent {
		ag := agent.New(provider)
		ag.MaxSteps = 5
		for _, tool := range tools {
			ag.AddTool(tool)
		}
		return ag
	}
}

func echoTool() agent.Tool {
	return agent.Tool{
		Name:        "echo",
		Description: "echo the argument back",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		Execute: func(context.Context, map[string]any) (string, error) {
			return "echoed", nil
		},
	}
}

// TestRunCreatesTheSessionAndEmitsItsEvents is S1's happy path: a run without a
// session id creates one, streams its text and tool events, and leaves the
// transcript on disk.
func TestRunCreatesTheSessionAndEmitsItsEvents(t *testing.T) {
	store := session.NewStore(t.TempDir())
	calls := 0
	provider := &agent.MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		calls++
		if calls == 1 {
			return &types.ChatResponse{ToolCalls: []types.ToolCall{{ID: "call_1", Name: "echo", Arguments: `{}`}}}, nil
		}
		if req.StreamCallbacks != nil && req.StreamCallbacks.OnTextDelta != nil {
			req.StreamCallbacks.OnTextDelta("hello")
		}
		return &types.ChatResponse{Content: "hello"}, nil
	}}

	var mu sync.Mutex
	var events []types.RunEvent
	text := ""
	s := New(store, factory(provider, echoTool()))

	result, err := s.Run(context.Background(), Request{Prompt: "hi"}, Observer{
		Text: func(delta string) { text += delta },
		Tool: func(event types.RunEvent) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, event)
		},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Answer != "hello" || result.Stop != types.RunStopFinal {
		t.Fatalf("result = %+v, want the final answer", result)
	}
	if text != "hello" {
		t.Fatalf("streamed text = %q, want %q", text, "hello")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 3 {
		t.Fatalf("events = %+v, want tool.call, tool.result and step.done", events)
	}
	if events[0].Type != types.RunEventToolCall || events[0].CallID != "call_1" || events[0].Index != 0 {
		t.Fatalf("first event = %+v, want the call for call_1", events[0])
	}
	if events[1].Type != types.RunEventToolResult || events[1].Status != types.RunStatusOK {
		t.Fatalf("second event = %+v, want an ok result", events[1])
	}
	if events[2].Type != types.RunEventStepDone || events[2].Step != 0 {
		t.Fatalf("third event = %+v, want the step boundary", events[2])
	}

	infos := store.List()
	if len(infos) != 1 {
		t.Fatalf("sessions = %d, want the one this run created", len(infos))
	}
	if !regexp.MustCompile(`^API-\d{8}-\d{6}-[0-9a-f]{4}$`).MatchString(infos[0].ID) {
		t.Fatalf("session id = %q, want API-<stamp>-<4 hex>", infos[0].ID)
	}
	saved, err := store.Load(infos[0].ID)
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	if len(saved.Messages) != 2 || saved.Messages[0].Role != types.RoleUser || saved.Messages[1].Content != "hello" {
		t.Fatalf("transcript = %+v, want the one exchange", saved.Messages)
	}
}

// TestRunResumesASession is the other half of "create or resume": the model
// context is rebuilt from the file and the new turn is appended to it.
func TestRunResumesASession(t *testing.T) {
	store := session.NewStore(t.TempDir())
	prior := store.Create("API-20260101-000000-abcd")
	prior.Append(types.Message{Role: types.RoleUser, Content: "earlier question"})
	prior.Append(types.Message{Role: types.RoleAssistant, Content: "earlier answer"})
	if err := prior.Flush(); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	var seen []types.Message
	sent := make(chan struct{}, 1)
	provider := &agent.MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		seen = append([]types.Message(nil), req.Messages...)
		sent <- struct{}{}
		return &types.ChatResponse{Content: "new answer"}, nil
	}}

	s := New(store, factory(provider))
	if _, err := s.Run(context.Background(), Request{SessionID: prior.ID, Prompt: "next question"}, Observer{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	<-sent

	var history []string
	for _, msg := range seen {
		history = append(history, msg.Content)
	}
	joined := strings.Join(history, "\n")
	for _, want := range []string{"earlier question", "earlier answer", "next question"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("the request did not carry %q; messages were:\n%s", want, joined)
		}
	}

	saved, err := store.Load(prior.ID)
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	if len(saved.Messages) != 4 {
		t.Fatalf("messages = %d, want the two prior plus the new exchange", len(saved.Messages))
	}
	if saved.Messages[2].Content != "next question" || saved.Messages[3].Content != "new answer" {
		t.Fatalf("appended turn = %+v", saved.Messages[2:])
	}
}

// TestRunFreezesTheRequestIntoTheSandboxPolicy pins the per-run boundary: one
// project root, the mode the request asked for, and a refusal (rather than a
// silent default) for anything else.
func TestRunFreezesTheRequestIntoTheSandboxPolicy(t *testing.T) {
	root := t.TempDir()
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}

	var got types.SandboxPolicy
	var present bool
	provider := &agent.MockProvider{ChatFunc: func(ctx context.Context, _ types.ChatRequest) (*types.ChatResponse, error) {
		got, present = types.SandboxPolicyFrom(ctx)
		return &types.ChatResponse{Content: "ok"}, nil
	}}
	store := session.NewStore(t.TempDir())
	s := New(store, factory(provider))

	if _, err := s.Run(context.Background(), Request{Prompt: "hi", ProjectRoot: root}, Observer{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !present {
		t.Fatal("the run's context carried no sandbox policy")
	}
	if got.Mode != types.SandboxWorkspaceWrite || got.ProjectRoot != resolved || len(got.Roots) != 1 || got.Roots[0] != resolved {
		t.Fatalf("policy = %+v, want workspace-write rooted at %s", got, resolved)
	}

	// Plan mode narrows instead of asking for approvals.
	if _, err := s.Run(context.Background(), Request{Prompt: "hi", Mode: "plan", ProjectRoot: root}, Observer{}); err != nil {
		t.Fatalf("plan run: %v", err)
	}
	if got.Mode != types.SandboxReadOnly || len(got.Roots) != 0 {
		t.Fatalf("plan policy = %+v, want read-only with no writable roots", got)
	}

	// An unknown mode is refused before a session is created.
	before := len(store.List())
	if _, err := s.Run(context.Background(), Request{Prompt: "hi", Mode: "yolo", ProjectRoot: root}, Observer{}); err == nil {
		t.Fatal("an unknown mode was accepted")
	}
	if after := len(store.List()); after != before {
		t.Fatalf("a refused request created %d session(s)", after-before)
	}
}

// TestRunCancelReportsCancelled pins the cancellation path end to end: the
// caller's context stops the run, the result says cancelled, and the session the
// run created is still on disk.
func TestRunCancelReportsCancelled(t *testing.T) {
	store := session.NewStore(t.TempDir())
	trajDir := t.TempDir()
	started := make(chan struct{})
	var once sync.Once
	provider := &agent.MockProvider{ChatFunc: func(ctx context.Context, _ types.ChatRequest) (*types.ChatResponse, error) {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	build := factory(provider)
	s := New(store, func() *agent.Agent {
		ag := build()
		ag.Trajectory = agent.NewTrajectory(trajDir, agent.TrajectoryCaptureMetadata)
		return ag
	})

	ctx, cancel := context.WithCancel(context.Background())
	type outcome struct {
		result agent.RunResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := s.Run(ctx, Request{Prompt: "hi"}, Observer{})
		done <- outcome{result: result, err: err}
	}()

	<-started
	cancel()
	got := <-done

	if got.err == nil || !errors.Is(got.err, context.Canceled) {
		t.Fatalf("error = %v, want it to wrap context.Canceled", got.err)
	}
	if got.result.Stop != types.RunStopCancelled {
		t.Fatalf("stop = %q, want cancelled", got.result.Stop)
	}
	if infos := store.List(); len(infos) != 1 {
		t.Fatalf("sessions = %d, want the cancelled run's session persisted", len(infos))
	}
	files, err := filepath.Glob(filepath.Join(trajDir, "*"))
	if err != nil {
		t.Fatalf("list trajectories: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("trajectory files = %v, want the cancelled run's record", files)
	}
}
