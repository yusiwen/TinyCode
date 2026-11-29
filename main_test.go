package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/config"
	"github.com/yusiwen/tinycode/internal/testenv"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/types"
)

func TestLoadProjectContextNoFile(t *testing.T) {
	dir := t.TempDir()
	oldDir, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(oldDir)

	ctx := loadProjectContext()
	if ctx != "" {
		t.Errorf("expected empty for no file, got %q", ctx)
	}
}

func TestLoadProjectContextAGENTSMD(t *testing.T) {
	dir := t.TempDir()
	oldDir, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(oldDir)

	content := "This project uses Go 1.24 and follows standard Go conventions."
	os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(content), 0644)

	ctx := loadProjectContext()
	if ctx != content {
		t.Errorf("expected AGENTS.md content, got %q", ctx)
	}
}

func TestLoadProjectContextCLAUDEMD(t *testing.T) {
	dir := t.TempDir()
	oldDir, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(oldDir)

	content := "Always run tests before committing."
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(content), 0644)

	ctx := loadProjectContext()
	if ctx != content {
		t.Errorf("expected CLAUDE.md content, got %q", ctx)
	}
}

func TestLoadProjectContextPrecedence(t *testing.T) {
	dir := t.TempDir()
	oldDir, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(oldDir)

	// Both files exist — AGENTS.md takes precedence
	os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("agents content"), 0644)
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("claude content"), 0644)

	ctx := loadProjectContext()
	if ctx != "agents content" {
		t.Errorf("expected AGENTS.md content (first match), got %q", ctx)
	}
}

// TestInfoCommandsDoNotTouchSessions is the regression test for the data-loss
// bug where --list-sessions (and the other informational commands) created and
// flushed an empty "default" session, overwriting a saved conversation.
func TestInfoCommandsDoNotTouchSessions(t *testing.T) {
	// Isolate the user config and log dir from the developer's real HOME.
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	dir := t.TempDir()
	saved := `{"id":"default","title":"precious","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","message_count":1,"messages":[{"role":"user","content":"do not lose me"}]}`
	path := filepath.Join(dir, "default.json")
	if err := os.WriteFile(path, []byte(saved), 0600); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCmd()
	cmd.SetArgs([]string{"--list-sessions", "--session-dir", dir})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("--list-sessions failed: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("saved session disappeared: %v", err)
	}
	if !strings.Contains(string(data), "precious") || !strings.Contains(string(data), "do not lose me") {
		t.Errorf("saved session was overwritten: %s", data)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("informational command created files: %v", names)
	}
}

// TestExpandPath covers the "~" and "$VAR" expansion used for configured paths.
func TestExpandPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TINYCODE_TEST_DIR", "/tmp/tinycode-expand")

	cases := []struct{ in, want string }{
		{"~/.tinycode/sessions", filepath.Join(home, ".tinycode/sessions")},
		{"~", home},
		{"$TINYCODE_TEST_DIR/logs", "/tmp/tinycode-expand/logs"},
		{"/absolute/path", "/absolute/path"},
		{"relative/path", "relative/path"},
		{"~notahome/x", "~notahome/x"},
	}
	for _, tc := range cases {
		if got := expandPath(tc.in); got != tc.want {
			t.Errorf("expandPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestPersistedGrantIsHonouredOnTheNextStart is the regression test for the gap
// issue #155's scenario exposed: "Always allow" recorded a persistent grant that
// no start read back, so the answer lasted exactly as long as the process that
// gave it. The negative control runs first — a path the sandbox already allowed
// would make the positive half prove nothing.
//
// This pins the loading rule; the call site in the startup path is pinned by
// tui/testdata/scenarios/permission-allow-always.scenario, which starts the real
// binary twice and fails if the second start asks again.
func TestPersistedGrantIsHonouredOnTheNextStart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".tinycode")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// The grant names a real path outside the project the run uses; the sandbox
	// caches both the requested and the OS-resolved form (on macOS /tmp is a
	// symlink), so either spelling must be honoured.
	granted := filepath.Join(t.TempDir(), "granted-outside-the-project.txt")
	body := fmt.Sprintf(`{"sandbox":{"allowed_path_grants":[{"path":%q,"project":"/repo"}]}}`, granted)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}

	previousRoot := tool.DefaultSandbox.ProjectRoot
	tool.DefaultSandbox.ProjectRoot = t.TempDir()
	tool.DefaultSandbox.ResetAllowed()
	t.Cleanup(func() {
		tool.DefaultSandbox.ResetAllowed()
		tool.DefaultSandbox.ProjectRoot = previousRoot
	})

	if err := tool.DefaultSandbox.CheckPath(granted); err == nil {
		t.Fatalf("%s is allowed before any grant was loaded; this test would prove nothing", granted)
	}
	if err := loadPersistentGrants(config.LoadLayers().User); err != nil {
		t.Fatalf("loadPersistentGrants: %v", err)
	}
	if err := tool.DefaultSandbox.CheckPath(granted); err != nil {
		t.Fatalf("the persisted grant was not honoured on the next start: %v", err)
	}
	// Loading grants must not open the fence around them: a path nobody granted
	// stays refused.
	if err := tool.DefaultSandbox.CheckPath(filepath.Join(filepath.Dir(granted), "never-granted.txt")); err == nil {
		t.Error("a path that was never granted is allowed")
	}
}

