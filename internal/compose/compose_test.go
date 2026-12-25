package compose

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/config"
)

func TestLoadProjectContextNoFile(t *testing.T) {
	dir := t.TempDir()
	oldDir, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(oldDir)

	ctx := projectContext()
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

	ctx := projectContext()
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

	ctx := projectContext()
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

	ctx := projectContext()
	if ctx != "agents content" {
		t.Errorf("expected AGENTS.md content (first match), got %q", ctx)
	}
}

// TestApplyAgentOverrides verifies how config overrides reach the registry:
// explicit rulesets win, legacy tool lists are translated, unknown agents are
// ignored and a bad effect is an error.
func TestApplyAgentOverrides(t *testing.T) {
	zeroTemp, zeroSeed := 0.0, 0
	cfg := &config.Config{Agents: map[string]config.AgentOverride{
		"build": {
			MaxSteps:     7,
			SystemPrompt: "be terse",
			Model:        "deepseek/deepseek-v4-pro",
			Temperature:  &zeroTemp,
			Seed:         &zeroSeed,
			MaxTokens:    123,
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
	if err := ApplyAgentOverrides(reg, cfg, routes); err != nil {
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
	if build.Temperature == nil || *build.Temperature != 0 || build.Seed == nil || *build.Seed != 0 {
		t.Fatalf("build sampling = %v / %v, want the explicit zeros", build.Temperature, build.Seed)
	}
	if build.MaxTokens != 123 {
		t.Fatalf("build max_tokens = %d, want 123", build.MaxTokens)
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
	if err := ApplyAgentOverrides(agent.NewRegistry(), bad, nil); err == nil {
		t.Fatal("expected an error for an unknown permission effect")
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
	err := ApplyAgentOverrides(agent.NewRegistry(), cfg, routes)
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
		if err := ApplyAgentOverrides(agent.NewRegistry(), cfg, routes); err == nil ||
			!strings.Contains(err.Error(), "agents.build.model") {
			t.Errorf("model %q error = %v, want a refusal naming agents.build.model", value, err)
		}
	}
}

// TestTheCompositionRegistersTheDocumentedTools closes the gap issue #188 left
// open: the tool package's registry test compares definitions with the docs,
// this one compares what the composition actually registers. The goal tool is
// the TUI's alone (a goal is session state), so it is the one documented name a
// headless composition does not carry, and MCP tools are named at runtime by
// their server.
func TestTheCompositionRegistersTheDocumentedTools(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cfg := config.DefaultConfig()
	cfg.MaxConsecutiveEmpty = 3
	providers := agent.NewProviderRegistry([]agent.ProviderRecord{
		{Name: "mock", Provider: &agent.MockProvider{}},
	})
	built, err := New(Settings{Config: &cfg, Providers: providers})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	if built.Agent.MaxConsecutiveEmpty != 3 {
		t.Errorf("composed MaxConsecutiveEmpty = %d, want the configured 3", built.Agent.MaxConsecutiveEmpty)
	}

	registered := map[string]bool{}
	for _, registeredTool := range built.Agent.Tools {
		registered[registeredTool.Name] = true
	}
	documented := documentedToolRegistry(t)
	delete(documented, "mcp_*") // a runtime family, never a static name
	delete(documented, "goal")  // added by the TUI, not by the composition

	if len(registered) < 20 {
		t.Fatalf("the composition registered only %d tools; the check is broken, not the docs", len(registered))
	}
	for name := range documented {
		if !registered[name] {
			t.Errorf("the composition does not register %q, which the registry documents", name)
		}
	}
	for name := range registered {
		if !documented[name] {
			t.Errorf("the composition registers %q, which the registry does not document", name)
		}
	}
}

// documentedToolRegistry reads CODEBASE.md's Complete Tool Name Registry, the
// same table the tool package's test reads.
func documentedToolRegistry(t *testing.T) map[string]bool {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this test file, so the comparison cannot be trusted")
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
	data, err := os.ReadFile(filepath.Join(root, "CODEBASE.md"))
	if err != nil {
		t.Fatalf("read CODEBASE.md: %v", err)
	}
	// Only that one table: CODEBASE.md holds other tables whose first column is
	// a package, a plan or an agent name.
	const heading = "### Complete Tool Name Registry"
	lines := strings.Split(string(data), "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == heading {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("CODEBASE.md no longer has a %q heading; this test reads that table", heading)
	}
	row := regexp.MustCompile("^\\| `([a-z][a-z0-9_]*|mcp_\\*)`")
	names := map[string]bool{}
	for _, line := range lines[start+1:] {
		if strings.HasPrefix(line, "### ") {
			break
		}
		if m := row.FindStringSubmatch(line); m != nil {
			names[m[1]] = true
		}
	}
	if len(names) < 20 {
		t.Fatalf("found only %d registry rows; the scan is broken, not the code", len(names))
	}
	return names
}

// TestAFaultFromTheEnvironmentWrapsTheNamedTool is the F7 seam: with
// TINYCODE_FAULT set the composition wraps the named tool, and without it the
// tool is the product's own.
func TestAFaultFromTheEnvironmentWrapsTheNamedTool(t *testing.T) {
	homeAndDir := func(t *testing.T) {
		t.Helper()
		t.Setenv("HOME", t.TempDir())
		t.Chdir(t.TempDir())
	}
	compose := func(t *testing.T) agent.Tool {
		t.Helper()
		cfg := config.DefaultConfig()
		cfg.MaxConsecutiveEmpty = 3
		providers := agent.NewProviderRegistry([]agent.ProviderRecord{
			{Name: "mock", Provider: &agent.MockProvider{}},
		})
		built, err := New(Settings{Config: &cfg, Providers: providers})
		if err != nil {
			t.Fatalf("compose: %v", err)
		}
		for _, tool := range built.Agent.Tools {
			if tool.Name == "run_tests" {
				return tool
			}
		}
		t.Fatal("the composition registered no run_tests")
		return agent.Tool{}
	}

	homeAndDir(t)
	t.Setenv("TINYCODE_FAULT", "run_tests_unparseable")
	faulted := compose(t)
	out, err := faulted.Execute(context.Background(), map[string]any{})
	if err != nil {
		t.Fatalf("faulted run_tests: %v", err)
	}
	if !strings.Contains(out, "could not be parsed") {
		t.Fatalf("TINYCODE_FAULT did not wrap run_tests: %q", out)
	}

	homeAndDir(t)
	t.Setenv("TINYCODE_FAULT", "")
	clean := compose(t)
	cleanOut, _ := clean.Execute(context.Background(), map[string]any{})
	if strings.Contains(cleanOut, "could not be parsed") {
		t.Fatalf("the clean composition carried the fault: %q", cleanOut)
	}
}

// TestAnUnknownFaultRefusesToCompose: a typo must not run as a clean arm.
func TestAnUnknownFaultRefusesToCompose(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("TINYCODE_FAULT", "invented")
	cfg := config.DefaultConfig()
	providers := agent.NewProviderRegistry([]agent.ProviderRecord{
		{Name: "mock", Provider: &agent.MockProvider{}},
	})
	if _, err := New(Settings{Config: &cfg, Providers: providers}); err == nil {
		t.Fatal("compose accepted a fault outside the list")
	}
}
