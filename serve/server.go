// Package serve is the loopback service a client drives instead of the TUI: the
// HTTP surface and the event stream of docs/service-mode.md §4-§6. It sits on
// sessionrun (one run seam) and on the composition that builds the agent.
package serve

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/sessionrun"
	"github.com/yusiwen/tinycode/types"
)

// Config is what the service needs from its process.
type Config struct {
	// Version answers /v1/health.
	Version string
	// Token is the bearer token every /v1 request must carry.
	Token string
	// Sessions is the store a run creates or resumes its session in.
	Sessions *session.Store
	// NewAgent builds the agent a run drives. One run at a time in v1, so the
	// caller may return the same agent; sessionrun resets its history per run.
	NewAgent func() *agent.Agent
	// Now is injectable for deterministic envelopes in tests.
	Now func() time.Time
	// Ping is the idle-stream comment interval (default 15s).
	Ping time.Duration
	// StartTimeout bounds how long POST /v1/runs waits for the run's session.
	StartTimeout time.Duration
}

// Server is the HTTP surface. It owns the run registry and the journal each
// stream replays.
type Server struct {
	cfg       Config
	runs      *registry
	session   *sessionrun.Session
	mux       *http.ServeMux
	cancelAll context.CancelFunc
	base      context.Context
}

// New validates the configuration and wires the routes. A service without a
// token, a store or an agent factory is a construction error, not a runtime
// surprise.
func New(cfg Config) (*Server, error) {
	if cfg.Token == "" {
		return nil, errors.New("serve: a token is required")
	}
	if cfg.Sessions == nil {
		return nil, errors.New("serve: a session store is required")
	}
	if cfg.NewAgent == nil {
		return nil, errors.New("serve: an agent factory is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Ping <= 0 {
		cfg.Ping = 15 * time.Second
	}
	if cfg.StartTimeout <= 0 {
		cfg.StartTimeout = 10 * time.Second
	}

	base, cancel := context.WithCancel(context.Background())
	s := &Server{
		cfg:       cfg,
		runs:      newRegistry(),
		session:   sessionrun.New(cfg.Sessions, cfg.NewAgent),
		mux:       http.NewServeMux(),
		base:      base,
		cancelAll: cancel,
	}
	// Path-only patterns and explicit method checks: the design's every refusal
	// carries the error envelope, and ServeMux's own 405 would answer in text.
	s.mux.HandleFunc("/v1/health", s.authorized(s.health))
	s.mux.HandleFunc("/v1/runs", s.authorized(s.startRun))
	s.mux.HandleFunc("/v1/runs/{id}/events", s.authorized(s.events))
	s.mux.HandleFunc("/v1/runs/{id}/cancel", s.authorized(s.cancelRun))
	s.mux.HandleFunc("/v1/sessions", s.authorized(s.handleSessions))
	s.mux.HandleFunc("/v1/sessions/{id}", s.authorized(s.handleSession))
	s.mux.HandleFunc("/", s.notFound)
	return s, nil
}

// Handler is the HTTP surface, for tests and for a caller that owns its listener.
func (s *Server) Handler() http.Handler { return s.mux }

// Serve runs the service until ctx is cancelled or the listener fails. A
// cancelled context stops the run in flight and drains the streams (design §6).
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{Handler: s.mux, ReadHeaderTimeout: 10 * time.Second}
	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			s.runs.cancelActive()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
		case <-stop:
		}
	}()
	err := srv.Serve(ln)
	close(stop)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Close stops every run the service owns.
func (s *Server) Close() { s.cancelAll() }

// Wait blocks until the run in flight, if any, has finished, bounded by ctx. It
// is what a caller needs before removing the directory the run was writing its
// session into.
func (s *Server) Wait(ctx context.Context) error {
	for {
		active := s.runs.activeRun()
		if active == nil {
			return nil
		}
		select {
		case <-active.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// authorized checks exposure first (an Origin header means a browser page is
// asking, and this is not a browser API), then the token: every /v1 request
// needs one, health included (design §1-§2).
func (s *Server) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" {
			s.fail(w, http.StatusForbidden, "origin_refused", "this is not a browser API; a request carrying Origin is refused")
			return
		}
		if !s.tokenMatches(r) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			s.fail(w, http.StatusUnauthorized, "unauthorized", "a bearer token is required")
			return
		}
		next(w, r)
	}
}

func (s *Server) tokenMatches(r *http.Request) bool {
	const prefix = "bearer "
	auth := r.Header.Get("Authorization")
	if len(auth) <= len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(auth[len(prefix):]), []byte(s.cfg.Token)) == 1
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if !s.method(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": s.cfg.Version})
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.fail(w, http.StatusNotFound, "not_found", "no such endpoint")
}

func (s *Server) method(w http.ResponseWriter, r *http.Request, want string) bool {
	if r.Method == want {
		return true
	}
	w.Header().Set("Allow", want)
	s.fail(w, http.StatusMethodNotAllowed, "method_not_allowed", "this endpoint is "+want)
	return false
}