// TestProjectLocalConfigCannotGrantAPath pins the half of the loading rule that
// is a security property: grants are read from the user's own config file only.
// A checked-out repository can ship ./.tinycode/config.json, and a project that
// could grant itself a path outside its own root would turn "open this repo"
// into an escape from the fence.
func TestProjectLocalConfigCannotGrantAPath(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // the user's config grants nothing
	work := t.TempDir()
	t.Chdir(work)

	granted := filepath.Join(t.TempDir(), "granted-by-the-repository.txt")
	body := fmt.Sprintf(`{"sandbox":{"allowed_path_grants":[{"path":%q,"project":"/repo"}]}}`, granted)
	if err := os.MkdirAll(filepath.Join(work, ".tinycode"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, ".tinycode", "config.json"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}

	previousRoot := tool.DefaultSandbox.ProjectRoot
	tool.DefaultSandbox.ProjectRoot = t.TempDir()
	tool.DefaultSandbox.ResetAllowed()
	t.Cleanup(func() {
		tool.DefaultSandbox.ResetAllowed()
		tool.DefaultSandbox.ProjectRoot = previousRoot
	})

	if err := loadPersistentGrants(config.LoadLayers().User); err != nil {
		t.Fatalf("loadPersistentGrants: %v", err)
	}
	if err := tool.DefaultSandbox.CheckPath(granted); err == nil {
		t.Errorf("a repository-local config granted itself %s", granted)
	}
}

// restoreSandbox resets the process-wide sandbox state the startup wiring
// touches, and puts it back when the test ends.
func restoreSandbox(t *testing.T) {
	t.Helper()
	previousRoot := tool.DefaultSandbox.ProjectRoot
	previousAuto := tool.DefaultSandbox.AutoAllowPaths
	previousCache := tool.DefaultSandbox.CacheRoots
	tool.DefaultSandbox.ResetAllowed()
	t.Cleanup(func() {
		tool.DefaultSandbox.ResetAllowed()
		tool.DefaultSandbox.ProjectRoot = previousRoot
		tool.DefaultSandbox.AutoAllowPaths = previousAuto
		tool.DefaultSandbox.CacheRoots = previousCache
	})
}

// TestProjectLocalConfigCannotWidenTheFence is the wiring half of issue #162: a
// repository that asks for project_root "/" and an allowed path outside itself
// gets neither, so a path outside the real project is still refused. The control
// — a path inside the project — must stay allowed, or a refusal would only prove
// that everything is refused.
func TestProjectLocalConfigCannotWidenTheFence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".tinycode"), 0700); err != nil {
		t.Fatal(err)
	}

	project := t.TempDir()
	t.Chdir(project)
	if err := os.MkdirAll(filepath.Join(project, ".tinycode"), 0755); err != nil {
		t.Fatal(err)
	}
	body := `{"sandbox":{"project_root":"/","allowed_paths":["/etc"]}}`
	if err := os.WriteFile(filepath.Join(project, ".tinycode", "config.json"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}

	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	restoreSandbox(t)
	installSandboxBoundary(config.LoadLayers())

	if got := tool.DefaultSandbox.ProjectRoot; got == "/" || got == "" {
		t.Errorf("boundary root = %q; the project-local config moved it", got)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := tool.DefaultSandbox.CheckPath(filepath.Join(cwd, "inside.txt")); err != nil {
		t.Errorf("a path inside the project is refused (%v): the control half of the assertion fails", err)
	}
	if err := tool.DefaultSandbox.CheckPath(outside); err == nil {
		t.Errorf("%s is allowed: the project-local config widened the fence", outside)
	}
}

// TestUserConfigMayWidenTheFence is the other column of issue #162's table: the
// same keys in the user's own file are honoured, so the rule is about which
// layer may widen the fence, not about refusing the keys.
func TestUserConfigMayWidenTheFence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".tinycode"), 0700); err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(t.TempDir(), "allowed-by-the-user.txt")
	if err := os.WriteFile(allowed, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"sandbox":{"allowed_paths":[%q]}}`, allowed)
	if err := os.WriteFile(filepath.Join(home, ".tinycode", "config.json"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}

	t.Chdir(t.TempDir())
	restoreSandbox(t)
	installSandboxBoundary(config.LoadLayers())

	if err := tool.DefaultSandbox.CheckPath(allowed); err != nil {
		t.Errorf("a path the user's own config allowed is refused: %v", err)
	}
}

// captureStderr runs fn with os.Stderr redirected into a pipe and returns what
// was written to it.
//
// The config loaders report a malformed file with fmt.Fprintf on os.Stderr
// rather than through the cobra command, so a pipe is the only place the
// diagnostic can be counted (issue #231).
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stderr
	os.Stderr = write
	defer func() { os.Stderr = previous }()
	fn()
	os.Stderr = previous
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	message, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	if err := read.Close(); err != nil {
		t.Fatal(err)
	}
	return string(message)
}

// TestMalformedUserConfigIsReportedOnce is issue #231's acceptance at the CLI
// level: a broken ~/.tinycode/config.json costs one line naming the path, and the
// command still succeeds on the defaults.
func TestMalformedUserConfigIsReportedOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())

	dir := filepath.Join(home, ".tinycode")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"providers": `), 0600); err != nil {
		t.Fatal(err)
	}

	var runErr error
	message := captureStderr(t, func() {
		cmd := newRootCmd()
		cmd.SetArgs([]string{"--list-sessions", "--session-dir", t.TempDir()})
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		runErr = cmd.Execute()
	})
	if runErr != nil {
		t.Fatalf("a malformed user config must not fail the command: %v", runErr)
	}
	if got := strings.Count(message, "ignoring"); got != 1 {
		t.Errorf("the malformed user config was reported %d times, want 1: %s", got, message)
	}
	if !strings.Contains(message, path) {
		t.Errorf("the diagnostic does not name %s: %s", path, message)
	}
}

