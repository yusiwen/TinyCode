// Package compose builds the agent the CLI runs, once, so the TUI, the
// one-shot path and a headless front end (the service's `serve`) share one
// composition instead of a copy each (issue #412).
//
// It owns the parts that are the same whoever the caller is: the agent's
// settings, the trajectory and memory stores, the hooks, and the tool
// registrations. What is the caller's remains the caller's: the provider
// registry, the sandbox boundary installed before this runs, the session store,
// and the informational commands that must not connect MCP servers.
package compose

import (
	"context"
	"fmt"
	"strings"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/config"
	"github.com/yusiwen/tinycode/goal"
	"github.com/yusiwen/tinycode/hook"
	"github.com/yusiwen/tinycode/internal/fault"
	"github.com/yusiwen/tinycode/internal/notify"
	"github.com/yusiwen/tinycode/lsp"
	"github.com/yusiwen/tinycode/skill"
	"github.com/yusiwen/tinycode/tlog"
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/types"
	"github.com/yusiwen/tinycode/verify"
)

// Settings is what the composition needs from the process that owns it.
type Settings struct {
	// Config is the merged configuration a run reads.
	Config *config.Config
	// Layers carries the user's own configuration where only that layer may
	// answer (trajectory capture, memory egress, hooks).
	Layers config.Layers
	// Providers is the route registry the agent resolves its provider through.
	Providers *agent.ProviderRegistry
}

// Built is what the composition created. The agent is the run's driver; the two
// stores are the TUI's session state, handed back so the interface and the tool
// share one instance.
type Built struct {
	Agent *agent.Agent
	// Registry is the agent registry the run resolves its per-agent
	// configuration through (mode, permissions, model pin).
	Registry *agent.Registry
	Todos    *tool.TodoStore
	Goals    *goal.Service
}

