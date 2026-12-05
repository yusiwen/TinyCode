package serve

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/types"
)

const testToken = "0123456789abcdef0123456789abcdef"

// harness is one running service with a real listener, a session store and a
// scripted provider.
type harness struct {
	t     *testing.T
	srv   *Server
	store *session.Store
	ts    *httptest.Server
	token string
}

func newHarness(t *testing.T, provider agent.LLMProvider, tools ...agent.Tool) *harness {
	return newHarnessWith(t, testToken, provider, nil, tools...)
}

// newHarnessWith builds a service with a custom token and an optional tweak of
// the configuration, for the tests that need clients, scopes or an audit log.
func newHarnessWith(t *testing.T, token string, provider agent.LLMProvider, tweak func(*Config), tools ...agent.Tool) *harness {
	t.Helper()
	store := session.NewStore(t.TempDir())
	cfg := Config{
		Version:  "test",
		Token:    token,
		Sessions: store,
		NewAgent: func() *agent.Agent {
			ag := agent.New(provider)
			ag.MaxSteps = 5
			for _, tool := range tools {
				ag.AddTool(tool)
			}
			return ag
		},
		Ping: 50 * time.Millisecond,
	}
	if tweak != nil {
		tweak(&cfg)
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
		// The run goroutine writes its session and releases the registry after
		// the handler returns; let it finish before TempDir removes the store.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Wait(ctx); err != nil {
			t.Errorf("wait for the run in flight: %v", err)
		}
	})
	return &harness{t: t, srv: srv, store: store, ts: ts, token: token}
}

// doAs is do with another client's token.
func (h *harness) doAs(token, method, path string, body any) *http.Response {
	h.t.Helper()
	previous := h.token
	h.token = token
	defer func() { h.token = previous }()
	return h.do(method, path, body)
}

// do makes one authenticated request and returns the response.
func (h *harness) do(method, path string, body any, opts ...func(*http.Request)) *http.Response {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		switch value := body.(type) {
		case string:
			reader = strings.NewReader(value)
		default:
			raw, err := json.Marshal(value)
			if err != nil {
				h.t.Fatalf("marshal body: %v", err)
			}
			reader = strings.NewReader(string(raw))
		}
	}
	req, err := http.NewRequest(method, h.ts.URL+path, reader)
	if err != nil {
		h.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+h.token)
	req.Header.Set("Content-Type", "application/json")
	for _, opt := range opts {
		opt(req)
	}
	resp, err := h.ts.Client().Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

func decode(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return body
}

func errorCode(t *testing.T, resp *http.Response) string {
	t.Helper()
	body := decode(t, resp)
	envelope, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatalf("response has no error envelope: %v", body)
	}
	return envelope["code"].(string)
}

type sseEvent struct {
	name string
	id   int
	data map[string]any
}

// readEvents reads the stream until done says stop or the body ends.
func readEvents(t *testing.T, body io.Reader, done func(sseEvent) bool) []sseEvent {
	t.Helper()
	scanner := bufio.NewScanner(body)
	var events []sseEvent
	current := sseEvent{}
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "":
			if current.name != "" {
				events = append(events, current)
				if done(current) {
					return events
				}
				current = sseEvent{}
			}
		case strings.HasPrefix(line, "event: "):
			current.name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "id: "):
			fmt.Sscanf(strings.TrimPrefix(line, "id: "), "%d", &current.id)
		case strings.HasPrefix(line, "data: "):
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &current.data); err != nil {
				t.Fatalf("event data is not JSON: %v", err)
			}
		}
	}
	return events
}

// collect reads until run.end, bounded by a deadline.
func (h *harness) collect(path string) []sseEvent {
	h.t.Helper()
	resp := h.do(http.MethodGet, path, nil)
	if resp.StatusCode != http.StatusOK {
		h.t.Fatalf("events: status %d, want 200", resp.StatusCode)
	}
	defer resp.Body.Close()
	done := make(chan []sseEvent, 1)
	go func() {
		done <- readEvents(h.t, resp.Body, func(event sseEvent) bool { return event.name == "run.end" })
	}()
	select {
	case events := <-done:
		return events
	case <-time.After(10 * time.Second):
		h.t.Fatal("the event stream did not finish")
		return nil
	}
}

func textProvider(deltas ...string) *agent.MockProvider {
	return &agent.MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		for _, delta := range deltas {
			if req.StreamCallbacks != nil && req.StreamCallbacks.OnTextDelta != nil {
				req.StreamCallbacks.OnTextDelta(delta)
			}
		}
		return &types.ChatResponse{Content: strings.Join(deltas, "")}, nil
	}}
}