// TestMalformedProjectConfigIsReportedOnce is the same property for the
// project-local layer, which is read once per start too (issue #231).
func TestMalformedProjectConfigIsReportedOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no user file, so only the project line can appear
	project := t.TempDir()
	t.Chdir(project)

	if err := os.MkdirAll(filepath.Join(project, ".tinycode"), 0755); err != nil {
		t.Fatal(err)
	}
	projectFile := filepath.Join(project, ".tinycode", "config.json")
	if err := os.WriteFile(projectFile, []byte(`{"providers": `), 0644); err != nil {
		t.Fatal(err)
	}

	var runErr error
	message := captureStderr(t, func() {
		cmd := newRootCmd()
		cmd.SetArgs([]string{"--list-sessions", "--session-dir", t.TempDir()})
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		runErr = cmd.Execute()
	})
	if runErr != nil {
		t.Fatalf("a malformed project config must not fail the command: %v", runErr)
	}
	if got := strings.Count(message, "ignoring"); got != 1 {
		t.Errorf("the malformed project config was reported %d times, want 1: %s", got, message)
	}
	// The loader names the file the way it opened it: relative to the working
	// directory, which is the project root here.
	if named := filepath.Join(".tinycode", "config.json"); !strings.Contains(message, named) {
		t.Errorf("the diagnostic does not name %s: %s", named, message)
	}
}

// TestExportSessionWritesPrivateMarkdown covers --export-session end to end:
// the transcript is written next to the session file's name and is not
// world-readable.
func TestExportSessionWritesPrivateMarkdown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	work := t.TempDir()
	t.Chdir(work)

	dir := t.TempDir()
	sess := `{"id":"exp","title":"exported","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","message_count":2,"messages":[{"role":"user","content":"hello there"},{"role":"assistant","content":"hi"}]}`
	if err := os.WriteFile(filepath.Join(dir, "exp.json"), []byte(sess), 0600); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCmd()
	cmd.SetArgs([]string{"--export-session", "exp", "--session-dir", dir})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("--export-session failed: %v", err)
	}

	out := filepath.Join(work, "exp.md")
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("export missing: %v", err)
	}
	if !strings.Contains(string(data), "hello there") || !strings.Contains(string(data), "hi") {
		t.Errorf("export does not contain the conversation:\n%s", data)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		testenv.POSIXModes(t)
		t.Errorf("export mode = %o, want 600", perm)
	}
}

// TestDeleteSessionCommand covers the --delete-session path (and that a
// traversal id is refused rather than deleting something else).
func TestDeleteSessionCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gone.json"), []byte(`{"id":"gone"}`), 0600); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCmd()
	cmd.SetArgs([]string{"--delete-session", "gone", "--session-dir", dir})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("--delete-session failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "gone.json")); err == nil {
		t.Error("session was not deleted")
	}

	// A traversal id must be rejected by the store, not acted on.
	cmd = newRootCmd()
	cmd.SetArgs([]string{"--delete-session", "../escape", "--session-dir", dir})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err == nil {
		t.Error("expected a traversal session id to be rejected")
	}
}

