package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/config"
	"github.com/yusiwen/tinycode/i18n"
	"github.com/yusiwen/tinycode/internal/compose"
	"github.com/yusiwen/tinycode/lsp"
	"github.com/yusiwen/tinycode/serve"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/tlog"
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/tui"
	"github.com/yusiwen/tinycode/types"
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
			logDir := filepath.Join(config.ExpandPath(cfg.SessionDir), "..", "log")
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
				cfg.SessionDir = config.ExpandPath(sessionDir)
			} else {
				cfg.SessionDir = config.ExpandPath(cfg.SessionDir)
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
			// A caller with no terminal cannot answer a permission dialog: a
			// refused path must be denied and reported, not queued forever
			// (docs/service-mode.md §3).
			tool.SetInteractive(false)

			// The language server workspace is the project, not the directory that
			// stores sessions — and it is the same root the fence was just built
			// around, so "inside the project" means one thing to both. Reading it
			// from the merged config is what let a repository point the language
			// server at / while the fence still called the repository the project.
			if cfg.LSP != nil && cfg.LSP.Enabled {
				lsp.Init(tool.DefaultSandbox.ProjectRoot)
			}

			// The agent and its tools are composed in one place, so a second front
			// end — the service's `serve` — builds the agent this CLI does instead of
			// a copy of this block (issue #412). What stays here is the caller's:
			// informational commands return above, MCP connects below (a listing must
			// not spawn servers), and the goal tool is the TUI's alone.
			built, err := compose.New(compose.Settings{
				Config:    &cfg,
				Layers:    layers,
				Providers: provReg,
			})
			if err != nil {
				return err
			}
			ag := built.Agent
			reg := built.Registry
			todoStore := built.Todos
			goals := built.Goals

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

	rootCmd.AddCommand(newServeCmd())
	// A subcommand must not turn every other first argument into an unknown
	// command: `tinycode "refactor the parser"` is still a one-shot prompt.
	rootCmd.Args = cobra.ArbitraryArgs

	return rootCmd
}

// newServeCmd is the loopback service: the same composition and run seam the TUI
// drives, with the HTTP surface of docs/service-mode.md §4 on top.
func newServeCmd() *cobra.Command {
	var listen string
	var port int
	var tokenFile, clientsFile, tlsCert, tlsKey, auditLog string
	var grantRoots []string
	var sessionDir, model, apiKey, baseURL, logLevel string

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run a loopback HTTP/SSE service over the run seam",
		RunE: func(cmd *cobra.Command, args []string) error {
			layers := config.LoadLayers()
			cfg := layers.Config()
			i18n.SetLanguage(i18n.Detect(cfg.Language, os.Getenv))

			logDir := filepath.Join(config.ExpandPath(cfg.SessionDir), "..", "log")
			lvl := tlog.ParseLevel(cfg.LogLevel)
			if logLevel != "" {
				lvl = tlog.ParseLevel(logLevel)
			}
			tlog.Init(logDir, lvl)
			defer tlog.Close()

			if sessionDir != "" {
				cfg.SessionDir = config.ExpandPath(sessionDir)
			} else {
				cfg.SessionDir = config.ExpandPath(cfg.SessionDir)
			}

			provReg, err := buildProviderRegistry(&cfg, apiKey, model, baseURL)
			if err != nil {
				return err
			}
			// The same process-level boundary the TUI installs; a run's own root
			// arrives with its request and is frozen onto its context by
			// sessionrun (docs/service-mode.md §3).
			installSandboxBoundary(layers)
			if cfg.Sandbox != nil && len(cfg.Sandbox.DenyCommands) > 0 {
				tool.DefaultSandbox.DenyCommands = append(
					tool.DefaultSandbox.DenyCommands, cfg.Sandbox.DenyCommands...)
			}
			applySandboxCapabilityPolicy(&cfg, layers.User)

			built, err := compose.New(compose.Settings{
				Config:    &cfg,
				Layers:    layers,
				Providers: provReg,
			})
			if err != nil {
				return err
			}

			clients, clientsPath, tokenPath, err := resolveServeClients(clientsFile, tokenFile, cfg.SessionDir)
			if err != nil {
				return err
			}
			addr, err := serve.ResolveListen(serve.Exposure{
				Host:        listen,
				Port:        port,
				TLSCert:     tlsCert,
				TLSKey:      tlsKey,
				ClientsFile: clientsFile,
			})
			if err != nil {
				return err
			}
			if auditLog == "" {
				auditLog = serve.DefaultAuditPath(cfg.SessionDir)
			}

			srv, err := serve.New(serve.Config{
				Version:     Version,
				Clients:     clients,
				ClientsFile: clientsPath,
				TLSCert:     tlsCert,
				TLSKey:      tlsKey,
				AuditPath:   auditLog,
				GrantRoots:  grantRoots,
				Sessions:    session.NewStore(cfg.SessionDir),
				// One run at a time in v1, and sessionrun rebuilds the history
				// per run, so one agent serves them all.
				NewAgent: func() *agent.Agent { return built.Agent },
			})
			if err != nil {
				return err
			}
			defer srv.Close()

			ln, err := net.Listen("tcp", addr)
			if err != nil {
				return fmt.Errorf("serve: listen %s: %w", addr, err)
			}
			scheme := "http"
			if tlsCert != "" {
				scheme = "https"
			}
			where := "token file: " + tokenPath
			if clientsPath != "" {
				where = "clients file: " + clientsPath
			}
			fmt.Printf("TinyCode service on %s://%s (%s, audit: %s)\n", scheme, ln.Addr(), where, auditLog)

			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return srv.Serve(ctx, ln)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "127.0.0.1", "address to bind; loopback only until the deferred remote slice")
	cmd.Flags().IntVar(&port, "port", 7707, "port to bind (0 picks an ephemeral one)")
	cmd.Flags().StringVar(&tokenFile, "token-file", "", "read the bearer token from this file instead of generating one (loopback single client)")
	cmd.Flags().StringVar(&clientsFile, "clients-file", "", "named clients with scopes; required off loopback and re-read on change")
	cmd.Flags().StringVar(&tlsCert, "tls-cert", "", "TLS certificate for the listener (required off loopback)")
	cmd.Flags().StringVar(&tlsKey, "tls-key", "", "TLS key for the listener (required off loopback)")
	cmd.Flags().StringVar(&auditLog, "audit-log", "", "append-only JSONL audit log (default: beside the token file)")
	cmd.Flags().StringArrayVar(&grantRoots, "grant-root", nil, "a directory a request may add to one run's writable roots (repeatable)")
	cmd.Flags().StringVar(&sessionDir, "session-dir", "", "session directory")
	cmd.Flags().StringVar(&model, "model", "", "model name")
	cmd.Flags().StringVar(&apiKey, "api-key", "", "API key")
	cmd.Flags().StringVar(&baseURL, "base-url", "", "API base URL")
	cmd.Flags().StringVar(&logLevel, "log-level", "", "log level")
	return cmd
}