func TestHealthRequiresTheToken(t *testing.T) {
	h := newHarness(t, textProvider("hi"))

	resp, err := http.Get(h.ts.URL + "/v1/health")
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	if got := resp.Header.Get("WWW-Authenticate"); got != "Bearer" {
		t.Fatalf("WWW-Authenticate = %q, want Bearer", got)
	}
	resp.Body.Close()

	resp = h.do(http.MethodGet, "/v1/health", nil, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer wrong")
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	resp = h.do(http.MethodGet, "/v1/health", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decode(t, resp)
	if body["ok"] != true || body["version"] != "test" {
		t.Fatalf("health = %v", body)
	}
}

func TestOriginIsRefused(t *testing.T) {
	h := newHarness(t, textProvider("hi"))
	resp := h.do(http.MethodGet, "/v1/health", nil, func(r *http.Request) {
		r.Header.Set("Origin", "https://example.com")
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if code := errorCode(t, resp); code != "origin_refused" {
		t.Fatalf("code = %q", code)
	}
}

func TestUnknownPathAndWrongMethod(t *testing.T) {
	h := newHarness(t, textProvider("hi"))

	resp := h.do(http.MethodGet, "/v1/nope", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	if code := errorCode(t, resp); code != "not_found" {
		t.Fatalf("code = %q", code)
	}

	resp = h.do(http.MethodPut, "/v1/runs", nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", resp.StatusCode)
	}
	if allow := resp.Header.Get("Allow"); allow != http.MethodPost {
		t.Fatalf("Allow = %q, want POST", allow)
	}
	resp.Body.Close()
}

func TestStartRunStreamsItsEvents(t *testing.T) {
	h := newHarness(t, textProvider("hel", "lo"))
	resp := h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "say hi"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", resp.StatusCode, readAll(t, resp))
	}
	created := decode(t, resp)
	runID, _ := created["run_id"].(string)
	sessionID, _ := created["session_id"].(string)
	if runID == "" || sessionID == "" {
		t.Fatalf("created = %v, want run_id and session_id", created)
	}

	events := h.collect("/v1/runs/" + runID + "/events")
	if len(events) < 3 {
		t.Fatalf("events = %d, want at least run.start, a delta and run.end", len(events))
	}
	if events[0].name != "run.start" {
		t.Fatalf("first event = %q, want run.start", events[0].name)
	}
	if events[0].data["session_id"] != sessionID || events[0].data["mode"] != "build" {
		t.Fatalf("run.start = %v", events[0].data)
	}
	last := events[len(events)-1]
	if last.name != "run.end" || last.data["stop_reason"] != types.RunStopFinal {
		t.Fatalf("last event = %+v, want run.end final", last)
	}
	for i, event := range events {
		if got := int(event.data["seq"].(float64)); got != i+1 || event.id != i+1 {
			t.Fatalf("event %d has seq %v / id %d, want %d", i, event.data["seq"], event.id, i+1)
		}
		if event.data["v"].(float64) != 1 || event.data["run_id"] != runID {
			t.Fatalf("event %d envelope = %v", i, event.data)
		}
	}
	if !strings.Contains(events[len(events)-2].name, "delta") {
		t.Fatalf("the deltas are missing: %+v", events)
	}

	saved, err := h.store.Load(sessionID)
	if err != nil {
		t.Fatalf("load the run's session: %v", err)
	}
	if len(saved.Messages) != 2 || saved.Messages[1].Content != "hello" {
		t.Fatalf("transcript = %+v", saved.Messages)
	}
}

func echoTool() agent.Tool {
	return agent.Tool{
		Name:        "echo",
		Description: "echo",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		Execute: func(context.Context, map[string]any) (string, error) {
			return "echoed", nil
		},
	}
}

func TestToolEventsCarryIdentityAndStatus(t *testing.T) {
	calls := 0
	provider := &agent.MockProvider{ChatFunc: func(_ context.Context, _ types.ChatRequest) (*types.ChatResponse, error) {
		calls++
		if calls == 1 {
			return &types.ChatResponse{ToolCalls: []types.ToolCall{{ID: "call_1", Name: "echo", Arguments: `{}`}}}, nil
		}
		return &types.ChatResponse{Content: "done"}, nil
	}}
	h := newHarness(t, provider, echoTool())
	created := decode(t, h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "use echo"}))
	runID := created["run_id"].(string)

	events := h.collect("/v1/runs/" + runID + "/events")
	seen := map[string]map[string]any{}
	for _, event := range events {
		seen[event.name] = event.data
	}
	call, ok := seen["tool.call"]
	if !ok || call["call_id"] != "call_1" || call["name"] != "echo" {
		t.Fatalf("tool.call = %v", call)
	}
	result, ok := seen["tool.result"]
	if !ok || result["call_id"] != "call_1" || result["status"] != types.RunStatusOK || result["bytes"].(float64) != float64(len("echoed")) {
		t.Fatalf("tool.result = %v", result)
	}
	if _, ok := seen["step.done"]; !ok {
		t.Fatalf("no step.done in %v", seen)
	}
}

// blockProvider blocks the first run until cancelled, then answers quickly, so a
// test can prove the admission gate and the stream-as-lifeline rule.
func blockProvider(block *atomic.Bool) *agent.MockProvider {
	return &agent.MockProvider{ChatFunc: func(ctx context.Context, _ types.ChatRequest) (*types.ChatResponse, error) {
		if block.Load() {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return &types.ChatResponse{Content: "done"}, nil
	}}
}

func TestSecondRunIsRefusedAndCancelFinishesTheFirst(t *testing.T) {
	var block atomic.Bool
	block.Store(true)
	h := newHarness(t, blockProvider(&block))

	first := decode(t, h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "one"}))
	firstID := first["run_id"].(string)

	resp := h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "two"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second run status = %d, want 409", resp.StatusCode)
	}
	conflict := decode(t, resp)
	if conflict["active_run"] != firstID {
		t.Fatalf("active_run = %v, want %s", conflict["active_run"], firstID)
	}
	if code := conflict["error"].(map[string]any)["code"]; code != "run_active" {
		t.Fatalf("error code = %v", code)
	}

	// Attach before cancelling so the stream sees run.end cancelled.
	streamBody := make(chan []sseEvent, 1)
	respEvents := h.do(http.MethodGet, "/v1/runs/"+firstID+"/events", nil)
	if respEvents.StatusCode != http.StatusOK {
		t.Fatalf("events status = %d", respEvents.StatusCode)
	}
	go func() {
		streamBody <- readEvents(t, respEvents.Body, func(event sseEvent) bool { return event.name == "run.end" })
	}()

	cancelResp := h.do(http.MethodPost, "/v1/runs/"+firstID+"/cancel", nil)
	if cancelResp.StatusCode != http.StatusAccepted {
		t.Fatalf("cancel status = %d", cancelResp.StatusCode)
	}
	cancelBody := decode(t, cancelResp)
	if cancelBody["cancelled"] != true {
		t.Fatalf("cancel body = %v", cancelBody)
	}

	select {
	case events := <-streamBody:
		last := events[len(events)-1]
		if last.name != "run.end" || last.data["stop_reason"] != types.RunStopCancelled {
			t.Fatalf("stream ended with %+v, want run.end cancelled", last)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not finish after cancel")
	}
	respEvents.Body.Close()

	// A finished run cannot be cancelled again.
	again := h.do(http.MethodPost, "/v1/runs/"+firstID+"/cancel", nil)
	if again.StatusCode != http.StatusConflict {
		t.Fatalf("second cancel status = %d, want 409", again.StatusCode)
	}
	again.Body.Close()

	block.Store(false)
	third := h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "three"})
	if third.StatusCode != http.StatusCreated {
		t.Fatalf("a new run after the first finished: status %d", third.StatusCode)
	}
	third.Body.Close()
}