// New builds the agent and registers its tools.
func New(s Settings) (*Built, error) {
	if s.Config == nil {
		return nil, fmt.Errorf("compose: no configuration")
	}
	if s.Providers == nil {
		return nil, fmt.Errorf("compose: no provider registry")
	}

	reg := agent.NewRegistry()
	if err := ApplyAgentOverrides(reg, s.Config, s.Providers); err != nil {
		return nil, err
	}
	if s.Config.DefaultMode != "" {
		reg.Set(s.Config.DefaultMode)
	}

	ag := agent.New(s.Providers.Current())
	// A route pinned on an agent is resolved through the registry at call
	// time, so a session-wide switch does not silently override the pin
	// (roadmap A5).
	ag.Resolver = s.Providers
	aCfg := reg.Current()
	ag.Config = aCfg
	ag.ShowThinking = true

	// Context window, compression threshold and truncation limits come
	// from the config (defaults: 1M / 500K, see config.DefaultConfig).
	// The fallbacks keep the agent usable if a config zeroes them.
	ag.ContextLength = s.Config.ContextLength
	if ag.ContextLength <= 0 {
		ag.ContextLength = 1000000
	}
	ag.CompressionThreshold = s.Config.CompressionThreshold
	if ag.CompressionThreshold <= 0 {
		ag.CompressionThreshold = ag.ContextLength / 2
	}
	// Cumulative token budgets (0 = unlimited, the default).
	ag.BudgetTokensPerRun, ag.BudgetTokensPerSession = s.Config.TokenBudgets()
	ag.MaxConsecutiveEmpty = s.Config.MaxConsecutiveEmpty
	// Declared prices price a call whose route reported no charge. An
	// empty table prices nothing, which the agent reports as an unknown
	// cost rather than as zero. A malformed schedule is fatal here: see
	// priceTable.
	table, err := priceTable(s.Config)
	if err != nil {
		return nil, err
	}
	ag.PriceTable = table

	// Every run leaves a record, because a run that leaves nothing behind
	// cannot be compared with another one. The directory is registered
	// with the tool layer first, so a tool cannot write the evidence it
	// is being measured by. capture is taken from the user's own config
	// only when it names "full": see ResolveTrajectoryCapture.
	spec := s.Config.TrajectorySpec()
	if spec.Enabled {
		capture, ignored := s.Layers.User.ResolveTrajectoryCapture(s.Config)
		if ignored {
			tlog.Warn("config", "project_local_capture_full_ignored",
				"reason", "capture: full writes tool text to disk; only the user's own config may ask for it")
		}
		tool.SetTrajectoryRoot(spec.Dir)
		ag.Trajectory = agent.NewTrajectory(spec.Dir, capture)
		ag.TrajectoryMaxRuns = spec.MaxRuns
		ag.TrajectoryMaxBytes = spec.MaxBytes
	}
	// Memory: recall reads a store at the top of every run, so the store
	// is built once here. The local backend is the default, and its
	// directory is registered with the tool layer before anything can
	// recall from it — the same treatment the checkpoint and trajectory
	// stores get, for the same reason: a fact the agent could rewrite is
	// not one. A network backend is honoured only from the user's own
	// config file (see UserLayer.ResolveMemory); a project-local request
	// is dropped and says so, because it would send every prompt away.
	memSpec, memEgressIgnored := s.Layers.User.ResolveMemory(s.Config)
	if memEgressIgnored {
		tlog.Warn("config", "project_local_memory_egress_ignored",
			"reason", "a network memory backend sends prompt text off the machine; only the user's own config may ask for it")
	}
	if memSpec.Enabled {
		store, err := memoryStore(memSpec, tool.DefaultSandbox.ProjectRoot)
		if err != nil {
			// A store that cannot be opened is not a reason to refuse to
			// start: memory is an aid, and the run works without it.
			tlog.Warn("config", "memory unavailable", "error", err)
		} else {
			ag.Memory = store
			ag.MemoryMode = agent.MemoryModeAuto
			ag.MemoryRecallLimit = memSpec.RecallLimit
			if memSpec.Backend == config.MemoryBackendLocal {
				tool.SetMemoryRoot(memSpec.Dir)
			}
		}
	}
	// Hooks are commands that run automatically, so only the user's own
	// file may declare them: a cloned repository that could add a
	// post_tool_use hook would run its command on every write (roadmap
	// C4). A project-local section is dropped here and says so.
	hooks, hooksIgnored := s.Layers.ResolveHooks()
	if hooksIgnored {
		tlog.Warn("config", "project_local_hooks_ignored",
			"reason", "hooks run commands automatically; only the user's own config may declare them")
	}
	if runner := hook.New(hooks, tool.DefaultSandbox.ProjectRoot); !runner.Empty() {
		ag.Hooks = runner
	}

	if s.Config.Truncation != nil {
		agent.SetTruncationConfig(s.Config.Truncation.MaxLines, s.Config.Truncation.MaxBytes,
			s.Config.Truncation.MaxTokens, s.Config.Truncation.TailLines, config.ExpandPath(s.Config.Truncation.OutputDir))
	}
	if s.Config.SearXNGURL != "" {
		tool.SetSearXNG(s.Config.SearXNGURL)
	}
	// A finished background task announces itself, unless the user said
	// off. The absent section is not silence: see internal/notify for why
	// the default is on and terminal-only.
	channel, minDuration := s.Config.NotifyPolicy()
	notify.Configure(notify.Config{
		Channel:     notify.Channel(channel),
		MinDuration: minDuration,
	})

	// Load project context files (AGENTS.md, CLAUDE.md, .tinycode.md)
	if ctx := projectContext(); ctx != "" {
		if aCfg.SystemPrompt != "" {
			aCfg.SystemPrompt += "\n\n<project-context>\n" + ctx + "\n</project-context>"
		} else {
			aCfg.SystemPrompt = "Project context:\n\n" + ctx
		}
	}
	// Inject available skills index into system prompt
	if skillIndex := skill.DiscoveredNames("."); skillIndex != "" {
		aCfg.SystemPrompt += skillIndex
	}
	if s.Config.ShowThinking != nil {
		ag.ShowThinking = *s.Config.ShowThinking
	}
	if s.Config.Verbose != nil {
		ag.Verbose = *s.Config.Verbose
	}

	// ── Register tools (grouped by category) ──

	// Shell & File system
	ag.AddTool(agent.Tool{
		Name: tool.Bash().Name, Description: tool.Bash().Description,
		Parameters: tool.Bash().Parameters, Execute: tool.Bash().Execute,
	})
	ag.AddTool(agent.Tool{
		Name: tool.ReadFile().Name, Description: tool.ReadFile().Description,
		Parameters: tool.ReadFile().Parameters, Execute: tool.ReadFile().Execute,
	})
	ag.AddTool(agent.Tool{
		Name: tool.WriteFile().Name, Description: tool.WriteFile().Description,
		Parameters: tool.WriteFile().Parameters, Execute: tool.WriteFile().Execute,
	})
	ag.AddTool(agent.Tool{
		Name: tool.SearchFiles().Name, Description: tool.SearchFiles().Description,
		Parameters: tool.SearchFiles().Parameters, Execute: tool.SearchFiles().Execute,
	})

	// Line-level editing
	ed := tool.Edit()
	ag.AddTool(agent.Tool{
		Name: ed.Name, Description: ed.Description,
		Parameters: ed.Parameters, Execute: ed.Execute,
	})
	ap := tool.ApplyPatch()
	ag.AddTool(agent.Tool{
		Name: ap.Name, Description: ap.Description,
		Parameters: ap.Parameters, Execute: ap.Execute,
	})

	// Git
	gs := tool.GitStatus()
	ag.AddTool(agent.Tool{
		Name: gs.Name, Description: gs.Description,
		Parameters: gs.Parameters, Execute: gs.Execute,
	})
	gd := tool.GitDiff()
	ag.AddTool(agent.Tool{
		Name: gd.Name, Description: gd.Description,
		Parameters: gd.Parameters, Execute: gd.Execute,
	})
	gc := tool.GitCommit()
	ag.AddTool(agent.Tool{
		Name: gc.Name, Description: gc.Description,
		Parameters: gc.Parameters, Execute: gc.Execute,
	})
	gb := tool.GitBranch()
	ag.AddTool(agent.Tool{
		Name: gb.Name, Description: gb.Description,
		Parameters: gb.Parameters, Execute: gb.Execute,
	})
	gl := tool.GitLog()
	ag.AddTool(agent.Tool{
		Name: gl.Name, Description: gl.Description,
		Parameters: gl.Parameters, Execute: gl.Execute,
	})

	// The project's suite (roadmap C5). Registered always: discovery is
	// what makes it work without configuration, and a project without a
	// test command gets an answer that says how to add one. The auto mode
	// is the opt-in half, because it spends the project's time on every
	// write.
	tests := verify.Settings{Dir: tool.DefaultSandbox.ProjectRoot}
	if s.Config.Test != nil {
		tests.Config = verify.Config{
			Command:        s.Config.Test.Command,
			TimeoutMS:      s.Config.Test.TimeoutMS,
			MaxOutputBytes: s.Config.Test.MaxOutputBytes,
		}
		ag.TestAfterWrite = s.Config.Test.AutoAfterWrite
	}
	ag.Tests = &tests
	rt := tool.RunTests(tests)
	ag.AddTool(agent.Tool{
		Name: rt.Name, Description: rt.Description,
		Parameters: rt.Parameters, Execute: rt.Execute,
	})

	// Web tools
	ws := tool.WebSearch()
	ag.AddTool(agent.Tool{
		Name: ws.Name, Description: ws.Description,
		Parameters: ws.Parameters, Execute: ws.Execute,
	})
	we := tool.WebExtract()
	ag.AddTool(agent.Tool{
		Name: we.Name, Description: we.Description,
		Parameters: we.Parameters, Execute: we.Execute,
	})
	wb := tool.WebExtractBrowser()
	ag.AddTool(agent.Tool{
		Name: wb.Name, Description: wb.Description,
		Parameters: wb.Parameters, Execute: wb.Execute,
	})

	// LSP tools. They read files through a language server, so they are
	// wrapped in the sandbox path gate (the lsp package cannot import
	// tool itself).
	ag.AddTool(tool.WithPathGate(lsp.ToolFactory(lsp.ToolGoToDefinition)))
	ag.AddTool(tool.WithPathGate(lsp.ToolFactory(lsp.ToolFindReferences)))
	ag.AddTool(tool.WithPathGate(lsp.ToolFactory(lsp.ToolHover)))
	ag.AddTool(tool.WithPathGate(lsp.ToolFactory(lsp.ToolDocumentSymbols)))

	// Skills
	ls := tool.LoadSkill()
	ag.AddTool(agent.Tool{
		Name: ls.Name, Description: ls.Description,
		Parameters: ls.Parameters, Execute: ls.Execute,
	})
	sm := tool.SkillManage()
	ag.AddTool(agent.Tool{
		Name: sm.Name, Description: sm.Description,
		Parameters: sm.Parameters, Execute: sm.Execute,
	})

	// Fault injection is the evaluation's (roadmap F7): off unless this process
	// was started with TINYCODE_FAULT naming one of the faults. It is applied
	// here, before the task tool snapshots the list, so a sub-agent's copy is the
	// same world the parent sees; a tool the build does not register is refused
	// rather than silently left as a clean arm.
	if name := fault.FromEnv(); name != "" {
		if !fault.Known(name) {
			return nil, fmt.Errorf("compose: unknown %s=%q (known: %s)", fault.EnvName, name, strings.Join(fault.Names, ", "))
		}
		if !fault.HasTools(ag.Tools, name) {
			return nil, fmt.Errorf("compose: fault %q names a tool this build does not register", name)
		}
		wrapped, err := fault.Install(ag.Tools, name)
		if err != nil {
			return nil, err
		}
		ag.Tools = wrapped
	}

	// Task tool — delegates to sub-agents (explore, general)
	bgTaskMgr := tool.NewBackgroundTaskManager()
	allToolList := ag.Tools // snapshot of tools registered so far
	taskTool := tool.TaskTool(&tool.TaskToolDeps{
		// A sub-agent resolves its own route (or the active provider when
		// it has none) at the moment it starts, rather than inheriting a
		// provider captured here at startup (roadmap A5).
		ResolveProvider: s.Providers.Resolve,
		AllTools:        allToolList,
		BgTaskMgr:       bgTaskMgr,
		Worktrees:       s.Config.Parallel != nil && s.Config.Parallel.Worktrees,
		// Sub-agents enforce the same limits against their own spend.
		BudgetTokensPerRun:     ag.BudgetTokensPerRun,
		BudgetTokensPerSession: ag.BudgetTokensPerSession,
		MaxConsecutiveEmpty:    ag.MaxConsecutiveEmpty,
		PriceTable:             ag.PriceTable,
		ParentRun:              ag.CurrentRun,
		GetAgentConfig: func(name string) *agent.AgentConfig {
			cfg, err := reg.Get(name)
			if err != nil {
				return nil
			}
			return cfg
		},
	})
	ag.AddTool(agent.Tool{
		Name: taskTool.Name, Description: taskTool.Description,
		Parameters: taskTool.Parameters, Execute: taskTool.Execute,
	})
	// Task collect tool
	tc := tool.TaskCollectTool(bgTaskMgr)
	ag.AddTool(agent.Tool{
		Name: tc.Name, Description: tc.Description,
		Parameters: tc.Parameters, Execute: tc.Execute,
	})

	// Todo tool with shared store
	todoStore := tool.NewTodoStore()
	ag.TodoStorer = todoStore
	td := tool.Todo(todoStore)
	ag.AddTool(agent.Tool{
		Name: td.Name, Description: td.Description,
		Parameters: td.Parameters, Execute: td.Execute,
	})

	// Goal service. The /goal command and the goal tool share it; the
	// session file is the only durable copy, written by the TUI.
	goals := goal.NewService()
	// One number for both creators: the /goal command and the goal tool.
	goals.DefaultRounds = s.Config.GoalSettings().MaxRounds

	// Sandbox
	ag.AddTool(tool.SandboxAllowTool())
	// Wire LLM summarizer for web_extract (content >5000 chars). It
	// resolves the active route per call: a provider switch made after
	// startup must reach it (roadmap A5).
	tool.SetSummarizer(func(ctx context.Context, content string) (string, error) {
		provider, err := s.Providers.Resolve("")
		if err != nil {
			return "", err
		}
		resp, err := provider.Chat(ctx, types.ChatRequest{
			Messages: []types.Message{
				{Role: types.RoleSystem, Content: "Summarize the following web page content in 3-5 sentences. Focus on key facts, data, and conclusions."},
				{Role: types.RoleUser, Content: content[:min(len(content), 8000)]},
			},
		})
		if err != nil {
			return "", err
		}
		return resp.Content, nil
	})
	return &Built{Agent: ag, Registry: reg, Todos: todoStore, Goals: goals}, nil
}