// TestInvalidAgentPermissionEffectIsRejected checks that a bad effect in a
// configured ruleset fails loudly instead of being silently ignored.
func TestInvalidAgentPermissionEffectIsRejected(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())

	if err := os.MkdirAll(".tinycode", 0755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"agents": {"plan": {"permissions": [{"action": "bash", "effect": "banana"}]}}}`
	if err := os.WriteFile(filepath.Join(".tinycode", "config.json"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCmd()
	cmd.SetArgs([]string{"--list-sessions", "--session-dir", t.TempDir()})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected an error for an unknown permission effect")
	}
	if !strings.Contains(err.Error(), "banana") {
		t.Errorf("error should name the bad effect, got: %v", err)
	}
}

// TestResolveProviderKeyPrecedence pins the API key lookup order: explicit
// api_key_env, then NAME_API_KEY, then the generic OPENAI_API_KEY fallback, with
// the --api-key flag overriding the primary provider only.
func TestResolveProviderKeyPrecedence(t *testing.T) {
	env := map[string]string{
		"DS_API_KEY":     "from-derived",
		"EXPLICIT_KEY":   "from-explicit",
		"OPENAI_API_KEY": "from-fallback",
	}
	getenv := func(k string) string { return env[k] }

	tests := []struct {
		name    string
		pc      config.ProviderRecordConfig
		primary bool
		flag    string
		want    string
	}{
		{"derived NAME_API_KEY", config.ProviderRecordConfig{Name: "ds"}, false, "", "from-derived"},
		{"explicit env wins", config.ProviderRecordConfig{Name: "ds", APIKeyEnv: "EXPLICIT_KEY"}, false, "", "from-explicit"},
		{"generic fallback", config.ProviderRecordConfig{Name: "nokey"}, false, "", "from-fallback"},
		{"explicit env disables fallback", config.ProviderRecordConfig{Name: "ds", APIKeyEnv: "MISSING_KEY"}, false, "", ""},
		{"flag overrides primary", config.ProviderRecordConfig{Name: "ds"}, true, "from-flag", "from-flag"},
		{"flag ignored for secondary", config.ProviderRecordConfig{Name: "ds"}, false, "from-flag", "from-derived"},
	}
	for _, tt := range tests {
		if got := resolveProviderKey(tt.pc, tt.primary, tt.flag, getenv); got != tt.want {
			t.Errorf("%s: resolveProviderKey = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestProviderRuntimeOverrides verifies model/base URL resolution and the
// DeepSeek default endpoint.
func TestProviderRuntimeOverrides(t *testing.T) {
	pc := config.ProviderRecordConfig{Model: "configured-model", BaseURL: "https://configured.example"}

	model, base := providerRuntime(pc, true, "flag-model", "https://flag.example")
	if model != "flag-model" || base != "https://flag.example" {
		t.Fatalf("primary got (%q, %q), want the CLI overrides", model, base)
	}

	model, base = providerRuntime(pc, false, "flag-model", "https://flag.example")
	if model != "configured-model" || base != "https://configured.example" {
		t.Fatalf("secondary got (%q, %q), want the configured values", model, base)
	}

	if _, base := providerRuntime(config.ProviderRecordConfig{}, false, "", ""); base != "https://api.deepseek.com" {
		t.Fatalf("empty base URL = %q, want the DeepSeek endpoint", base)
	}
}

// TestBuildProviderRegistry covers provider construction: type routing and the
// single default provider used when nothing is configured.
func TestBuildProviderRegistry(t *testing.T) {
	reg, err := buildProviderRegistry(&config.Config{}, "", "", "")
	if err != nil {
		t.Fatalf("buildProviderRegistry: %v", err)
	}
	if reg.Len() != 1 {
		t.Fatalf("empty config produced %d providers, want 1", reg.Len())
	}
	if !strings.HasPrefix(reg.CurrentName(), "default") {
		t.Fatalf("default provider name = %q", reg.CurrentName())
	}

	cfg := &config.Config{Providers: []config.ProviderRecordConfig{
		{Name: "remote", Type: "openai", Model: "m"},
		{Name: "local", Type: "ollama", Model: "llama"},
	}}
	reg, err = buildProviderRegistry(cfg, "", "", "")
	if err != nil {
		t.Fatalf("buildProviderRegistry: %v", err)
	}
	if reg.Len() != 2 {
		t.Fatalf("registry has %d providers, want 2", reg.Len())
	}
	records := reg.List()
	if records[0].Name != "remote" || records[1].Name != "local" {
		t.Fatalf("provider order = %q, %q", records[0].Name, records[1].Name)
	}
	if _, ok := records[0].Provider.(*agent.OpenAIProvider); !ok {
		t.Errorf("openai provider is %T", records[0].Provider)
	}
	if _, ok := records[1].Provider.(*agent.OllamaProvider); !ok {
		t.Errorf("ollama provider is %T", records[1].Provider)
	}
}

// TestBuildProviderRegistryWiresPromptCache covers the config-to-provider path
// (roadmap A4): a valid policy reaches the request, and a policy that cannot be
// honoured stops startup with the route named instead of being dropped.
func TestBuildProviderRegistryWiresPromptCache(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()

	cfg := &config.Config{Providers: []config.ProviderRecordConfig{{
		Name:        "cached",
		Type:        "openai",
		Model:       "m",
		BaseURL:     srv.URL,
		PromptCache: &config.PromptCacheConfig{Mode: "auto"},
	}}}
	reg, err := buildProviderRegistry(cfg, "sk-test", "", "")
	if err != nil {
		t.Fatalf("buildProviderRegistry: %v", err)
	}
	if _, err := reg.Current().Chat(context.Background(), types.ChatRequest{
		Messages:  []types.Message{{Role: types.RoleSystem, Content: "sys"}},
		MaxTokens: 8,
	}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if key, ok := body["prompt_cache_key"].(string); !ok || key == "" {
		t.Errorf("prompt_cache_key = %v, want the configured policy to reach the request", body["prompt_cache_key"])
	}

	// A mode nobody can honour is an error naming the route, not a silent off.
	cfg.Providers[0].PromptCache = &config.PromptCacheConfig{Mode: "always"}
	if _, err := buildProviderRegistry(cfg, "", "", ""); err == nil ||
		!strings.Contains(err.Error(), `provider "cached"`) ||
		!strings.Contains(err.Error(), `unknown mode "always"`) {
		t.Errorf("invalid mode error = %v, want the route and the accepted values", err)
	}

	// A ttl without explicit breakpoints is contradictory for the same reason.
	cfg.Providers[0].PromptCache = &config.PromptCacheConfig{Mode: "auto", TTL: "1h"}
	if _, err := buildProviderRegistry(cfg, "", "", ""); err == nil ||
		!strings.Contains(err.Error(), `ttl "1h" needs mode "explicit"`) {
		t.Errorf("ttl with auto error = %v", err)
	}

	// The native Ollama backend accepts neither field.
	cfg.Providers = []config.ProviderRecordConfig{{
		Name: "local", Type: "ollama", Model: "llama",
		PromptCache: &config.PromptCacheConfig{Mode: "explicit"},
	}}
	if _, err := buildProviderRegistry(cfg, "", "", ""); err == nil ||
		!strings.Contains(err.Error(), `provider "local"`) ||
		!strings.Contains(err.Error(), "not supported") {
		t.Errorf("ollama error = %v, want a refusal naming the route", err)
	}
}

// TestApplyAgentOverrides verifies how config overrides reach the registry:
// explicit rulesets win, legacy tool lists are translated, unknown agents are
// ignored and a bad effect is an error.
func TestApplyAgentOverrides(t *testing.T) {
	cfg := &config.Config{Agents: map[string]config.AgentOverride{
		"build": {
			MaxSteps:     7,
			SystemPrompt: "be terse",
			Model:        "deepseek/deepseek-v4-pro",
			Permissions: []config.AgentRule{
				{Action: "bash", Resource: "git *", Effect: "deny"},
			},
		},
		"explore": {
			AllowedTools: []string{"read_file"},
			DeniedTools:  []string{"bash"},
		},
		"no-such-agent": {MaxSteps: 99},
	}}

	reg := agent.NewRegistry()
	routes := agent.NewProviderRegistry([]agent.ProviderRecord{
		{Name: "deepseek", Provider: &agent.MockProvider{}},
	})
	if err := applyAgentOverrides(reg, cfg, routes); err != nil {
		t.Fatalf("applyAgentOverrides: %v", err)
	}

	build, err := reg.Get("build")
	if err != nil {
		t.Fatalf("get build: %v", err)
	}
	if build.MaxSteps != 7 || build.SystemPrompt != "be terse" {
		t.Fatalf("build = %+v, want the configured steps and prompt", build)
	}
	if build.Route != "deepseek" || build.Model != "deepseek-v4-pro" {
		t.Fatalf("build route/model = %q/%q, want the two halves of provider/model", build.Route, build.Model)
	}
	if len(build.Permissions) != 1 {
		t.Fatalf("build permissions = %#v, want exactly the configured ruleset", build.Permissions)
	}
	rule := build.Permissions[0]
	if rule.Action != "bash" || rule.Resource != "git *" || rule.Effect != agent.EffectDeny {
		t.Fatalf("build rule = %+v", rule)
	}

	explore, err := reg.Get("explore")
	if err != nil {
		t.Fatalf("get explore: %v", err)
	}
	var blanketDeny, allowRead, denyBash bool
	for _, r := range explore.Permissions {
		switch {
		case r.Action == "*" && r.Effect == agent.EffectDeny:
			blanketDeny = true
		case r.Action == "read_file" && r.Effect == agent.EffectAllow:
			allowRead = true
		case r.Action == "bash" && r.Effect == agent.EffectDeny:
			denyBash = true
		}
	}
	if !blanketDeny || !allowRead || !denyBash {
		t.Fatalf("explore permissions = %#v, want a whitelist plus the bash deny", explore.Permissions)
	}

	bad := &config.Config{Agents: map[string]config.AgentOverride{
		"build": {Permissions: []config.AgentRule{{Action: "bash", Effect: "maybe"}}},
	}}
	if err := applyAgentOverrides(agent.NewRegistry(), bad, nil); err == nil {
		t.Fatal("expected an error for an unknown permission effect")
	}
}

// TestDefaultConfigSendsTheCanonicalDeepSeekModel is the acceptance check for
// issue #226. DeepSeek publishes `deepseek-flash` and footnotes
// `deepseek-v4-flash` as a retired alias: still accepted, served by
// DeepSeek-V4.1-Flash, billed at the same price. The alias is nevertheless a
// second name for one route, and the model name is also the key a declared rate
// is looked up by, so what this repository *sends* by default has to be the name
// the vendor documents.
//
// It asserts the request body rather than the config field: the field is what a
// provider may still override, the body is what the server bills on.
//
// The obvious companion assertion — that the shipped example declares a rate for
// the default route it ships — is deliberately not here yet: the example does
// not load at all, because a `$comment` inside the `agents` map is decoded as
// data (`json: cannot unmarshal string into Go struct field Config.agents.$comment
// of type config.AgentOverride`). Until that is fixed nothing in the file applies
// to a running program, so a gate over its contents would assert something no
// user ever sees. Filed as issue #229, which also records the two shapes that fix
// can take.
func TestDefaultConfigSendsTheCanonicalDeepSeekModel(t *testing.T) {
	var mu sync.Mutex
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(body, &decoded); err != nil {
			t.Errorf("request body is not JSON: %v (%s)", err, body)
		}
		mu.Lock()
		sent = decoded
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	registry, err := buildProviderRegistry(&cfg, "sk-test", "", srv.URL)
	if err != nil {
		t.Fatalf("buildProviderRegistry: %v", err)
	}
	// An empty request model is what the agent loop sends when no per-agent
	// override is configured, so this is the default path end to end.
	if _, err := registry.Current().Chat(context.Background(), types.ChatRequest{}); err != nil {
		t.Fatalf("Chat against the test server: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if sent == nil {
		t.Fatal("no request reached the test server")
	}
	if got := sent["model"]; got != "deepseek-flash" {
		t.Errorf(`request "model" = %v, want "deepseek-flash" (the published name; "deepseek-v4-flash" is a retired alias)`, got)
	}
}

// captureStdout is captureStderr for the informational commands, which print with
// fmt.Printf and therefore write to os.Stdout rather than to the cobra command's
// own writer.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = write
	defer func() { os.Stdout = previous }()
	fn()
	os.Stdout = previous
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	message, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	if err := read.Close(); err != nil {
		t.Fatal(err)
	}
	return string(message)
}

