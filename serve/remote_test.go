package serve

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/types"
)

// writeClients writes a clients file the way a provisioner would.
func writeClients(t *testing.T, path string, clients ...Client) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"clients": clients})
	if err != nil {
		t.Fatalf("marshal clients: %v", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write clients: %v", err)
	}
}

func readAudit(t *testing.T, path string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	var entries []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("audit line is not JSON: %v: %s", err, line)
		}
		entries = append(entries, entry)
	}
	return entries
}

func auditEvent(entries []map[string]any, event string) map[string]any {
	for _, entry := range entries {
		if entry["event"] == event {
			return entry
		}
	}
	return nil
}

func TestScopesAreEnforced(t *testing.T) {
	auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
	h := newHarnessWith(t, "reader-token", textProvider("hi"), func(cfg *Config) {
		cfg.Token = ""
		cfg.Clients = []Client{
			{Name: "reader", Token: "reader-token", Scopes: []string{ScopeSessionRead}},
			{Name: "runner", Token: "runner-token", Scopes: []string{ScopeAll}},
		}
		cfg.AuditPath = auditPath
	})

	// A read-only client may list sessions and read health...
	if resp := h.doAs("reader-token", http.MethodGet, "/v1/health", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("reader health = %d, want 200", resp.StatusCode)
	} else {
		resp.Body.Close()
	}
	if resp := h.doAs("reader-token", http.MethodGet, "/v1/sessions", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("reader sessions = %d, want 200", resp.StatusCode)
	} else {
		resp.Body.Close()
	}

	// ...but not start a run.
	resp := h.doAs("reader-token", http.MethodPost, "/v1/runs", map[string]any{"prompt": "x"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("reader start = %d, want 403", resp.StatusCode)
	}
	if code := errorCode(t, resp); code != "insufficient_scope" {
		t.Fatalf("code = %q, want insufficient_scope", code)
	}

	// The runner can.
	started := h.doAs("runner-token", http.MethodPost, "/v1/runs", map[string]any{"prompt": "x"})
	if started.StatusCode != http.StatusCreated {
		t.Fatalf("runner start = %d, want 201", started.StatusCode)
	}
	started.Body.Close()

	entries := readAudit(t, auditPath)
	denied := auditEvent(entries, "scope_denied")
	if denied == nil || denied["client"] != "reader" || denied["scope"] != ScopeRunStart {
		t.Fatalf("scope_denied entry = %v", denied)
	}
	// Handled requests carry their status; a scope refusal is its own event.
	for _, entry := range entries {
		if entry["event"] == "request" && entry["client"] == "runner" && entry["path"] == "/v1/runs" {
			if entry["status"] != float64(http.StatusCreated) {
				t.Fatalf("runner start request status = %v", entry["status"])
			}
		}
	}
}

func TestClientsFileReloadRevokesWithoutRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clients.json")
	writeClients(t, path,
		Client{Name: "ide", Token: "ide-token", Scopes: []string{ScopeAll}},
		Client{Name: "script", Token: "script-token", Scopes: []string{ScopeAll}},
	)
	h := newHarnessWith(t, "", textProvider("hi"), func(cfg *Config) {
		cfg.Token = ""
		cfg.ClientsFile = path
	})

	if resp := h.doAs("ide-token", http.MethodGet, "/v1/health", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("before revocation: %d, want 200", resp.StatusCode)
	} else {
		resp.Body.Close()
	}

	// Rewrite the file without the ide client; the size changes, so the reload
	// is observable even on a filesystem with a coarse mtime.
	time.Sleep(10 * time.Millisecond)
	writeClients(t, path, Client{Name: "script", Token: "script-token-with-another-length", Scopes: []string{ScopeAll}})

	if resp := h.doAs("ide-token", http.MethodGet, "/v1/health", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("after revocation: %d, want 401", resp.StatusCode)
	} else {
		resp.Body.Close()
	}
	if resp := h.doAs("script-token-with-another-length", http.MethodGet, "/v1/health", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("the remaining client: %d, want 200", resp.StatusCode)
	} else {
		resp.Body.Close()
	}
}