func TestDisconnectCancelsTheRun(t *testing.T) {
	var block atomic.Bool
	block.Store(true)
	h := newHarness(t, blockProvider(&block))

	created := decode(t, h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "one"}))
	runID := created["run_id"].(string)

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.ts.URL+"/v1/runs/"+runID+"/events", nil)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := h.ts.Client().Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	// Read the first event so the subscription is established, then disconnect.
	reader := bufio.NewReader(resp.Body)
	if _, err := reader.ReadString('\n'); err != nil {
		t.Fatalf("read stream: %v", err)
	}
	cancel()
	resp.Body.Close()

	block.Store(false)
	deadline := time.Now().Add(5 * time.Second)
	for {
		next := h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "two"})
		if next.StatusCode == http.StatusCreated {
			next.Body.Close()
			return
		}
		next.Body.Close()
		if time.Now().After(deadline) {
			t.Fatalf("the disconnected run never released the gate (status %d)", next.StatusCode)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestInvalidRunBodies(t *testing.T) {
	h := newHarness(t, textProvider("hi"))

	cases := []struct {
		name   string
		body   any
		status int
		code   string
		opts   []func(*http.Request)
	}{
		{"empty prompt", map[string]any{"prompt": "  "}, http.StatusBadRequest, "empty_prompt", nil},
		{"bad mode", map[string]any{"prompt": "x", "mode": "yolo"}, http.StatusBadRequest, "invalid_mode", nil},
		{"non-text part", map[string]any{"prompt": "x", "parts": []map[string]any{{"type": "image"}}}, http.StatusUnsupportedMediaType, "unsupported_part", nil},
		{"wrong content type", map[string]any{"prompt": "x"}, http.StatusUnsupportedMediaType, "unsupported_media_type",
			[]func(*http.Request){func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := h.do(http.MethodPost, "/v1/runs", tc.body, tc.opts...)
			if resp.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.status)
			}
			if code := errorCode(t, resp); code != tc.code {
				t.Fatalf("code = %q, want %q", code, tc.code)
			}
		})
	}
}