// resolveServeClients answers "who may call": the provisioned clients file when
// one was named (the server re-reads it, so a token can be revoked without a
// restart), otherwise one loopback client whose token came from --token-file or
// a fresh random token written 0600. A token that cannot be written fails the
// start rather than leaving the service open (docs/service-mode.md §2).
func resolveServeClients(clientsFile, tokenFile, sessionDir string) ([]serve.Client, string, string, error) {
	if clientsFile != "" {
		// Fail the start on a malformed file; the server re-reads it later for
		// revocations.
		if _, err := serve.LoadClientsFile(clientsFile); err != nil {
			return nil, "", "", err
		}
		return nil, clientsFile, "", nil
	}
	if tokenFile != "" {
		token, err := serve.ReadToken(tokenFile)
		if err != nil {
			return nil, "", "", err
		}
		return []serve.Client{{Name: "local", Token: token, Scopes: []string{serve.ScopeAll}}}, "", tokenFile, nil
	}
	path := serve.DefaultTokenPath(sessionDir)
	token, err := serve.Token()
	if err != nil {
		return nil, "", "", err
	}
	if err := serve.WriteToken(path, token); err != nil {
		return nil, "", "", err
	}
	return []serve.Client{{Name: "local", Token: token, Scopes: []string{serve.ScopeAll}}}, "", path, nil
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
		tool.SetCheckpointRoot(config.ExpandPath(dir))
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
	if pc.MaxTokens < 0 || pc.MaxTokensCeiling < 0 {
		return fmt.Errorf("provider %q: max_tokens and max_tokens_ceiling must not be negative", label)
	}
	if pc.ThinkingBudgetTokens > 0 {
		switch typ {
		case "anthropic", "gemini", "bedrock":
		default:
			return fmt.Errorf("provider %q: thinking_budget_tokens is not supported by the %s backend (want 0 there)",
				label, typ)
		}
	}
	if pc.Seed != nil {
		switch typ {
		case "anthropic", "bedrock":
			return fmt.Errorf("provider %q: seed is not supported by the %s backend", label, typ)
		}
	}
	if typ == "anthropic" && pc.ThinkingBudgetTokens > 0 && pc.Temperature != nil && *pc.Temperature != 1 {
		return fmt.Errorf("provider %q: anthropic extended thinking requires temperature 1 (got %v)",
			label, *pc.Temperature)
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
		if gs, ok := prov.(interface {
			SetGenerationSettings(agent.GenerationSettings)
		}); ok {
			gs.SetGenerationSettings(agent.GenerationSettings{
				MaxTokens:        pc.MaxTokens,
				MaxTokensCeiling: pc.MaxTokensCeiling,
				Temperature:      pc.Temperature,
				Seed:             pc.Seed,
			})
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
		img, err := types.ReadImage(config.ExpandPath(path))
		if err != nil {
			return nil, err
		}
		images = append(images, img)
	}
	return images, nil
}