func TestAuditLogRecordsRequestsAndRunActions(t *testing.T) {
	auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
	var block atomic.Bool
	block.Store(true)
	h := newHarnessWith(t, testToken, blockProvider(&block), func(cfg *Config) {
		cfg.AuditPath = auditPath
	})

	if resp := h.do(http.MethodGet, "/v1/health", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("health = %d", resp.StatusCode)
	} else {
		resp.Body.Close()
	}
	unauth, err := http.Get(h.ts.URL + "/v1/health")
	if err != nil {
		t.Fatalf("unauthenticated: %v", err)
	}
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth = %d", unauth.StatusCode)
	}
	unauth.Body.Close()

	created := decode(t, h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "one"}))
	runID := created["run_id"].(string)
	if resp := h.do(http.MethodPost, "/v1/runs/"+runID+"/cancel", nil); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("cancel = %d", resp.StatusCode)
	} else {
		resp.Body.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.srv.Wait(ctx); err != nil {
		t.Fatalf("wait: %v", err)
	}

	entries := readAudit(t, auditPath)
	for _, event := range []string{"request", "auth_failed", "run_start", "run_cancel", "run_end"} {
		if auditEvent(entries, event) == nil {
			t.Errorf("the audit log has no %q entry: %v", event, entries)
		}
	}
	start := auditEvent(entries, "run_start")
	if start["run_id"] != runID || start["client"] != "local" {
		t.Fatalf("run_start = %v", start)
	}
	end := auditEvent(entries, "run_end")
	if end["run_id"] != runID || end["stop"] != types.RunStopCancelled {
		t.Fatalf("run_end = %v", end)
	}
	for _, entry := range entries {
		if entry["ts"] == "" {
			t.Fatalf("an audit entry has no timestamp: %v", entry)
		}
	}
}

func TestGrantsRefuseAnUnapprovedPath(t *testing.T) {
	grantRoot := t.TempDir()
	inside := filepath.Join(grantRoot, "granted")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
	h := newHarnessWith(t, testToken, textProvider("hi"), func(cfg *Config) {
		cfg.GrantRoots = []string{grantRoot}
		cfg.AuditPath = auditPath
	})

	outside := t.TempDir()
	resp := h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "x", "grants": []string{outside}})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("outside grant = %d, want 403", resp.StatusCode)
	}
	if code := errorCode(t, resp); code != "grant_refused" {
		t.Fatalf("code = %q, want grant_refused", code)
	}

	accepted := h.do(http.MethodPost, "/v1/runs", map[string]any{"prompt": "x", "grants": []string{inside}})
	if accepted.StatusCode != http.StatusCreated {
		t.Fatalf("approved grant = %d, want 201: %s", accepted.StatusCode, readAll(t, accepted))
	}
	created := decode(t, accepted)
	runID := created["run_id"].(string)

	events := h.collect("/v1/runs/" + runID + "/events")
	start := events[0]
	grants, ok := start.data["grants"].([]any)
	if !ok || len(grants) != 1 {
		t.Fatalf("run.start grants = %v", start.data["grants"])
	}
	resolved, err := filepath.EvalSymlinks(inside)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if grants[0] != resolved {
		t.Fatalf("run.start grant = %v, want %s", grants[0], resolved)
	}
	if refused := auditEvent(readAudit(t, auditPath), "grant_refused"); refused == nil {
		t.Fatal("the refused grant was not recorded")
	}
}