func TestUnknownRunIs404(t *testing.T) {
	h := newHarness(t, textProvider("hi"))
	for _, path := range []string{"/v1/runs/run-nope/events", "/v1/runs/run-nope/cancel"} {
		resp := h.do(http.MethodGet, path, nil)
		if path != "/v1/runs/run-nope/events" {
			resp = h.do(http.MethodPost, path, nil)
		}
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 404", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(raw)
}

func TestResolveListenRequiresTLSAndClientsOffLoopback(t *testing.T) {
	// Off loopback without TLS is refused, and the message names what is missing.
	_, err := ResolveListen(Exposure{Host: "0.0.0.0", Port: 7707})
	if err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Fatalf("a wildcard listen without TLS: err = %v, want it to name TLS", err)
	}
	// TLS alone is not enough: the audit log needs a client identity.
	_, err = ResolveListen(Exposure{Host: "0.0.0.0", Port: 7707, TLSCert: "cert.pem", TLSKey: "key.pem"})
	if err == nil || !strings.Contains(err.Error(), "per-client") {
		t.Fatalf("a wildcard listen without clients: err = %v, want it to name per-client tokens", err)
	}
	if _, err := ResolveListen(Exposure{
		Host: "0.0.0.0", Port: 7707, TLSCert: "cert.pem", TLSKey: "key.pem", ClientsFile: "clients.json",
	}); err != nil {
		t.Fatalf("a fully configured remote listen: %v", err)
	}

	if _, err := ResolveListen(Exposure{Host: "localhost", Port: 7707}); err == nil {
		t.Fatal("a host name was accepted; the design names addresses")
	}
	if _, err := ResolveListen(Exposure{Host: "192.168.1.10", Port: 7707, TLSCert: "c", TLSKey: "k", ClientsFile: "f"}); err != nil {
		t.Fatalf("a LAN address with TLS and clients should resolve: %v", err)
	}
	got, err := ResolveListen(Exposure{Host: "::1", Port: 0})
	if err != nil || got != "[::1]:0" {
		t.Fatalf("ResolveListen(::1, 0) = %q, %v", got, err)
	}
	// A half-provided key pair is refused everywhere.
	if _, err := ResolveListen(Exposure{Host: "127.0.0.1", Port: 0, TLSCert: "cert.pem"}); err == nil {
		t.Fatal("a certificate without a key was accepted")
	}
}

func TestTokenFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := DefaultTokenPath(filepath.Join(dir, "sessions"))
	if path != filepath.Join(dir, "serve.token") {
		t.Fatalf("DefaultTokenPath = %q", path)
	}
	token, err := Token()
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	if len(token) != 64 {
		t.Fatalf("token length = %d, want 64 hex characters", len(token))
	}
	if err := WriteToken(path, token); err != nil {
		t.Fatalf("WriteToken: %v", err)
	}
	if runtime.GOOS != "windows" {
		// Windows has no POSIX mode bits: chmod maps to the read-only attribute,
		// and access is decided by the directory's ACL. The design's 0600 is a
		// POSIX statement, so it is asserted where it means something.
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat token: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("token mode = %o, want 600", perm)
		}
	}
	read, err := ReadToken(path)
	if err != nil || read != token {
		t.Fatalf("ReadToken = %q, %v", read, err)
	}

	empty := filepath.Join(dir, "empty.token")
	if err := os.WriteFile(empty, []byte("  \n"), 0o600); err != nil {
		t.Fatalf("seed empty token: %v", err)
	}
	if _, err := ReadToken(empty); err == nil {
		t.Fatal("an empty token file was accepted")
	}

	// A token that cannot be written refuses the start rather than running open:
	// a file where the directory should be is the portable way to say that.
	blocked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("seed blocking file: %v", err)
	}
	if err := WriteToken(filepath.Join(blocked, "serve.token"), token); err == nil {
		t.Fatal("a token in an uncreatable directory was written")
	}
}