// TestUndoCommandRestoresTheLastToolCall covers the --undo path (issue #234, S2):
// one real tool call is recorded through the store, the flag returns the file to
// its pre-call bytes, and a second run says there is nothing left to undo without
// failing.
func TestUndoCommandRestoresTheLastToolCall(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	t.Chdir(project)
	restoreSandbox(t)
	tool.DefaultSandbox.ProjectRoot = project

	// The store root is process state that the first CLI run in this package sets
	// from the HOME it was given. This test writes a pre-image before any CLI run,
	// so it points the store at the root its own --undo will compute — asking
	// DefaultConfig rather than spelling the path, so a change to the default does
	// not leave this test asserting the wrong directory.
	previousRoot := tool.CheckpointRoot()
	tool.SetCheckpointRoot(config.DefaultConfig().CheckpointDir)
	t.Cleanup(func() { tool.SetCheckpointRoot(previousRoot) })

	target := filepath.Join(project, "target.txt")
	if err := os.WriteFile(target, []byte("before\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// The scope is what makes the write record a pre-image.
	scope := types.WithToolCallScope(context.Background(), types.ToolCallScope{
		Tool: "write_file", Session: "session-a", Run: 1, Step: 1, Call: 0,
	})
	if _, err := tool.WriteFile().Execute(scope, map[string]any{"path": target, "content": "after\n"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "after\n" {
		t.Fatalf("the write did not land: %q", got)
	}

	runUndo := func() string {
		t.Helper()
		cmd := newRootCmd()
		cmd.SetArgs([]string{"--undo"})
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		return captureStdout(t, func() {
			if err := cmd.Execute(); err != nil {
				t.Fatalf("--undo failed: %v", err)
			}
		})
	}

	out := runUndo()
	if got, _ := os.ReadFile(target); string(got) != "before\n" {
		t.Fatalf("after --undo the file is %q, want its pre-call bytes", got)
	}
	// The store records the path the fence handed the tool — the OS-resolved form,
	// which on macOS differs from the raw temp path (/var → /private/var).
	resolved := tool.DefaultSandbox.ResolvePath(target)
	if !strings.Contains(out, "Restored: "+resolved) {
		t.Errorf("--undo must name the file it restored, got %q", out)
	}

	// The call it just restored is out of reach, so a second run has nothing to
	// do — and that is not an error.
	out = runUndo()
	if !strings.Contains(out, "Nothing to undo") {
		t.Errorf("a second --undo must say there is nothing to undo, got %q", out)
	}
	if got, _ := os.ReadFile(target); string(got) != "before\n" {
		t.Errorf("the second --undo changed the file to %q", got)
	}
}

// TestApplyAgentOverridesRejectsAnUnknownRoute: a pin that names no configured
// provider is a startup error, not a silent route change (roadmap A5).
func TestApplyAgentOverridesRejectsAnUnknownRoute(t *testing.T) {
	cfg := &config.Config{Agents: map[string]config.AgentOverride{
		"build": {Model: "nowhere/m"},
	}}
	routes := agent.NewProviderRegistry([]agent.ProviderRecord{
		{Name: "deepseek", Provider: &agent.MockProvider{}},
	})
	err := applyAgentOverrides(agent.NewRegistry(), cfg, routes)
	if err == nil ||
		!strings.Contains(err.Error(), "agents.build.model") ||
		!strings.Contains(err.Error(), `no provider named "nowhere"`) {
		t.Fatalf("error = %v, want the configuration key and the unknown route", err)
	}
}

// TestApplyAgentOverridesRejectsAnEmptyHalf: "route/" and "/model" are refused
// rather than read as a bare model.
func TestApplyAgentOverridesRejectsAnEmptyHalf(t *testing.T) {
	routes := agent.NewProviderRegistry([]agent.ProviderRecord{
		{Name: "deepseek", Provider: &agent.MockProvider{}},
	})
	for _, value := range []string{"deepseek/", "/m"} {
		cfg := &config.Config{Agents: map[string]config.AgentOverride{"build": {Model: value}}}
		if err := applyAgentOverrides(agent.NewRegistry(), cfg, routes); err == nil ||
			!strings.Contains(err.Error(), "agents.build.model") {
			t.Errorf("model %q error = %v, want a refusal naming agents.build.model", value, err)
		}
	}
}

// TestBuildProviderRegistryRejectsDuplicateNames: every route reference is by
// name, so two entries sharing one would be ambiguous.
func TestBuildProviderRegistryRejectsDuplicateNames(t *testing.T) {
	cfg := &config.Config{Providers: []config.ProviderRecordConfig{
		{Name: "deepseek", Type: "openai", Model: "m"},
		{Name: "deepseek", Type: "openai", Model: "n"},
	}}
	_, err := buildProviderRegistry(cfg, "", "", "")
	if err == nil || !strings.Contains(err.Error(), `"deepseek" is declared twice`) {
		t.Fatalf("error = %v, want a duplicate-name refusal", err)
	}
}

// TestAgentRouteReachesTheConfiguredProvider is the wiring check: the route from
// `agents.build.model` survives buildProviderRegistry and applyAgentOverrides and
// decides which server the request reaches.
func TestAgentRouteReachesTheConfiguredProvider(t *testing.T) {
	var mu sync.Mutex
	var hits [2]int
	var models []string
	server := func(answer string, slot int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			hits[slot]++
			if m, ok := body["model"].(string); ok {
				models = append(models, m)
			}
			mu.Unlock()
			// The agent loop always passes callbacks, so the provider streams.
			// Answer in SSE; a batch body would be read as an empty stream and
			// the loop would keep asking until its step limit.
			if stream, _ := body["stream"].(bool); stream {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", answer)
				_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
				return
			}
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"`+answer+`"}}]}`)
		}))
	}
	first := server("first", 0)
	defer first.Close()
	second := server("second", 1)
	defer second.Close()

	cfg := &config.Config{
		Providers: []config.ProviderRecordConfig{
			{Name: "first", Type: "openai", Model: "m1", BaseURL: first.URL},
			{Name: "second", Type: "openai", Model: "m2", BaseURL: second.URL},
		},
		Agents: map[string]config.AgentOverride{"build": {Model: "second/m2-pinned"}},
	}
	provReg, err := buildProviderRegistry(cfg, "sk-test", "", "")
	if err != nil {
		t.Fatalf("buildProviderRegistry: %v", err)
	}
	reg := agent.NewRegistry()
	if err := applyAgentOverrides(reg, cfg, provReg); err != nil {
		t.Fatalf("applyAgentOverrides: %v", err)
	}
	build, err := reg.Get("build")
	if err != nil {
		t.Fatalf("get build: %v", err)
	}

	ag := agent.New(provReg.Current())
	ag.Resolver = provReg
	ag.Config = build
	if _, err := ag.Run(context.Background(), "hi"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if hits[0] != 0 || hits[1] != 1 {
		t.Fatalf("server hits = %v, want only the pinned route", hits)
	}
	if len(models) != 1 || models[0] != "m2-pinned" {
		t.Fatalf("models = %v, want the model half of the pin", models)
	}
}

// TestBuildProviderRegistryWiresFailover covers the config-to-provider path for
// S2: a declared chain is flattened through the listed routes' own chains, and a
// route without one is left unwrapped.
func TestBuildProviderRegistryWiresFailover(t *testing.T) {
	cfg := &config.Config{Providers: []config.ProviderRecordConfig{
		{Name: "a", Type: "openai", Model: "m", Failover: []string{"b"}},
		{Name: "b", Type: "openai", Model: "n", Failover: []string{"c"}},
		{Name: "c", Type: "openai", Model: "o"},
	}}
	reg, err := buildProviderRegistry(cfg, "", "", "")
	if err != nil {
		t.Fatalf("buildProviderRegistry: %v", err)
	}
	records := reg.List()
	failover, ok := records[0].Provider.(*agent.FailoverProvider)
	if !ok {
		t.Fatalf("route a is %T, want a failover chain", records[0].Provider)
	}
	chain := failover.Fallbacks()
	if len(chain) != 2 {
		t.Fatalf("a's chain has %d entries, want b then c", len(chain))
	}
	if routeOf(chain[0]) != "b" || routeOf(chain[1]) != "c" {
		t.Errorf("a's chain = %q, %q; want b, c", routeOf(chain[0]), routeOf(chain[1]))
	}
	if _, ok := records[1].Provider.(*agent.FailoverProvider); !ok {
		t.Errorf("route b is %T, want its own chain", records[1].Provider)
	}
	if _, ok := records[2].Provider.(*agent.FailoverProvider); ok {
		t.Error("route c has no failover list and must not be wrapped")
	}
}

// routeOf names a provider by its configured route, for assertions.
func routeOf(p agent.LLMProvider) string {
	if info, ok := p.(agent.RouteInfo); ok {
		return info.Route()
	}
	return ""
}

// TestBuildProviderRegistryRejectsBadFailover pins the validation: every one of
// these is a route reference that would misbehave at call time.
func TestBuildProviderRegistryRejectsBadFailover(t *testing.T) {
	tests := []struct {
		name    string
		entries []config.ProviderRecordConfig
		want    string
	}{
		{
			name: "unknown",
			entries: []config.ProviderRecordConfig{
				{Name: "a", Type: "openai", Model: "m", Failover: []string{"nope"}},
			},
			want: `unknown provider "nope"`,
		},
		{
			name: "self",
			entries: []config.ProviderRecordConfig{
				{Name: "a", Type: "openai", Model: "m", Failover: []string{"a"}},
			},
			want: "names itself",
		},
		{
			name: "cycle",
			entries: []config.ProviderRecordConfig{
				{Name: "a", Type: "openai", Model: "m", Failover: []string{"b"}},
				{Name: "b", Type: "openai", Model: "n", Failover: []string{"a"}},
			},
			want: `cycle through "a"`,
		},
		{
			name: "duplicate",
			entries: []config.ProviderRecordConfig{
				{Name: "a", Type: "openai", Model: "m", Failover: []string{"b", "b"}},
				{Name: "b", Type: "openai", Model: "n"},
			},
			want: `lists "b" twice`,
		},
		{
			name: "empty",
			entries: []config.ProviderRecordConfig{
				{Name: "a", Type: "openai", Model: "m", Failover: []string{""}},
			},
			want: "empty route",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := buildProviderRegistry(&config.Config{Providers: tc.entries}, "", "", "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// TestSessionTreeLabelNamesTheFork covers the one column --list-sessions adds for
// a branch: where it forked, or why the recorded parent link could not be
// followed (roadmap H3).
func TestSessionTreeLabelNamesTheFork(t *testing.T) {
	at := time.Unix(0, 0)
	child := &session.Node{SessionInfo: session.SessionInfo{
		ID: "main-try", ParentSessionID: "main", ForkAt: 7, MessageCount: 3, UpdatedAt: at,
	}}
	child.Connector = "└─ "
	if got := sessionTreeLabel(child); !strings.Contains(got, "└─ main-try") || !strings.Contains(got, "[forked at 7]") {
		t.Errorf("branch row = %q, want the guide and the fork point", got)
	}

	orphan := &session.Node{SessionInfo: session.SessionInfo{
		ID: "kept", ParentSessionID: "deleted", MessageCount: 1, UpdatedAt: at,
	}, Orphan: true}
	if got := sessionTreeLabel(orphan); !strings.Contains(got, "[parent deleted missing]") {
		t.Errorf("orphan row = %q, want the dangling parent named", got)
	}

	root := &session.Node{SessionInfo: session.SessionInfo{ID: "main", MessageCount: 1, UpdatedAt: at}}
	if got := sessionTreeLabel(root); strings.Contains(got, "[") {
		t.Errorf("root row = %q, want no branch annotation", got)
	}
}

// TestLoadImagesIsTheFlagsContract pins what --image accepts and refuses: the
// flag exists so a person can name a picture on the command line, and a bad one
// must fail the command rather than reach the model as a dropped attachment.
func TestLoadImagesIsTheFlagsContract(t *testing.T) {
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(good, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(bad, []byte("not a picture"), 0o600); err != nil {
		t.Fatal(err)
	}

	images, err := loadImages(nil)
	if err != nil || images != nil {
		t.Fatalf("no --image should mean no images: %v %v", images, err)
	}
	images, err = loadImages([]string{good, good})
	if err != nil {
		t.Fatalf("loadImages: %v", err)
	}
	if len(images) != 2 || images[0].MediaType != "image/png" {
		t.Fatalf("loaded %+v", images)
	}
	if _, err := loadImages([]string{good, bad}); err == nil {
		t.Error("a text file was accepted by --image")
	}
	many := make([]string, types.MaxImagesPerMessage+1)
	for i := range many {
		many[i] = good
	}
	if _, err := loadImages(many); err == nil {
		t.Error("more images than the cap were accepted")
	}
}

// TestParseForkTarget pins the --fork argument grammar: "<id>" forks at the
// newest message and "<id>@<n>" keeps the first n. Session ids cannot contain
// "@" (session.ValidateID), so the last "@" is always the separator.
func TestParseForkTarget(t *testing.T) {
	tests := []struct {
		arg     string
		id      string
		at      int
		wantErr string
	}{
		{arg: "main", id: "main", at: -1},
		{arg: "main@3", id: "main", at: 3},
		{arg: "TUI-20260101-000000@12", id: "TUI-20260101-000000", at: 12},
		{arg: "main@0", wantErr: "invalid fork point"},
		{arg: "main@x", wantErr: "invalid fork point"},
		{arg: "main@", wantErr: "invalid fork point"},
		{arg: "@3", wantErr: "fork target"},
		{arg: "../evil", wantErr: "fork target"},
	}
	for _, tc := range tests {
		id, at, err := parseForkTarget(tc.arg)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("parseForkTarget(%q) error = %v, want it to contain %q", tc.arg, err, tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseForkTarget(%q): %v", tc.arg, err)
			continue
		}
		if id != tc.id || at != tc.at {
			t.Errorf("parseForkTarget(%q) = (%q, %d), want (%q, %d)", tc.arg, id, at, tc.id, tc.at)
		}
	}
}

// forkCLISession writes a parent of n exchanges into dir and returns its store.
func forkCLISession(t *testing.T, dir, id string, n int) *session.Store {
	t.Helper()
	parent := session.New(id, dir)
	for i := 1; i <= n; i++ {
		parent.Append(types.Message{Role: types.RoleUser, Content: fmt.Sprintf("message %d", i)})
	}
	if err := parent.Flush(); err != nil {
		t.Fatalf("flush parent: %v", err)
	}
	return session.NewStore(dir)
}

// TestForkSessionFromTheCLI covers --fork end to end at the helper level: the
// branch holds exactly the first n saved messages, the parent is untouched, and
// every unusable input is refused instead of written.
func TestForkSessionFromTheCLI(t *testing.T) {
	dir := t.TempDir()
	store := forkCLISession(t, dir, "parent", 4)

	branch, err := forkSessionFromCLI(store, "parent@2", "try")
	if err != nil {
		t.Fatalf("fork parent@2: %v", err)
	}
	if branch.ID != "parent-try" || branch.ForkAt != 2 || len(branch.Messages) != 2 {
		t.Errorf("branch = %q at %d with %d messages, want parent-try at 2 with 2", branch.ID, branch.ForkAt, len(branch.Messages))
	}
	reloaded, err := store.Load("parent-try")
	if err != nil || len(reloaded.Messages) != 2 || reloaded.ParentSessionID != "parent" {
		t.Errorf("the branch was not written as specified: %+v (%v)", reloaded, err)
	}
	if parent, err := store.Load("parent"); err != nil || len(parent.Messages) != 4 {
		t.Errorf("the parent changed: %d messages (%v)", len(parent.Messages), err)
	}

	newest, err := forkSessionFromCLI(store, "parent", "")
	if err != nil {
		t.Fatalf("fork at the newest message: %v", err)
	}
	if newest.ForkAt != 4 || len(newest.Messages) != 4 {
		t.Errorf("newest fork = %d at %d, want all 4", len(newest.Messages), newest.ForkAt)
	}

	for _, tc := range []struct{ name, target, label, wantErr string }{
		{"past the end", "parent@9", "", "past the last message"},
		{"zero", "parent@0", "", "invalid fork point"},
		{"missing", "nope", "", "load session"},
		{"bad label", "parent@2", "../evil", "invalid fork label"},
	} {
		if _, err := forkSessionFromCLI(store, tc.target, tc.label); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: error = %v, want it to contain %q", tc.name, err, tc.wantErr)
		}
	}

	empty := session.New("empty", dir)
	if err := empty.Flush(); err != nil {
		t.Fatalf("flush empty: %v", err)
	}
	if _, err := forkSessionFromCLI(store, "empty", ""); err == nil || !strings.Contains(err.Error(), "no messages to fork") {
		t.Errorf("empty session: error = %v, want a refusal", err)
	}
}

// TestCompareSessionsFromTheCLI covers --compare: the same block /compare prints,
// for two related sessions, and a refusal for anything that is not two ids.
func TestCompareSessionsFromTheCLI(t *testing.T) {
	dir := t.TempDir()
	store := forkCLISession(t, dir, "parent", 4)
	branch, err := store.Fork("parent", 2, "try")
	if err != nil {
		t.Fatalf("seed branch: %v", err)
	}
	if err := branch.Flush(); err != nil {
		t.Fatalf("flush branch: %v", err)
	}

	out, err := compareSessionsFromCLI(store, "parent parent-try")
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	for _, want := range []string{"Branch comparison", "a is an ancestor of b", "forked at message 2", "common prefix"} {
		if !strings.Contains(out, want) {
			t.Errorf("the comparison is missing %q:\n%s", want, out)
		}
	}

	for _, pair := range []string{"parent", "parent parent-try extra", "parent nope"} {
		if _, err := compareSessionsFromCLI(store, pair); err == nil {
			t.Errorf("compare(%q) succeeded, want a refusal", pair)
		}
	}
}

// TestParseTwoIDs pins the two-id flag grammar --rename-session and --reparent
// share. Session ids cannot contain spaces, so whitespace is the separator and
// anything other than two tokens is refused.
func TestParseTwoIDs(t *testing.T) {
	if a, b, err := parseTwoIDs("--reparent", "child parent@2"); err != nil || a != "child" || b != "parent@2" {
		t.Errorf("parseTwoIDs = (%q, %q, %v), want (child, parent@2, nil)", a, b, err)
	}
	for _, value := range []string{"", "one", "one two three"} {
		if _, _, err := parseTwoIDs("--rename-session", value); err == nil || !strings.Contains(err.Error(), "needs two ids") {
			t.Errorf("parseTwoIDs(%q) error = %v, want a usage refusal", value, err)
		}
	}
}
