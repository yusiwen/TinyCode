package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/config"
	"github.com/yusiwen/tinycode/goal"
	"github.com/yusiwen/tinycode/hook"
	"github.com/yusiwen/tinycode/i18n"
	"github.com/yusiwen/tinycode/internal/home"
	"github.com/yusiwen/tinycode/internal/notify"
	"github.com/yusiwen/tinycode/lsp"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/skill"
	"github.com/yusiwen/tinycode/tlog"
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/tui"
	"github.com/yusiwen/tinycode/types"
	"github.com/yusiwen/tinycode/verify"
)

// Build-time overrides (set via ldflags in Makefile)
var (
	Version   = "0.0.7"
	CommitSHA = "unknown"
	BuildTime = "unknown"
)

func init() {
	godotenv.Load(filepath.Join(".tinycode", ".env"))
	godotenv.Load(filepath.Join(os.Getenv("HOME"), ".tinycode", ".env"))
}

func main() {
	// The confinement launcher is this same binary, re-exec'd. It is
	// intercepted before anything else — before cobra and before the dotenv
	// init above would matter — because its whole job is to apply a kernel
	// boundary and then replace the process with the command.
	if len(os.Args) > 1 && os.Args[1] == tool.SandboxLauncherCommand {
		os.Exit(tool.RunSandboxLauncher(os.Args[2:]))
	}
	if err := newRootCmd().Execute(); err != nil {
		log.Fatal(err)
	}
}