// TestGrantLetsARunWriteInsideAndDeniesOutside is the acceptance for the
// permission answer: the real write_file tool, the run's frozen policy, one
// approved grant. Inside the grant the write lands; anywhere else the tool
// refuses (there is no dialog for a caller with no terminal) and the stream says
// denied.
func TestGrantLetsARunWriteInsideAndDeniesOutside(t *testing.T) {
	tool.SetInteractive(false)
	t.Cleanup(func() { tool.SetInteractive(true) })

	// The policy's roots are canonical, so the paths the tool is asked to write
	// are canonical too: on macOS /var is a symlink into /private/var.
	project := canonical(t, t.TempDir())
	grantRoot := canonical(t, t.TempDir())
	grant := filepath.Join(grantRoot, "extra")
	if err := os.MkdirAll(grant, 0o755); err != nil {
		t.Fatalf("mkdir grant: %v", err)
	}
	inside := filepath.Join(grant, "inside.txt")
	outside := filepath.Join(canonical(t, t.TempDir()), "outside.txt")

	writeTool := tool.WriteFile()
	wrapped := agent.Tool{
		Name: writeTool.Name, Description: writeTool.Description,
		Parameters: writeTool.Parameters, Execute: writeTool.Execute,
	}
	calls := 0
	provider := &agent.MockProvider{ChatFunc: func(_ context.Context, _ types.ChatRequest) (*types.ChatResponse, error) {
		calls++
		switch calls {
		case 1:
			return &types.ChatResponse{ToolCalls: []types.ToolCall{{
				ID: "c1", Name: "write_file",
				Arguments: `{"path":` + quote(inside) + `,"content":"granted"}`,
			}}}, nil
		case 2:
			return &types.ChatResponse{ToolCalls: []types.ToolCall{{
				ID: "c2", Name: "write_file",
				Arguments: `{"path":` + quote(outside) + `,"content":"denied"}`,
			}}}, nil
		default:
			return &types.ChatResponse{Content: "done"}, nil
		}
	}}
	h := newHarnessWith(t, testToken, provider, func(cfg *Config) {
		cfg.GrantRoots = []string{grantRoot}
	}, wrapped)
	created := decode(t, h.do(http.MethodPost, "/v1/runs", map[string]any{
		"prompt": "write two files", "project_root": project, "grants": []string{grant},
	}))
	runID := created["run_id"].(string)
	events := h.collect("/v1/runs/" + runID + "/events")

	if _, err := os.Stat(inside); err != nil {
		t.Fatalf("the write inside the grant did not land: %v", err)
	}
	if _, err := os.Stat(outside); err == nil {
		t.Fatal("the write outside the boundary landed")
	}

	status := map[string]any{}
	for _, event := range events {
		if event.name == "tool.result" {
			callID, _ := event.data["call_id"].(string)
			status[callID] = event.data["status"]
		}
	}
	if status["c1"] != types.RunStatusOK {
		t.Fatalf("the granted write's status = %v, want ok", status["c1"])
	}
	if status["c2"] != types.RunStatusDenied {
		t.Fatalf("the outside write's status = %v, want denied", status["c2"])
	}
}

// quote encodes a path as a JSON string.
func quote(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func TestServeOverTLS(t *testing.T) {
	certPath, keyPath, pool := selfSignedCert(t)

	store := session.NewStore(t.TempDir())
	srv, err := New(Config{
		Version:  "tls",
		Token:    testToken,
		TLSCert:  certPath,
		TLSKey:   keyPath,
		Sessions: store,
		NewAgent: func() *agent.Agent { return agent.New(textProvider("hi")) },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	defer srv.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln) }()

	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	req, err := http.NewRequest(http.MethodGet, "https://"+ln.Addr().String()+"/v1/health", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("https health: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("https health = %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()

	// Plain HTTP to a TLS listener is refused, not served: Go answers 400 for a
	// request that is not a TLS handshake, and certainly does not run health.
	plain, err := http.Get("http://" + ln.Addr().String() + "/v1/health")
	if err == nil {
		body, _ := io.ReadAll(plain.Body)
		plain.Body.Close()
		if plain.StatusCode == http.StatusOK || strings.Contains(string(body), `"ok":true`) {
			t.Fatalf("plain HTTP was served health by the TLS listener: %d %q", plain.StatusCode, body)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the TLS server did not stop")
	}
}

// selfSignedCert writes a certificate for 127.0.0.1 and returns the paths and a
// pool that trusts it.
func selfSignedCert(t *testing.T) (string, string, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	template := x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "tinycode test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("cert: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("key marshal: %v", err)
	}
	dir := t.TempDir()
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return certPath, keyPath, pool
}

// canonical resolves a path the way the run's policy does.
func canonical(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve %s: %v", path, err)
	}
	return resolved
}