func TestNewRejectsAMissingPiece(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("a service without a token was constructed")
	}
	store := session.NewStore(t.TempDir())
	if _, err := New(Config{Token: "t", Sessions: store}); err == nil {
		t.Fatal("a service without an agent factory was constructed")
	}
	if _, err := New(Config{Token: "t", NewAgent: func() *agent.Agent { return nil }}); err == nil {
		t.Fatal("a service without a store was constructed")
	}
}

func TestHealthRefusesAPlainTextMethodBody(t *testing.T) {
	h := newHarness(t, textProvider("hi"))
	resp := h.do(http.MethodPost, "/v1/health", nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", resp.StatusCode)
	}
	resp.Body.Close()
}

// TestSessionsListIsWrapped is §4's list shape: the sessions array plus the
// `next` field a later cursor will fill in, so pagination is an added field
// rather than an array becoming an object (§10).
func TestSessionsListIsWrapped(t *testing.T) {
	h := newHarness(t, textProvider("hi"))

	first := h.store.Create("TUI-20260101-000001")
	first.Append(types.Message{Role: types.RoleUser, Content: "one"})
	if err := first.Flush(); err != nil {
		t.Fatalf("seed first: %v", err)
	}
	second := h.store.Create("TUI-20260101-000002")
	second.Append(types.Message{Role: types.RoleUser, Content: "two"})
	second.Append(types.Message{Role: types.RoleAssistant, Content: "two"})
	if err := second.Flush(); err != nil {
		t.Fatalf("seed second: %v", err)
	}

	resp := h.do(http.MethodGet, "/v1/sessions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decode(t, resp)
	next, ok := body["next"]
	if !ok || next != nil {
		t.Fatalf("next = %v, want an explicit null", next)
	}
	sessions, ok := body["sessions"].([]any)
	if !ok {
		t.Fatalf("sessions = %T, want an array", body["sessions"])
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(sessions))
	}
	byID := map[string]map[string]any{}
	for _, entry := range sessions {
		item := entry.(map[string]any)
		byID[item["id"].(string)] = item
	}
	if got := byID["TUI-20260101-000002"]["message_count"]; got != float64(2) {
		t.Fatalf("message_count = %v, want 2", got)
	}
	if _, ok := byID["TUI-20260101-000001"]["updated_at"]; !ok {
		t.Fatal("the list entry has no updated_at")
	}

	// The listing is behind the same token as every other /v1 request.
	unauth, err := http.Get(h.ts.URL + "/v1/sessions")
	if err != nil {
		t.Fatalf("unauthenticated list: %v", err)
	}
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", unauth.StatusCode)
	}
	unauth.Body.Close()
}

func TestSessionDetailReturnsTheTranscript(t *testing.T) {
	h := newHarness(t, textProvider("hi"))
	saved := h.store.Create("TUI-20260101-000003")
	saved.Append(types.Message{Role: types.RoleUser, Content: "question"})
	saved.Append(types.Message{Role: types.RoleAssistant, Content: "answer"})
	if err := saved.Flush(); err != nil {
		t.Fatalf("seed: %v", err)
	}

	resp := h.do(http.MethodGet, "/v1/sessions/"+saved.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decode(t, resp)
	summary, ok := body["summary"].(map[string]any)
	if !ok || summary["id"] != saved.ID {
		t.Fatalf("summary = %v", body["summary"])
	}
	messages, ok := body["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %v", body["messages"])
	}
	if messages[1].(map[string]any)["content"] != "answer" {
		t.Fatalf("transcript = %v", messages)
	}

	missing := h.do(http.MethodGet, "/v1/sessions/TUI-nope", nil)
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing session status = %d, want 404", missing.StatusCode)
	}
	if code := errorCode(t, missing); code != "not_found" {
		t.Fatalf("code = %q", code)
	}

	wrongMethod := h.do(http.MethodPost, "/v1/sessions/"+saved.ID, nil)
	if wrongMethod.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", wrongMethod.StatusCode)
	}
	wrongMethod.Body.Close()
}