type startBody struct {
	SessionID   string `json:"session_id"`
	Prompt      string `json:"prompt"`
	Mode        string `json:"mode"`
	ProjectRoot string `json:"project_root"`
	Parts       []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"parts"`
}

func (s *Server) startRun(w http.ResponseWriter, r *http.Request) {
	if !s.method(w, r, http.MethodPost) {
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		s.fail(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "the run body is JSON")
		return
	}

	var body startBody
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := decoder.Decode(&body); err != nil {
		s.fail(w, http.StatusBadRequest, "invalid_json", "the run body is not valid JSON: "+err.Error())
		return
	}
	switch body.Mode {
	case "", "build", "plan":
	default:
		s.fail(w, http.StatusBadRequest, "invalid_mode", `mode is "build" or "plan"`)
		return
	}

	prompt := body.Prompt
	for _, part := range body.Parts {
		if part.Type != "text" {
			s.fail(w, http.StatusUnsupportedMediaType, "unsupported_part", "v1 accepts text parts only")
			return
		}
		if prompt == "" {
			prompt = part.Text
		} else if part.Text != "" {
			prompt += "\n" + part.Text
		}
	}
	if strings.TrimSpace(prompt) == "" {
		s.fail(w, http.StatusBadRequest, "empty_prompt", "the run needs a prompt")
		return
	}

	id, err := runID()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	run := newRun(id, s.cfg.Now, s.base)
	if active, ok := s.runs.admit(run); !ok {
		// Both shapes the design names: the uniform error envelope, and the id
		// a client uses to cancel or attach to the run already in flight.
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":      map[string]any{"code": "run_active", "message": "another run is active"},
			"active_run": active.id,
		})
		return
	}

	go s.execute(run, sessionrun.Request{
		SessionID:   body.SessionID,
		Prompt:      prompt,
		Mode:        body.Mode,
		ProjectRoot: body.ProjectRoot,
	})

	select {
	case <-run.started:
		writeJSON(w, http.StatusCreated, map[string]any{"run_id": run.id, "session_id": run.sessionID()})
	case err := <-run.early:
		s.runs.release(run)
		run.stop()
		s.fail(w, http.StatusBadRequest, "invalid_request", err.Error())
	case <-time.After(s.cfg.StartTimeout):
		s.runs.release(run)
		run.stop()
		s.fail(w, http.StatusInternalServerError, "run_not_started", "the run did not start in time")
	}
}

// execute drives one run through the seam and translates its callbacks into the
// wire events of §5. A failure before run.start is handed to the waiting POST;
// after it, the run ends on the stream.
func (s *Server) execute(run *run, req sessionrun.Request) {
	result, err := s.session.Run(run.ctx, req, sessionrun.Observer{
		Start: run.start,
		Text: func(text string) {
			run.emit("text.delta", map[string]any{"text": text})
		},
		Reasoning: func(text string) {
			run.emit("reasoning.delta", map[string]any{"text": text})
		},
		Tool: func(event types.RunEvent) {
			run.emit(event.Type, toolPayload(event))
		},
		Usage: func(usage types.Usage) {
			run.emit("usage", map[string]any{
				"prompt_tokens":     usage.PromptTokens,
				"completion_tokens": usage.CompletionTokens,
				"cached_tokens":     usage.CachedPromptTokens,
			})
		},
	})
	if err != nil {
		select {
		case <-run.started:
			if !errors.Is(err, context.Canceled) {
				run.emit("error", map[string]any{"kind": "run", "message": err.Error()})
			}
		default:
			run.early <- err
			s.runs.release(run)
			return
		}
	}
	run.finish(result.Stop, result.Steps)
	s.runs.release(run)
}

// events streams the run's journal and then follows it. The first stream starts
// at the beginning (the handshake after POST); a later one starts at the current
// end, which is what "a reconnect sees only what follows" means in §5. Closing
// the stream cancels the run: the stream is its lifeline.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if !s.method(w, r, http.MethodGet) {
		return
	}
	run := s.runs.get(r.PathValue("id"))
	if run == nil {
		s.fail(w, http.StatusNotFound, "not_found", "no such run")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		s.fail(w, http.StatusInternalServerError, "internal", "the connection cannot stream")
		return
	}
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache")
	header.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	cursor := run.attach()
	ping := time.NewTicker(s.cfg.Ping)
	defer ping.Stop()
	for {
		events, done := run.snapshot(cursor)
		for _, event := range events {
			if _, err := fmt.Fprintf(w, "event: %s\nid: %d\ndata: %s\n\n", event.name, event.seq, event.data); err != nil {
				return
			}
			cursor++
		}
		if len(events) > 0 {
			flusher.Flush()
		}
		if done {
			return
		}
		select {
		case <-run.wake:
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-r.Context().Done():
			run.stop()
			return
		}
	}
}

// sessions serves GET /v1/sessions: the list a client renders or walks by
// parent_session, wrapped so pagination is an added field rather than a changed
// shape (docs/service-mode.md §4, §10).
func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	if !s.method(w, r, http.MethodGet) {
		return
	}
	infos := s.cfg.Sessions.List()
	if infos == nil {
		infos = []session.SessionInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": infos, "next": nil})
}

// session serves GET /v1/sessions/{id}: the summary and the transcript as JSON,
// not the tree text the CLI renders. A client that wants the forest rebuilds it
// from parent_session (H3).
func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	if !s.method(w, r, http.MethodGet) {
		return
	}
	saved, err := s.cfg.Sessions.Load(r.PathValue("id"))
	if err != nil {
		s.fail(w, http.StatusNotFound, "not_found", "no such session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": saved.Summary(), "messages": saved.Messages})
}

func (s *Server) cancelRun(w http.ResponseWriter, r *http.Request) {
	if !s.method(w, r, http.MethodPost) {
		return
	}
	run := s.runs.get(r.PathValue("id"))
	if run == nil {
		s.fail(w, http.StatusNotFound, "not_found", "no such run")
		return
	}
	if run.cancelled() {
		s.fail(w, http.StatusConflict, "run_finished", "the run already ended")
		return
	}
	run.stop()
	writeJSON(w, http.StatusAccepted, map[string]any{"cancelled": true})
}

func (s *Server) fail(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{"code": code, "message": message},
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// runID names a run. The id is opaque and unique per process, which is all a
// client needs to attach or cancel.
func runID() (string, error) {
	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("serve: run id: %w", err)
	}
	return "run-" + hex.EncodeToString(raw[:]), nil
}