// newRootCmd builds the CLI command tree. It is a function rather than a
// package-level variable so tests can execute the real command with isolated
// flags (for example to prove that the informational commands never touch
// session files).
func newRootCmd() *cobra.Command {
	var apiKey string
	var baseURL string
	var model string
	var sessionDir string
	var logLevel string
	var resume string
	var listSessions bool
	var deleteSession string
	var exportSession string
	var listTrajectories bool
	var showTrajectory string
	var searchSessions string
	var listGrants bool
	var revokeGrant string
	var undoLast bool
	var lang string
	var imagePaths []string
	var forkTarget string
	var forkLabel string
	var comparePair string
	var renameSession string
	var reparent string

	rootCmd := &cobra.Command{
		Use:     "tinycode",
		Short:   "TinyCode - AI coding agent in Go",
		Version: fmt.Sprintf("%s (commit %s, built %s)", Version, CommitSHA, BuildTime),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Both configuration files are read once, here, and the value is
			// passed to every reader below. A reader that opened a layer again
			// reported a malformed file a second time, and two readers of one
			// start could disagree if the file changed in between (issue #231).
			layers := config.LoadLayers()
			cfg := layers.Config()

			// The interface language is chosen before anything is printed. The
			// flag wins over the file, and both lose to nothing: the environment
			// and the locale are consulted last, in the order docs/i18n.md
			// documents. A language nobody supports is skipped, not fatal.
			configured := cfg.Language
			if lang != "" {
				configured = lang
			}
			i18n.SetLanguage(i18n.Detect(configured, os.Getenv))

			// Initialize logger
			logDir := filepath.Join(expandPath(cfg.SessionDir), "..", "log")
			lvl := tlog.ParseLevel(cfg.LogLevel)
			if envLevel := os.Getenv("LOG_LEVEL"); envLevel != "" {
				lvl = tlog.ParseLevel(envLevel)
			}
			if logLevel != "" {
				lvl = tlog.ParseLevel(logLevel)
			}
			tlog.Init(logDir, lvl)
			defer tlog.Close()
			tlog.Info("main", "startup", "version", "dev")

			// Expand $HOME in sessionDir
			if sessionDir != "" {
				cfg.SessionDir = expandPath(sessionDir)
			} else {
				cfg.SessionDir = expandPath(cfg.SessionDir)
			}

			// Build provider registry from config
			provReg, err := buildProviderRegistry(&cfg, apiKey, model, baseURL)
			if err != nil {
				return err
			}

			// Wire sandbox config first. The keys that can widen the fence come
			// from the user's own file: ./.tinycode/config.json is checked out
			// with the repository, so a project-local project_root or
			// allowed_paths would let that repository widen — or remove — the
			// boundary it is meant to run inside (issue #162). Deny rules a
			// project adds are kept: they only narrow.
			installSandboxBoundary(layers)
			if cfg.Sandbox != nil && len(cfg.Sandbox.DenyCommands) > 0 {
				tool.DefaultSandbox.DenyCommands = append(
					tool.DefaultSandbox.DenyCommands, cfg.Sandbox.DenyCommands...)
			}
			applySandboxCapabilityPolicy(&cfg, layers.User)

			// The language server workspace is the project, not the directory that
			// stores sessions — and it is the same root the fence was just built
			// around, so "inside the project" means one thing to both. Reading it
			// from the merged config is what let a repository point the language
			// server at / while the fence still called the repository the project.
			if cfg.LSP != nil && cfg.LSP.Enabled {
				lsp.Init(tool.DefaultSandbox.ProjectRoot)
			}

			reg := agent.NewRegistry()
			if err := applyAgentOverrides(reg, &cfg, provReg); err != nil {
				return err
			}
			if cfg.DefaultMode != "" {
				reg.Set(cfg.DefaultMode)
			}

			ag := agent.New(provReg.Current())
			// A route pinned on an agent is resolved through the registry at call
			// time, so a session-wide switch does not silently override the pin
			// (roadmap A5).
			ag.Resolver = provReg
			aCfg := reg.Current()
			ag.Config = aCfg
			ag.ShowThinking = true

			// Context window, compression threshold and truncation limits come
			// from the config (defaults: 1M / 500K, see config.DefaultConfig).
			// The fallbacks keep the agent usable if a config zeroes them.
			ag.ContextLength = cfg.ContextLength
			if ag.ContextLength <= 0 {
				ag.ContextLength = 1000000
			}
			ag.CompressionThreshold = cfg.CompressionThreshold
			if ag.CompressionThreshold <= 0 {
				ag.CompressionThreshold = ag.ContextLength / 2
			}
			// Cumulative token budgets (0 = unlimited, the default).
			ag.BudgetTokensPerRun, ag.BudgetTokensPerSession = cfg.TokenBudgets()
			// Declared prices price a call whose route reported no charge. An
			// empty table prices nothing, which the agent reports as an unknown
			// cost rather than as zero. A malformed schedule is fatal here: see
			// priceTable.
			table, err := priceTable(&cfg)
			if err != nil {
				return err
			}
			ag.PriceTable = table

			// Every run leaves a record, because a run that leaves nothing behind
			// cannot be compared with another one. The directory is registered
			// with the tool layer first, so a tool cannot write the evidence it
			// is being measured by. capture is taken from the user's own config
			// only when it names "full": see ResolveTrajectoryCapture.
			spec := cfg.TrajectorySpec()
			if spec.Enabled {
				capture, ignored := layers.User.ResolveTrajectoryCapture(&cfg)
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
			memSpec, memEgressIgnored := layers.User.ResolveMemory(&cfg)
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
			hooks, hooksIgnored := layers.ResolveHooks()
			if hooksIgnored {
				tlog.Warn("config", "project_local_hooks_ignored",
					"reason", "hooks run commands automatically; only the user's own config may declare them")
			}
			if runner := hook.New(hooks, tool.DefaultSandbox.ProjectRoot); !runner.Empty() {
				ag.Hooks = runner
			}

			if cfg.Truncation != nil {
				agent.SetTruncationConfig(cfg.Truncation.MaxLines, cfg.Truncation.MaxBytes,
					cfg.Truncation.MaxTokens, cfg.Truncation.TailLines, expandPath(cfg.Truncation.OutputDir))
			}
			if cfg.SearXNGURL != "" {
				tool.SetSearXNG(cfg.SearXNGURL)
			}
			// A finished background task announces itself, unless the user said
			// off. The absent section is not silence: see internal/notify for why
			// the default is on and terminal-only.
			channel, minDuration := cfg.NotifyPolicy()
			notify.Configure(notify.Config{
				Channel:     notify.Channel(channel),
				MinDuration: minDuration,
			})

			// Load project context files (AGENTS.md, CLAUDE.md, .tinycode.md)
			if ctx := loadProjectContext(); ctx != "" {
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
			if cfg.ShowThinking != nil {
				ag.ShowThinking = *cfg.ShowThinking
			}
			if cfg.Verbose != nil {
				ag.Verbose = *cfg.Verbose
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
			if cfg.Test != nil {
				tests.Config = verify.Config{
					Command:        cfg.Test.Command,
					TimeoutMS:      cfg.Test.TimeoutMS,
					MaxOutputBytes: cfg.Test.MaxOutputBytes,
				}
				ag.TestAfterWrite = cfg.Test.AutoAfterWrite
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

			// Task tool — delegates to sub-agents (explore, general)
			bgTaskMgr := tool.NewBackgroundTaskManager()
			allToolList := ag.Tools // snapshot of tools registered so far
			taskTool := tool.TaskTool(&tool.TaskToolDeps{
				// A sub-agent resolves its own route (or the active provider when
				// it has none) at the moment it starts, rather than inheriting a
				// provider captured here at startup (roadmap A5).
				ResolveProvider: provReg.Resolve,
				AllTools:        allToolList,
				BgTaskMgr:       bgTaskMgr,
				Worktrees:       cfg.Parallel != nil && cfg.Parallel.Worktrees,
				// Sub-agents enforce the same limits against their own spend.
				BudgetTokensPerRun:     ag.BudgetTokensPerRun,
				BudgetTokensPerSession: ag.BudgetTokensPerSession,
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
			goals.DefaultRounds = cfg.GoalSettings().MaxRounds

			// Sandbox
			ag.AddTool(tool.SandboxAllowTool())
			// Wire LLM summarizer for web_extract (content >5000 chars). It
			// resolves the active route per call: a provider switch made after
			// startup must reach it (roadmap A5).
			tool.SetSummarizer(func(ctx context.Context, content string) (string, error) {
				provider, err := provReg.Resolve("")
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
			store := session.NewStore(cfg.SessionDir)

			if searchSessions != "" {
				infos := store.Search(searchSessions)
				if len(infos) == 0 {
					fmt.Println(i18n.T("No sessions matched."))
				} else {
					fmt.Printf(i18n.T("Found %d session(s) matching %q:\n"), len(infos), searchSessions)
					for _, info := range infos {
						when := info.UpdatedAt.Format("2006-01-02 15:04")
						title := info.Title
						if title == "" {
							title = i18n.T("(no title)")
						}
						fmt.Printf(i18n.T("  %-35s %s (%d msgs, %s)\n"), info.ID, title, info.MessageCount, when)
					}
				}
				return nil
			}

			if deleteSession != "" {
				if err := store.Delete(deleteSession); err != nil {
					return fmt.Errorf("delete session: %w", err)
				}
				fmt.Printf(i18n.T("Deleted session: %s\n"), deleteSession)
				return nil
			}

			if forkTarget != "" {
				branch, err := forkSessionFromCLI(store, forkTarget, forkLabel)
				if err != nil {
					return err
				}
				fmt.Println(i18n.T("Created branch: %s (forked at message %d from %s)", branch.ID, branch.ForkAt, branch.ParentSessionID))
				return nil
			}
			if forkLabel != "" {
				return fmt.Errorf("--label is only meaningful with --fork")
			}
			if comparePair != "" {
				out, err := compareSessionsFromCLI(store, comparePair)
				if err != nil {
					return err
				}
				fmt.Println(out)
				return nil
			}

			if renameSession != "" {
				oldID, newID, err := parseTwoIDs("--rename-session", renameSession)
				if err != nil {
					return err
				}
				_, relinked, err := store.Rename(oldID, newID)
				if err != nil {
					return err
				}
				fmt.Println(i18n.T("Renamed session %s to %s; %d branches re-linked.", oldID, newID, relinked))
				return nil
			}
			if reparent != "" {
				childID, target, err := parseTwoIDs("--reparent", reparent)
				if err != nil {
					return err
				}
				parentID, at, err := parseForkTarget(target)
				if err != nil {
					return err
				}
				recorded, err := store.SetParent(childID, parentID, at)
				if err != nil {
					return err
				}
				fmt.Println(i18n.T("Re-parented %s under %s (forked at message %d).", childID, parentID, recorded))
				return nil
			}

			if listTrajectories {
				return printTrajectories(&cfg, 20)
			}
			if showTrajectory != "" {
				return printTrajectory(&cfg, showTrajectory)
			}

			if exportSession != "" {
				sess, err := store.Load(exportSession)
				if err != nil {
					return fmt.Errorf("load session: %w", err)
				}
				md := sess.ExportMarkdown()
				outPath := exportSession + ".md"
				// An exported transcript contains the whole conversation.
				if err := os.WriteFile(outPath, []byte(md), 0600); err != nil {
					return fmt.Errorf("write export: %w", err)
				}
				fmt.Printf(i18n.T("Exported session to: %s\n"), outPath)
				return nil
			}

			if undoLast {
				// The undo is agnostic about sessions: a process started just to
				// undo has no conversation, and the newest call that has not been
				// undone is the one the user means (issue #234).
				call, ok, err := tool.LastCall("")
				if err != nil {
					return fmt.Errorf("undo: %w", err)
				}
				if !ok {
					fmt.Println(i18n.T("Nothing to undo: no tool call in this project has a recorded pre-image."))
					return nil
				}
				restored, err := tool.RestoreCall(cmd.Context(), call)
				for _, path := range restored {
					fmt.Printf(i18n.T("Restored: %s\n"), path)
				}
				if err != nil {
					return fmt.Errorf("undo: %w", err)
				}
				return nil
			}

			if listSessions {
				printSessionTree(store)
				return nil
			}

			// Persistent path grants: the answers that outlived their session.
			// They are listed here because "Always allow" is otherwise invisible
			// until someone reads the config file by hand — and a permission
			// that cannot be audited is one that gets left on.
			if listGrants {
				grants, err := layers.User.AllowedPathGrants()
				if err != nil {
					return err
				}
				path, pathErr := config.UserConfigPath()
				if pathErr != nil {
					path = i18n.T("(config path unavailable)")
				}
				if len(grants) == 0 {
					fmt.Printf(i18n.T("No persistent path grants in %s\n"), path)
					return nil
				}
				fmt.Printf(i18n.T("Persistent path grants in %s:\n"), path)
				for _, g := range grants {
					switch {
					case g.Legacy:
						fmt.Printf(i18n.T("  %-50s recorded before grants carried context\n"), g.Path)
					default:
						project := g.Project
						if project == "" {
							project = i18n.T("(unknown project)")
						}
						fmt.Printf(i18n.T("  %-50s granted %s from %s\n"), g.Path, g.Granted.Local().Format("2006-01-02 15:04"), project)
					}
				}
				fmt.Println(i18n.T("Revoke one with --revoke-grant <path>"))
				return nil
			}
			if revokeGrant != "" {
				removed, err := config.RevokeAllowedPathGrant(revokeGrant)
				if err != nil {
					return err
				}
				if removed {
					fmt.Printf(i18n.T("Revoked the persistent grant for %s\n"), revokeGrant)
				} else {
					fmt.Printf(i18n.T("No persistent grant for %s\n"), revokeGrant)
				}
				return nil
			}

			// The informational commands above returned already. Everything
			// below belongs to a real run: connecting MCP servers, wiring the
			// sandbox, and creating the session file that a run appends to.
			//
			// Connect MCP servers and register their tools
			var mcpCount int
			var mcpToolList []agent.Tool
			if len(cfg.MCPServers) > 0 {
				fmt.Print(i18n.T("  Connecting to MCP servers... "))
				mcpToolList, _ = tool.ConnectMCPServers(context.Background(), cfg.MCPServers)
				for _, mt := range mcpToolList {
					ag.AddTool(mt)
				}
				mcpCount = len(mcpToolList)
				if mcpCount > 0 {
					fmt.Printf(i18n.T("%d tools from %d server(s)\n"), mcpCount, len(cfg.MCPServers))
					tlog.Info("main", "mcp tools registered", "count", mcpCount)
				} else {
					fmt.Println(i18n.T("no tools found"))
				}
			}
			// Reap every MCP child (stdio) on the way out. Safe when none was
			// started, and idempotent.
			defer tool.CloseMCPServers()
			// The boundary root and the paths allowed beyond it were installed
			// from the user's own configuration at startup (installSandboxBoundary,
			// issue #162); nothing project-local can move them here.
			// …and the grants "Always allow" records in their own form. Nothing
			// read that form back before issue #155: the dialog appended a record
			// and the next start ignored it, so a permanent answer lasted exactly
			// as long as the process that made it.
			if err := loadPersistentGrants(layers.User); err != nil {
				tlog.Warn("sandbox", "grants_unreadable", "err", err)
			}
			applySandboxCapabilityPolicy(&cfg, layers.User)

			// The session is created last: an informational command must never
			// create or flush a session file.
			sess := store.Create("default")
			sess.Containment = tool.ContainmentInfo().String()
			ag.SessionStore = sess
			defer sess.Flush()

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			prompt := ""
			if len(args) > 0 {
				prompt = args[0]
			}

			// A one-shot run has no dialog, so the sandbox must refuse a denied
			// path instead of blocking forever on a permission request.
			tool.SetInteractive(prompt == "")

			if prompt != "" {
				// One-shot mode. Pictures named on the command line belong to the
				// prompt, so they are loaded before the run and carried by its
				// user message; a bad one fails the command rather than being
				// dropped silently.
				images, err := loadImages(imagePaths)
				if err != nil {
					return err
				}
				fmt.Printf(i18n.T("🤖 TinyCode (model: %s)\n"), provReg.CurrentName())
				result, err := ag.RunWithImages(ctx, prompt, images)
				// A one-shot run ends its session here: there is no TUI exit path
				// to report it, and a hook that exports the transcript should not
				// depend on which mode the user chose (roadmap C4).
				if ag.Hooks != nil {
					if fired := ag.Hooks.FireSessionEnd(""); fired.Err != nil {
						tlog.Warn("config", "session_end hook failed", "error", fired.Err)
					}
				}
				if err != nil {
					return fmt.Errorf("agent error: %w", err)
				}
				if !ag.ContentStreamed {
					fmt.Println(result)
				}
				return nil
			}

			// Interactive TUI mode. The goal tool exists only here: a goal is
			// session state, and a one-shot run has no session to keep it in.
			gt := tool.Goal(goals)
			ag.AddTool(agent.Tool{
				Name: gt.Name, Description: gt.Description,
				Parameters: gt.Parameters, Execute: gt.Execute,
			})

			model := tui.NewTUI(ag, &cfg, reg, provReg, todoStore, goals, resume)
			p := tea.NewProgram(model, tea.WithMouseAllMotion())
			if _, err := p.Run(); err != nil {
				return err
			}

			fmt.Println(i18n.T("\nBye!"))
			return nil
		},
	}

	rootCmd.Flags().StringVar(&apiKey, "api-key", "", "API key")
	rootCmd.Flags().StringVar(&baseURL, "base-url", "", "API base URL")
	rootCmd.Flags().StringVar(&model, "model", "", "Model name")
	rootCmd.Flags().StringVar(&sessionDir, "session-dir", "", "Session directory")
	rootCmd.Flags().StringVar(&logLevel, "log-level", "", "Log level")
	rootCmd.Flags().StringVar(&resume, "resume", "", "Resume a saved session by ID (e.g. TUI-20260607-235959)")
	rootCmd.Flags().BoolVar(&listSessions, "list-sessions", false, "List saved sessions")
	rootCmd.Flags().StringVar(&deleteSession, "delete-session", "", "Delete a saved session by ID")
	rootCmd.Flags().StringVar(&exportSession, "export-session", "", "Export a session as Markdown")
	rootCmd.Flags().BoolVar(&listTrajectories, "trajectories", false, "List the newest run trajectories")
	rootCmd.Flags().StringVar(&showTrajectory, "trajectory", "", "Print one run trajectory as JSONL")
	rootCmd.Flags().StringVar(&searchSessions, "search-sessions", "", "Search session content")
	rootCmd.Flags().StringVar(&forkTarget, "fork", "", `Branch a session and exit: "<id>" or "<id>@<n>" (n keeps the first n messages)`)
	rootCmd.Flags().StringVar(&forkLabel, "label", "", "Label for --fork's branch (default: <id>-branch-<n>)")
	rootCmd.Flags().StringVar(&comparePair, "compare", "", `Compare two sessions and exit: "<a> <b>"`)
	rootCmd.Flags().StringVar(&renameSession, "rename-session", "", `Rename a session and exit: "<id> <new-id>" (branches that named it are re-linked)`)
	rootCmd.Flags().StringVar(&reparent, "reparent", "", `Re-parent a session and exit: "<id> <parent>[@<n>]"`)
	rootCmd.Flags().BoolVar(&listGrants, "list-grants", false, "List persistent path grants and exit")
	rootCmd.Flags().StringVar(&revokeGrant, "revoke-grant", "", "Revoke a persistent path grant and exit")
	rootCmd.Flags().BoolVar(&undoLast, "undo", false, "Restore the files the last tool call wrote, and exit")
	rootCmd.Flags().StringVar(&lang, "lang", "", "Interface language: en or zh (default: from config, $TINYCODE_LANG or the locale)")
	rootCmd.Flags().StringArrayVar(&imagePaths, "image", nil, "Attach an image to the prompt (png, jpeg, gif or webp; repeatable)")

	return rootCmd
}

// installSandboxBoundary puts the boundary in place for this process: the root
// the fence is built around and the paths allowed beyond it, from the user's own
// configuration first and the working directory second.
//
// A project-local ./.tinycode/config.json contributes neither key. It arrives
// with the repository, so it is attacker-controlled: project_root "/" removes the
// boundary altogether, and an allowed_paths entry hands the agent a path nobody
// allowed (issue #162). What such a file asked for is logged and dropped rather
// than ignored in silence, because a person who wrote that key deserves to know
// it did not take effect.
//
// Both layers come from the one read the startup path made, so a malformed file
// is reported once (issue #231) and the boundary is built from the same bytes
// the merged configuration was.
func installSandboxBoundary(layers config.Layers) {
	boundary := layers.User.SandboxBoundary()
	if project := layers.Project.SandboxBoundary(); project.ProjectRoot != "" || len(project.AllowedPaths) > 0 {
		tlog.Warn("sandbox", "project_local_boundary_keys_ignored",
			"project_root", project.ProjectRoot,
			"allowed_paths", len(project.AllowedPaths),
			"reason", "only the user's own config may widen the sandbox")
	}

	if boundary.ProjectRoot != "" {
		tool.DefaultSandbox.ProjectRoot = boundary.ProjectRoot
	}
	// Pattern D: auto-allow the working directory. The parent directory is
	// deliberately NOT auto-allowed: it can be $HOME or "/", which would make
	// project-root containment meaningless.
	if cwd, err := os.Getwd(); err == nil {
		if tool.DefaultSandbox.ProjectRoot == "" {
			tool.DefaultSandbox.ProjectRoot = cwd
		}
		tool.DefaultSandbox.AutoAllowPaths = []string{cwd}
	}
	// Persistent allowed paths, from the user's own file for the same reason.
	for _, p := range boundary.AllowedPaths {
		tool.DefaultSandbox.AllowAlways(p)
	}

	// Where the pre-images of tool writes are kept. It is wired here, beside the
	// boundary, because the two answer one question between them: what a tool may
	// write, and where the bytes it replaced are kept so that write can be undone
	// (issue #234). The store is outside the project root on purpose — the fence
	// above then confines it as well.
	if dir := layers.Config().CheckpointDir; dir != "" {
		tool.SetCheckpointRoot(expandPath(dir))
	}

	// How strictly a full-file write must be justified by what this session has
	// read, beside the store that makes a write recoverable. The two answer one
	// question between them: whether the write should happen at all, and whether
	// it can be taken back (issue #387).
	tool.SetWriteGuard(layers.Config().WriteGuard)
}

// applySandboxCapabilityPolicy turns the configured hard-boundary requirement
// into the tool package's policy, and records once what this host can enforce.
//
// The verdict is logged rather than assumed: a deployment that relies on the
// kernel boundary should see, in the run's own log, whether it got one. When
// the requirement is on and no kernel mechanism exists, the warning says what
// will happen next — every fenced operation refuses — so a refusal later in the
// run is not a surprise.
func applySandboxCapabilityPolicy(cfg *config.Config, user config.UserLayer) {
	// The isolation tier (roadmap C6): the tier name and the container section are
	// copied here, once, so the run's policy can be built without the tool package
	// reading the configuration. "auto" stays as written: it is resolved per host
	// by ResolveTier, which probes.
	if cfg.Sandbox != nil {
		tool.DefaultSandbox.Tier = cfg.Sandbox.Tier
		if c := cfg.Sandbox.Container; c != nil {
			tool.DefaultSandbox.Container = &tool.ContainerConfig{
				Runtime: c.Runtime, Image: c.Image, Network: c.Network,
				Memory: c.Memory, CPUs: c.CPUs, PIDs: c.PIDs,
			}
		}
	}
	if cfg.Sandbox != nil && cfg.Sandbox.RequireHardBoundary {
		tool.SetRequireHardBoundary(true)
	}
	// The default is per platform and the user's own config may set it either
	// way; the decision (and the reason it is off on a host with no mechanism)
	// belongs to config.ResolveConfineCommands. When confinement is on, grant
	// the platform user cache root so a confined toolchain can write GOCACHE
	// and friends — the fence consumes the same list, which is the shared-root
	// rule — and the command's TMPDIR is pointed inside it (tool.confinedEnv).
	confined := user.ResolveConfineCommands(cfg, tool.CommandConfinementAvailable())
	tool.SetConfineCommands(confined)
	if confined {
		// Create the installed toolchains' caches before reading the roots: a
		// *cold* module cache is a directory the confined command cannot create
		// for itself, and the Linux applier refuses a root it cannot open, so
		// granting a path that does not exist would break every command rather
		// than widen the boundary (issue #166).
		tool.EnsurePlatformCacheRoots()
		tool.DefaultSandbox.CacheRoots = tool.PlatformCacheRoots()
	}
	// Let a run freeze its policy from this configuration. Installed here and
	// not in an init so the wiring stays visible: the agent package cannot
	// import this one, and without the hook a run gets a policy with no roots.
	tool.InstallSandboxPolicyResolver()
	info := tool.ContainmentInfo()
	tlog.Info("sandbox", "containment", info.String())
	if tool.HardBoundaryRequired() && info.Level != tool.ContainmentKernel {
		tlog.Warn("sandbox", "hard_boundary_unavailable",
			"containment", info.String(),
			"effect", "fenced file operations will be refused")
	}
	if tool.ConfineCommands() {
		// Confining a subprocess is a different capability from confining our
		// own opens, so it gets its own verdict: a host can enforce one and not
		// the other, and the caller needs to know which one it configured.
		available := tool.CommandConfinementAvailable()
		tlog.Info("sandbox", "command_confinement", "requested", true, "available", available)
		if !available {
			tlog.Warn("sandbox", "command_confinement_unavailable",
				"effect", "every shell command will be refused rather than run unconfined")
		}
		// A confined command may write only under the writable roots, so with
		// none configured the boundary allows nothing and every command fails.
		// That is the configuration being incomplete rather than the boundary
		// misbehaving, and it is worth saying before the first command does.
		if roots := tool.PolicyFor(types.SandboxWorkspaceWrite).Roots; len(roots) == 0 {
			tlog.Warn("sandbox", "command_confinement_without_roots",
				"effect", "no writable root is configured, so confined commands cannot write anywhere; set sandbox.project_root")
		}
	} else if !tool.CommandConfinementAvailable() {
		// State it rather than leave commands silently unconfined: the
		// per-platform default is off here because the launcher would fail
		// closed, and /sandbox draws the same fact.
		tlog.Info("sandbox", "command_confinement_off",
			"reason", "this host has no subprocess mechanism; the platform default is off and commands run under the string checks only")
	}
}

// loadPersistentGrants puts the paths a person allowed with "Always allow" on
// the sandbox's allow-list, so the answer outlives the run that gave it.
//
// Only the user's own config file is read. The project-local
// ./.tinycode/config.json is attacker-controlled — a checked-out repository must
// not be able to grant itself a path outside its own root — so grants are read
// through the user-config helper rather than through the merged configuration.
// A missing file is not an error: the first run has nothing granted.
//
// The project recorded with a grant stays audit context (--list-grants shows
// it); the grant applies wherever the path is requested, which is what "always
// allow this path" says and what the older sandbox.allowed_paths list did.
func loadPersistentGrants(user config.UserLayer) error {
	grants, err := user.AllowedPathGrants()
	if err != nil {
		return err
	}
	for _, grant := range grants {
		if grant.Path != "" {
			tool.DefaultSandbox.AllowAlways(grant.Path)
		}
	}
	return nil
}

// expandPath expands $VARS and a leading "~" in a configured path, so values
// like "~/.tinycode/sessions" behave the way users expect.
//
// HOME wins over the platform's own answer when it is set: a test, a container, a
// service and Git Bash on Windows all say where home is that way, and Windows is
// the case where os.UserHomeDir ignores HOME and answers with USERPROFILE — a
// different directory than the one the person's shell and their `~` mean.
func expandPath(p string) string {
	p = os.ExpandEnv(p)
	if p == "~" {
		if dir, err := home.Dir(); err == nil {
			return dir
		}
		return p
	}
	if strings.HasPrefix(p, "~/") {
		if dir, err := home.Dir(); err == nil {
			return filepath.Join(dir, p[2:])
		}
	}
	return p
}

// loadProjectContext reads project-level context files (AGENTS.md, CLAUDE.md, .tinycode.md)
// from the current working directory. Returns the concatenated content.
func loadProjectContext() string {
	// Search order: first match wins
	names := []string{"AGENTS.md", "CLAUDE.md", ".tinycode.md"}
	for _, name := range names {
		path := filepath.Join(".", name)
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			return string(data)
		}
	}
	return ""
}

// resolveProviderKey returns the API key for one configured provider. An
// explicit api_key_env wins; otherwise UPPER(name)_API_KEY is used, then the
// type's own conventional variable. The type matters: an Anthropic route named
// "claude" must not quietly hand OPENAI_API_KEY to api.anthropic.com. The
// --api-key flag overrides the primary provider only, which preserves the
// single-provider behaviour without affecting the others.
func resolveProviderKey(pc config.ProviderRecordConfig, primary bool, apiKeyFlag string, getenv func(string) string) string {
	key := getenv(pc.APIKey())
	if key == "" && pc.APIKeyEnv == "" {
		for _, name := range providerKeyFallbacks(pc.Type) {
			if key = getenv(name); key != "" {
				break
			}
		}
	}
	if primary && apiKeyFlag != "" {
		key = apiKeyFlag
	}
	return key
}

// providerKeyFallbacks names the variables a backend's own documentation uses,
// tried in order after the route-derived one is empty.
func providerKeyFallbacks(typ string) []string {
	switch strings.ToLower(strings.TrimSpace(typ)) {
	case "anthropic":
		return []string{"ANTHROPIC_API_KEY"}
	case "gemini":
		return []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"}
	case "azure":
		return []string{"AZURE_OPENAI_API_KEY"}
	case "bedrock":
		return nil
	default:
		return []string{"OPENAI_API_KEY"}
	}
}

// providerRuntime resolves a provider's model and base URL. Only the primary
// provider accepts the --model/--base-url overrides. An empty base URL takes the
// backend's documented endpoint: DeepSeek is the historical default for an
// OpenAI-compatible route, while each native backend knows its own host. Bedrock
// and Azure are deliberately left empty when unconfigured — the first derives the
// host from its region, and the second cannot guess a resource name, so the
// builder refuses it.
func providerRuntime(pc config.ProviderRecordConfig, primary bool, model, baseURL string) (string, string) {
	modelName := pc.Model
	if primary && model != "" {
		modelName = model
	}
	base := pc.BaseURL
	if primary && baseURL != "" {
		base = baseURL
	}
	if base == "" {
		switch strings.ToLower(strings.TrimSpace(pc.Type)) {
		case "anthropic":
			base = "https://api.anthropic.com"
		case "gemini":
			base = "https://generativelanguage.googleapis.com/v1beta"
		case "azure", "bedrock":
			// Resolved by the builder: Azure needs a resource endpoint, Bedrock
			// derives one from its region.
		default:
			base = "https://api.deepseek.com"
		}
	}
	return modelName, base
}

// validateBackendOptions refuses a per-route option the chosen wire protocol
// cannot honour.
//
// A silently dropped option is worse than a refused one: a cache mode read as
// "off" leaves the user believing tokens are cached, and a thinking budget read
// as zero leaves them believing the model reasoned. The message names the route,
// the backend and the accepted values (roadmap A6).
func validateBackendOptions(typ, label string, policy agent.PromptCachePolicy, pc config.ProviderRecordConfig) error {
	if pc.ThinkingBudgetTokens < 0 {
		return fmt.Errorf("provider %q: thinking_budget_tokens must not be negative", label)
	}
	if pc.ThinkingBudgetTokens > 0 {
		switch typ {
		case "anthropic", "gemini", "bedrock":
		default:
			return fmt.Errorf("provider %q: thinking_budget_tokens is not supported by the %s backend (want 0 there)",
				label, typ)
		}
	}

	switch typ {
	case "ollama":
		if policy.Mode != agent.PromptCacheOff {
			return fmt.Errorf("provider %q: prompt_cache mode %q is not supported by the native ollama backend (want \"off\"; its endpoint accepts no cache hint)",
				label, policy.Mode)
		}
	case "azure":
		if policy.Mode != agent.PromptCacheOff {
			return fmt.Errorf("provider %q: prompt_cache mode %q is not supported by the azure backend (want \"off\"; it caches automatically)",
				label, policy.Mode)
		}
	case "anthropic":
		if policy.Mode == agent.PromptCacheAuto {
			return fmt.Errorf(`provider %q: prompt_cache "auto" is not supported by the anthropic backend (want "off" or "explicit")`, label)
		}
	case "gemini":
		if policy.Mode == agent.PromptCacheExplicit {
			return fmt.Errorf(`provider %q: prompt_cache "explicit" is not supported by the gemini backend (want "off" or "auto"; it caches automatically)`, label)
		}
	case "bedrock":
		if policy.Mode == agent.PromptCacheAuto {
			return fmt.Errorf(`provider %q: prompt_cache "auto" is not supported by the bedrock backend (want "off" or "explicit")`, label)
		}
		if policy.Mode == agent.PromptCacheExplicit && policy.TTL == "1h" {
			return fmt.Errorf(`provider %q: prompt_cache ttl "1h" is not supported by the bedrock backend (its cachePoint has no ttl)`, label)
		}
	}
	return nil
}

// buildProviderRegistry turns the configured providers into a runtime registry.
// An empty configuration yields a single default OpenAI-compatible provider so
// the agent still starts.
//
// A prompt-cache policy that cannot be honoured stops startup instead of being
// dropped: a mode silently read as "off" would leave the user believing the
// prefix is cached. The error names the route and, through ResolvePromptCache,
// the accepted values (roadmap A4).
func buildProviderRegistry(cfg *config.Config, apiKey, model, baseURL string) (*agent.ProviderRegistry, error) {
	// A route is referenced by name (an agent pin, a failover entry, a restored
	// session), so two entries sharing one name would make every such reference
	// ambiguous. Unnamed entries stay legal: they simply cannot be referenced.
	named := make(map[string]int, len(cfg.Providers))
	for i, pc := range cfg.Providers {
		if pc.Name == "" {
			continue
		}
		if first, ok := named[pc.Name]; ok {
			return nil, fmt.Errorf("providers: %q is declared twice (entries #%d and #%d)",
				pc.Name, first+1, i+1)
		}
		named[pc.Name] = i
	}

	var records []agent.ProviderRecord
	for i, pc := range cfg.Providers {
		primary := i == 0
		key := resolveProviderKey(pc, primary, apiKey, os.Getenv)
		modelName, base := providerRuntime(pc, primary, model, baseURL)

		policy := agent.PromptCachePolicy{Mode: agent.PromptCacheOff}
		if pc.PromptCache != nil {
			var err error
			policy, err = agent.ResolvePromptCache(pc.PromptCache.Mode, pc.PromptCache.TTL)
			if err != nil {
				return nil, fmt.Errorf("provider %q: %w", providerLabel(pc, i), err)
			}
		}

		typ := strings.ToLower(strings.TrimSpace(pc.Type))
		if typ == "" {
			typ = "openai"
		}
		if err := validateBackendOptions(typ, providerLabel(pc, i), policy, pc); err != nil {
			return nil, err
		}

		var prov agent.LLMProvider
		switch typ {
		case "ollama":
			// The native endpoint accepts neither a routing key nor a
			// cache_control block, so an enabled policy there is a configuration
			// error, not something to ignore. validateBackendOptions has already
			// refused it; the branch stays explicit for a reader.
			prov = agent.NewOllamaProvider(base, modelName)

		case "anthropic":
			if modelName == "" {
				return nil, fmt.Errorf("provider %q: the anthropic backend needs a model", providerLabel(pc, i))
			}
			p := agent.NewAnthropicProvider(key, base, modelName)
			p.SetPromptCache(policy)
			prov = p

		case "gemini":
			if modelName == "" {
				return nil, fmt.Errorf("provider %q: the gemini backend needs a model", providerLabel(pc, i))
			}
			p := agent.NewGeminiProvider(key, base, modelName)
			p.SetPromptCache(policy)
			prov = p

		case "bedrock":
			if modelName == "" {
				return nil, fmt.Errorf("provider %q: the bedrock backend needs a model", providerLabel(pc, i))
			}
			region := strings.TrimSpace(pc.Region)
			if region == "" {
				region = os.Getenv("AWS_REGION")
			}
			if region == "" {
				region = os.Getenv("AWS_DEFAULT_REGION")
			}
			p := agent.NewBedrockProvider(
				os.Getenv("AWS_ACCESS_KEY_ID"),
				os.Getenv("AWS_SECRET_ACCESS_KEY"),
				os.Getenv("AWS_SESSION_TOKEN"),
				region, base, modelName)
			p.SetPromptCache(policy)
			prov = p

		case "azure":
			if base == "" {
				return nil, fmt.Errorf("provider %q: the azure backend needs base_url (the resource endpoint)", providerLabel(pc, i))
			}
			if modelName == "" {
				return nil, fmt.Errorf("provider %q: the azure backend needs model (the deployment name)", providerLabel(pc, i))
			}
			prov = agent.NewAzureOpenAIProvider(key, base, modelName, pc.APIVersion)

		case "openai":
			p := agent.NewOpenAIProvider(key, base, modelName)
			p.SetPromptCache(policy)
			prov = p

		default:
			return nil, fmt.Errorf("provider %q: unknown type %q (want \"openai\", \"ollama\", \"anthropic\", \"gemini\", \"bedrock\" or \"azure\")",
				providerLabel(pc, i), pc.Type)
		}

		// A thinking budget is a request field only the native reasoning backends
		// have; validateBackendOptions refused it on the others.
		if tb, ok := prov.(interface{ SetThinkingBudget(int) }); ok {
			tb.SetThinkingBudget(pc.ThinkingBudgetTokens)
		}

		// A route is what a price is keyed on: the same model costs differently
		// through different routes, so the provider has to carry the name the
		// user gave it rather than only its type and model.
		if ri, ok := prov.(interface{ SetRouteInfo(string, string, string) }); ok {
			ri.SetRouteInfo(pc.Name, modelName, pc.CostCurrency)
		}
		records = append(records, agent.ProviderRecord{
			Name:     pc.Name,
			Provider: prov,
		})
	}

	wired, err := wireFailover(cfg.Providers, records)
	if err != nil {
		return nil, err
	}
	records = wired

	// Fallback: if no providers are configured, create a default one.
	if len(records) == 0 {
		prov := agent.NewOpenAIProvider(apiKey, baseURL, model)
		prov.SetRouteInfo("default", model, "")
		records = append(records, agent.ProviderRecord{
			Name:     "default",
			Provider: prov,
		})
	}
	return agent.NewProviderRegistry(records), nil
}

// wireFailover validates the declared failover chains and wraps every route that
// has one.
//
// A route's list is flattened: a listed route's own list follows it, so two
// entries can describe one chain without repeating it. The walk that does the
// flattening is also where a cycle would run forever, so it refuses one at
// startup, as it refuses an unknown name, a self-reference and a name listed
// twice in one list.
//
// Each route is wrapped around its *raw* provider, never around another route's
// wrapper: a call follows one chain once, and a route used directly still gets
// its own chain.
func wireFailover(configs []config.ProviderRecordConfig, records []agent.ProviderRecord) ([]agent.ProviderRecord, error) {
	index := make(map[string]int, len(configs))
	for i, pc := range configs {
		if pc.Name == "" {
			continue
		}
		index[pc.Name] = i
	}
	raw := make([]agent.LLMProvider, len(records))
	for i := range records {
		raw[i] = records[i].Provider
	}

	chains := make([][]int, len(configs))
	for i, pc := range configs {
		if len(pc.Failover) == 0 {
			continue
		}
		label := providerLabel(pc, i)
		visiting := map[string]bool{}
		if pc.Name != "" {
			visiting[pc.Name] = true
		}
		seen := map[int]bool{}
		var chain []int
		var walk func(names []string, depth int) error
		walk = func(names []string, depth int) error {
			local := map[string]bool{}
			for _, name := range names {
				if name == "" {
					return fmt.Errorf("provider %q: failover names an empty route", label)
				}
				if local[name] {
					return fmt.Errorf("provider %q: failover lists %q twice", label, name)
				}
				local[name] = true
				j, ok := index[name]
				if !ok {
					return fmt.Errorf("provider %q: failover names unknown provider %q", label, name)
				}
				if depth == 0 && name == pc.Name {
					return fmt.Errorf("provider %q: failover names itself", label)
				}
				if visiting[name] {
					return fmt.Errorf("provider %q: failover cycle through %q", label, name)
				}
				visiting[name] = true
				if !seen[j] {
					seen[j] = true
					chain = append(chain, j)
				}
				if err := walk(configs[j].Failover, depth+1); err != nil {
					return err
				}
				// The name is off the current path, but it stays in the chain:
				// the same route reached from a second branch is a diamond to
				// flatten, not a cycle to refuse.
				delete(visiting, name)
			}
			return nil
		}
		if err := walk(pc.Failover, 0); err != nil {
			return nil, err
		}
		chains[i] = chain
	}

	for i, chain := range chains {
		if len(chain) == 0 {
			continue
		}
		fallbacks := make([]agent.LLMProvider, len(chain))
		for k, j := range chain {
			fallbacks[k] = raw[j]
		}
		records[i].Provider = agent.NewFailoverProvider(raw[i], fallbacks)
	}
	return records, nil
}

// providerLabel names a configuration entry in an error, falling back to its
// position when the user did not give it a name.
func providerLabel(pc config.ProviderRecordConfig, index int) string {
	if pc.Name != "" {
		return pc.Name
	}
	return fmt.Sprintf("#%d", index+1)
}

// memoryStore builds the store the resolved configuration names.
//
// The local backend is one file per project, under the directory the config
// chose; the shard is the project root's digest, so two repositories never read
// each other's facts. The remote backend is the Hindsight adapter pointed at the
// endpoint the user wrote — there is deliberately no default endpoint, because a
// default would be a decision to send someone's prompts to a service they never
// configured.
//
// A local store with an embedding section is wrapped in vector recall (roadmap
// B3). A wrapper that cannot open its vector file is logged and dropped rather
// than returned as an error: the facts are still there and lexical recall still
// reads them, which is the same rule the rest of memory follows.
func memoryStore(spec config.MemorySpec, projectRoot string) (types.MemoryStore, error) {
	if spec.Backend == config.MemoryBackendHindsight {
		// No default endpoint: a network backend that was not told where to send
		// the prompt is not built at all (the caller logs the error and runs
		// without memory).
		return agent.NewHTTPMemoryClient(spec.BaseURL, spec.Bank)
	}
	local, err := agent.NewLocalMemory(spec.Dir, agent.MemoryScopeFor(projectRoot), spec.MaxEntries, spec.MaxBytes)
	if err != nil {
		return nil, err
	}
	if !spec.Embedding.Enabled {
		return local, nil
	}
	embedder, err := memoryEmbedder(spec.Embedding)
	if err != nil {
		tlog.Warn("config", "embedding unavailable, recall stays lexical", "error", err)
		return local, nil
	}
	semantic, err := agent.NewSemanticMemory(local, embedder, agent.SemanticOptions{
		MinScore:       spec.Embedding.MinScore,
		SemanticWeight: spec.Embedding.SemanticWeight,
		LexicalWeight:  spec.Embedding.LexicalWeight,
		Backfill:       spec.Embedding.Backfill,
	})
	if err != nil {
		tlog.Warn("config", "vector recall unavailable, recall stays lexical", "error", err)
		return local, nil
	}
	return semantic, nil
}

// memoryEmbedder builds the client for the configured embedding endpoint. The
// key is read from the variable the section names, or from the provider's
// conventional one; Ollama needs none.
func memoryEmbedder(spec config.EmbeddingSpec) (agent.Embedder, error) {
	switch spec.Provider {
	case config.EmbeddingProviderOllama:
		return agent.NewOllamaEmbedder(spec.BaseURL, spec.Model), nil
	case config.EmbeddingProviderOpenAI:
		env := spec.APIKeyEnv
		if env == "" {
			env = "OPENAI_API_KEY"
		}
		return agent.NewOpenAIEmbedder(spec.BaseURL, spec.Model, os.Getenv(env)), nil
	default:
		return nil, fmt.Errorf("embedding: unknown provider %q", spec.Provider)
	}
}

// priceTable turns the declared rates in the configuration into the table the
// agent prices a call against. It returns nil when nothing is declared, which
// the agent reports as an unknown cost rather than as zero.
//
// A malformed window is an error rather than a warning. The rates decide what the
// user is told they spent, and a schedule that overlaps, covers the whole week or
// leaves a lane unpriced has no single right answer — so startup names the entry
// and the window and stops, the way an invalid permission effect does. A refused
// entry is stored as nothing at all, which is why the call it would have priced is
// reported unknown instead of being priced by a guess (issue #225).
func priceTable(cfg *config.Config) (*agent.PriceTable, error) {
	if cfg == nil || cfg.Pricing == nil || len(cfg.Pricing.Prices) == 0 {
		return nil, nil
	}
	table := agent.NewPriceTable(cfg.Pricing.Currency)
	for key, entry := range cfg.Pricing.Prices {
		windows := make([]agent.PriceWindow, 0, len(entry.Windows))
		for _, declared := range entry.Windows {
			window, err := agent.NewWindow(declared.Weekdays, declared.From, declared.To, windowPrice(declared))
			if err != nil {
				return nil, fmt.Errorf("pricing %s: %w", key, err)
			}
			windows = append(windows, window)
		}
		if err := table.SetEntry(key, entryPrice(entry), windows); err != nil {
			return nil, err
		}
	}
	return table, nil
}

// entryPrice and windowPrice map the configuration's two lane spellings onto the
// agent's. They are written out field by field rather than through a shared helper
// so that a lane added to one spelling has to be added here, and the lane test in
// pricing_config_test.go holds each lane to its own rate.
func entryPrice(entry config.PriceEntry) agent.Price {
	return agent.Price{
		InputPerMillion:      entry.InputPerMillion,
		OutputPerMillion:     entry.OutputPerMillion,
		CacheReadPerMillion:  entry.CacheReadPerMillion,
		CacheWritePerMillion: entry.CacheWritePerMillion,
		ReasoningPerMillion:  entry.ReasoningPerMillion,
	}
}

func windowPrice(entry config.PriceWindowEntry) agent.Price {
	return agent.Price{
		InputPerMillion:      entry.InputPerMillion,
		OutputPerMillion:     entry.OutputPerMillion,
		CacheReadPerMillion:  entry.CacheReadPerMillion,
		CacheWritePerMillion: entry.CacheWritePerMillion,
		ReasoningPerMillion:  entry.ReasoningPerMillion,
	}
}

// applyAgentOverrides folds the config's per-agent overrides into the registry.
// Unknown agent names are ignored so a stale config entry cannot break startup,
// but an invalid permission effect is an error: silently dropping it would grant
// or deny the wrong tools.
//
// A model of the form "<route>/<model>" also selects the provider: the route half
// is resolved against the registry here so a typo is a startup error rather than a
// run that quietly uses another provider (roadmap A5).
func applyAgentOverrides(reg *agent.Registry, cfg *config.Config, routes agent.RouteResolver) error {
	for name, override := range cfg.Agents {
		aCfg, err := reg.Get(name)
		if err != nil {
			continue
		}
		if override.MaxSteps > 0 {
			aCfg.MaxSteps = override.MaxSteps
		}
		if override.SystemPrompt != "" {
			aCfg.SystemPrompt = override.SystemPrompt
		}
		// An explicit ruleset wins over the legacy tool lists.
		if len(override.Permissions) > 0 {
			rules := make(agent.Ruleset, 0, len(override.Permissions))
			for _, r := range override.Permissions {
				resource := r.Resource
				if resource == "" {
					resource = "*"
				}
				switch r.Effect {
				case "allow":
					rules = append(rules, agent.Rule{Action: r.Action, Resource: resource, Effect: agent.EffectAllow})
				case "deny":
					rules = append(rules, agent.Rule{Action: r.Action, Resource: resource, Effect: agent.EffectDeny})
				default:
					return fmt.Errorf("agents.%s.permissions: unknown effect %q (use \"allow\" or \"deny\")", name, r.Effect)
				}
			}
			aCfg.Permissions = rules
		} else if override.AllowedTools != nil || override.DeniedTools != nil {
			// Every built-in agent ships a Permissions ruleset, which takes
			// precedence over AllowedTools/DeniedTools. Translate the configured
			// lists into rules so they are not silently ignored (see
			// agent.TranslateToolLists).
			aCfg.Permissions = agent.TranslateToolLists(aCfg.Permissions, override.AllowedTools, override.DeniedTools)
		}
		if override.Model != "" {
			route, model, err := agent.ParseRoute(override.Model)
			if err != nil {
				return fmt.Errorf("agents.%s.model: %w", name, err)
			}
			if route != "" {
				if routes == nil {
					return fmt.Errorf("agents.%s.model: route %q cannot be resolved without a provider registry",
						name, route)
				}
				if _, err := routes.Resolve(route); err != nil {
					return fmt.Errorf("agents.%s.model: %w", name, err)
				}
			}
			aCfg.Route = route
			aCfg.Model = model
		}
	}
	return nil
}

// printTrajectories lists the newest runs, newest first.
//
// It reads the files rather than an index, so the list is the format's first
// consumer: a field the writer stopped carrying, or a shape a reader cannot
// parse, shows up here before it shows up in an analysis script somebody wrote.
func printTrajectories(cfg *config.Config, limit int) error {
	spec := cfg.TrajectorySpec()
	runs, err := agent.ListRuns(spec.Dir, limit)
	if err != nil {
		return fmt.Errorf("list trajectories: %w", err)
	}
	if len(runs) == 0 {
		fmt.Printf(i18n.T("No trajectories in %s.\n"), spec.Dir)
		return nil
	}
	fmt.Printf(i18n.T("Trajectories in %s (newest %d):\n"), spec.Dir, len(runs))
	for _, run := range runs {
		stop := run.Stop
		if !run.Complete {
			stop = i18n.T("incomplete")
		}
		cost := "-"
		if len(run.Cost) > 0 {
			cost = run.Cost.String()
		}
		if run.CostUnknown > 0 {
			cost = i18n.T("%s (+%d unpriced)", cost, run.CostUnknown)
		}
		fmt.Printf(i18n.T("  %-24s %-12s %2d steps %7.1fs %6d tok %s\n    %s\n"), run.Run, stop, run.Steps, run.Duration.Seconds(), run.TokensTotal(), cost, run.Path)
	}
	return nil
}

// printTrajectory writes one run's file to stdout unchanged.
//
// The id is checked against the store's own naming before it becomes a path: an
// id such as "../../etc/passwd" would otherwise read a file this store never
// wrote, and the whole point of the record is that it is the record.
func printTrajectory(cfg *config.Config, id string) error {
	if !agent.ValidRunID(id) {
		return fmt.Errorf("trajectory: %q is not a run id", id)
	}
	spec := cfg.TrajectorySpec()
	path := filepath.Join(spec.Dir, id+".jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read trajectory %s: %w", id, err)
	}
	_, err = os.Stdout.Write(data)
	return err
}

// printSessionTree renders --list-sessions as the branch forest: a session that
// forked from another is indented under it, so the relationship is read from
// the page instead of decoded from the id (roadmap H3).
func printSessionTree(store *session.Store) {
	roots := store.Tree()
	if len(roots) == 0 {
		fmt.Println(i18n.T("No saved sessions found."))
		return
	}
	fmt.Println(i18n.T("Available sessions:"))
	session.Walk(roots, func(n *session.Node) {
		fmt.Printf("  %s\n", sessionTreeLabel(n))
	})
}

// parseForkTarget splits --fork's argument. "<id>" forks at the newest message
// (-1), "<id>@<n>" keeps the first n. Session ids and labels cannot contain "@"
// (session.ValidateID), so the last "@" is always the separator.
func parseForkTarget(arg string) (id string, at int, err error) {
	id = arg
	at = -1
	if i := strings.LastIndex(arg, "@"); i >= 0 {
		id = arg[:i]
		n, convErr := strconv.Atoi(arg[i+1:])
		if convErr != nil || n < 1 {
			return "", 0, fmt.Errorf("invalid fork point %q: use a message number from 1", arg[i:])
		}
		at = n
	}
	if err := session.ValidateID(id); err != nil {
		return "", 0, fmt.Errorf("fork target %q: %w", arg, err)
	}
	return id, at, nil
}

// forkSessionFromCLI creates a branch the way /fork @n does, for a person who is
// not in the TUI. It reads the parent from disk — there is no live transcript on
// this path — so n counts the messages the last write saved. An unusable point
// is refused rather than clamped: Store.Fork's clamp is right for an in-memory
// count and wrong for a number a person typed.
func forkSessionFromCLI(store *session.Store, target, label string) (*session.Session, error) {
	id, at, err := parseForkTarget(target)
	if err != nil {
		return nil, err
	}
	parent, err := store.Load(id)
	if err != nil {
		return nil, fmt.Errorf("load session %q: %w", id, err)
	}
	if len(parent.Messages) == 0 {
		return nil, fmt.Errorf("session %q has no messages to fork", id)
	}
	if at < 0 {
		at = len(parent.Messages)
	}
	if at > len(parent.Messages) {
		return nil, fmt.Errorf("fork point %d is past the last message; session %q has %d messages", at, id, len(parent.Messages))
	}
	if label != "" {
		if err := session.ValidateID(label); err != nil {
			return nil, fmt.Errorf("invalid fork label: %w", err)
		}
	}
	return store.Fork(id, at, label)
}

// parseTwoIDs splits the two-id arguments of --rename-session and --reparent.
// Session ids cannot contain spaces, so splitting on whitespace is unambiguous.
func parseTwoIDs(flag, value string) (a, b string, err error) {
	fields := strings.Fields(value)
	if len(fields) != 2 {
		return "", "", fmt.Errorf("%s needs two ids: %s \"<a> <b>\"", flag, flag)
	}
	return fields[0], fields[1], nil
}

// compareSessionsFromCLI parses --compare's "<a> <b>" and renders the same block
// /compare prints, so the two surfaces cannot drift apart.
func compareSessionsFromCLI(store *session.Store, pair string) (string, error) {
	fields := strings.Fields(pair)
	if len(fields) != 2 {
		return "", fmt.Errorf("--compare needs two session ids: --compare \"<a> <b>\"")
	}
	cmp, err := store.Compare(fields[0], fields[1])
	if err != nil {
		return "", err
	}
	return tui.FormatComparison(cmp), nil
}

// sessionTreeLabel is one row of that forest: the columns the flat list had,
// plus the fork point — or the reason the recorded link could not be followed.
func sessionTreeLabel(n *session.Node) string {
	title := n.Title
	if title == "" {
		title = i18n.T("(no title)")
	}
	msgs := i18n.T("%d msgs", n.MessageCount)
	when := n.UpdatedAt.Format("2006-01-02 15:04")
	// The guides are part of the first column, so a branch's title, size and time
	// still line up with its parent's. Indenting the id instead would shift every
	// later column by the depth.
	line := fmt.Sprintf("%-35s %-50s %-12s %s", n.Indent+n.Connector+n.ID, title, msgs, when)
	switch {
	case n.ParentSessionID == "":
		return line
	case n.Orphan:
		return line + i18n.T("  [parent %s missing]", n.ParentSessionID)
	case n.Cycle:
		return line + i18n.T("  [parent %s: cycle broken here]", n.ParentSessionID)
	default:
		return line + i18n.T("  [forked at %d]", n.ForkAt)
	}
}

// loadImages reads the pictures named with --image. It fails on the first bad
// one on purpose: an attachment the model never sees is worse than a refusal
// that says which file and why.
func loadImages(paths []string) ([]types.Image, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	if len(paths) > types.MaxImagesPerMessage {
		return nil, fmt.Errorf("--image given %d times; at most %d images per message", len(paths), types.MaxImagesPerMessage)
	}
	images := make([]types.Image, 0, len(paths))
	for _, path := range paths {
		img, err := types.ReadImage(expandPath(path))
		if err != nil {
			return nil, err
		}
		images = append(images, img)
	}
	return images, nil
}
