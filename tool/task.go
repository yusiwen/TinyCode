package tool

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/tlog"
	"github.com/yusiwen/tinycode/types"
)

// syncTaskTimeoutDefault is the production timeout for a synchronous
// sub-agent run.
const syncTaskTimeoutDefault = 120 * time.Second

// taskTimeout bounds a synchronous sub-agent run. It is a variable so tests can
// shorten it; production keeps syncTaskTimeoutDefault.
var taskTimeout = syncTaskTimeoutDefault

// TaskToolDeps holds the dependencies the task tool needs to create sub-agents.
type TaskToolDeps struct {
	// ResolveProvider names the provider a route refers to; the empty route is the
	// session's active provider. It is resolved when a sub-agent starts rather
	// than captured at startup, so a provider switch made in the session reaches
	// the sub-agents too (roadmap A5).
	ResolveProvider func(route string) (agent.LLMProvider, error)
	// AllTools is the full list of registered tools available for sub-agents.
	AllTools []agent.Tool
	// GetAgentConfig returns a sub-agent config by name (from DefaultAgents).
	// Returns nil if the agent is not found or is not a subagent.
	GetAgentConfig func(name string) *agent.AgentConfig
	// BgTaskMgr is the shared background task manager.
	BgTaskMgr *BackgroundTaskManager
	// Token budgets copied onto every sub-agent this tool builds. Zero means
	// unlimited. A sub-agent's spend is counted against itself, not against the
	// parent's totals: attribution across agents is roadmap G1, and pretending
	// otherwise would report a number that cannot be computed.
	BudgetTokensPerRun     int
	BudgetTokensPerSession int
	// MaxConsecutiveEmpty is copied to every sub-agent so the loop's
	// empty-response bound does not change on delegation. Zero means the loop
	// default (2).
	MaxConsecutiveEmpty int
	// PriceTable is the declared rate table sub-agents price against, so a
	// delegated call is accounted the same way as one the parent made. Nil
	// prices nothing, which is reported as an unknown cost rather than as zero.
	PriceTable *agent.PriceTable
	// Worktrees gives each writing sub-agent its own git worktree (roadmap C3,
	// S2). Read-only agents never get one, and a project that is not a git
	// repository falls back to sharing the tree and says so in the task result.
	Worktrees bool
	// ParentRun returns the run that is delegating, or nil when nothing is being
	// recorded. A sub-agent hangs its own file off it: the delegated work is the
	// cost attribution problem, and a record that pooled it into the parent's
	// file could not answer which agent spent it.
	ParentRun func() *agent.TrajectoryRun
}

// resolveTaskProvider picks the provider a sub-agent's configured route names. An
// agent with no route uses the session's active provider, which is why the lookup
// happens here rather than at startup.
func resolveTaskProvider(deps *TaskToolDeps, cfg *agent.AgentConfig) (agent.LLMProvider, error) {
	if deps.ResolveProvider == nil {
		return nil, fmt.Errorf("task: no provider resolver is attached")
	}
	route := ""
	if cfg != nil {
		route = cfg.Route
	}
	provider, err := deps.ResolveProvider(route)
	if err != nil {
		return nil, fmt.Errorf("task: %w", err)
	}
	return provider, nil
}

// TaskTool creates the task tool for delegating to sub-agents.
func TaskTool(deps *TaskToolDeps) agent.Tool {
	return agent.Tool{
		Name: "task",
		Description: "Delegate a unit of work to a sub-agent for focused execution. " +
			"The sub-agent runs independently and its step count does not count against your step budget.\n\n" +
			"Use this when a task involves multiple independent work items " +
			"(e.g. creating separate modules, searching multiple patterns, or running independent builds). " +
			"Each task call counts as ONE external step regardless of how many internal steps the sub-agent uses.\n\n" +
			"Available sub-agents:\n" +
			"- explore: Read-only codebase searches. Use for finding files, searching patterns, reading code.\n" +
			"- general: Full execution with bash, write, edit. Use for creating files, running commands, modifying code.\n\n" +
			"Modes:\n" +
			"- Sync (default): task({agent:'general', goal:'Create module A'}) — blocks until complete\n" +
			"- Background: task({agent:'general', goal:'Build module B', bg:true}) — returns task_id immediately; " +
			"use task_collect({id: 'task_1'}) to retrieve the result later",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"agent": map[string]any{
					"type":        "string",
					"description": "The sub-agent to use: explore (read-only) or general (full execution)",
					"enum":        []string{"explore", "general"},
				},
				"goal": map[string]any{
					"type":        "string",
					"description": "What the sub-agent should accomplish. Be specific and self-contained.",
				},
				"bg": map[string]any{
					"type":        "boolean",
					"description": "Run in background (default: false). When true, returns task_id immediately; use task_collect to get results.",
				},
			},
			"required": []string{"agent", "goal"},
		},
		Execute: func(ctx context.Context, args map[string]any) (string, error) {
			name, _ := args["agent"].(string)
			goal, _ := args["goal"].(string)
			if name == "" || goal == "" {
				return "", fmt.Errorf("task: agent and goal are required")
			}

			// Background mode
			if bg, _ := args["bg"].(bool); bg && deps.BgTaskMgr != nil {
				taskID := deps.BgTaskMgr.Start(ctx, deps, name, goal)
				return fmt.Sprintf("[task %s started] %s — %s\nUse task_collect({id: %q}) to retrieve the result.",
					taskID, name, goal, taskID), nil
			}

			// Synchronous mode (original behavior)
			cfg := deps.GetAgentConfig(name)
			if cfg == nil {
				return "", fmt.Errorf("task: unknown agent %q", name)
			}
			var subTools []agent.Tool
			for _, t := range deps.AllTools {
				if cfg.IsToolAllowed(t.Name) {
					subTools = append(subTools, t)
				}
			}
			tlog.Debug("task", "agent_label", "agent", name)
			SetAgentLabel(name)
			provider, err := resolveTaskProvider(deps, cfg)
			if err != nil {
				return "", err
			}
			// The label goes on the sub-agent's scope, so its checkpoint
			// manifests are distinct from the parent's even though both count
			// runs from 1 (roadmap C3).
			label := TaskLabelFor(name)
			sub := agent.New(provider)
			sub.ScopeTask = label
			// A writing sub-agent works in its own tree when isolation is on
			// (roadmap C3, S2). The policy that governs its tools comes from the
			// worktree's root, so its opens and its `bash` agree with the fence.
			tree, wtNote := prepareSubagentWorktree(ctx, deps, cfg, label)
			parentRun := runKey(ctx)
			// The route was resolved into the provider above, so the sub-agent
			// must not try to resolve it again: it has no registry, and keeping
			// the route would make every call fail. The config is copied because
			// the registry's entry is shared with other agents (roadmap A5).
			subCfg := *cfg
			subCfg.Route = ""
			sub.Config = &subCfg
			sub.Tools = subTools
			sub.MaxSteps = cfg.MaxSteps
			sub.ShowThinking = false
			sub.SessionStore = nil
			sub.BudgetTokensPerRun = deps.BudgetTokensPerRun
			sub.BudgetTokensPerSession = deps.BudgetTokensPerSession
			sub.MaxConsecutiveEmpty = deps.MaxConsecutiveEmpty
			sub.PriceTable = deps.PriceTable
			if deps.ParentRun != nil {
				sub.TrajectoryParent = deps.ParentRun()
			}

			tlog.Debug("task", "start", "agent", name, "goal", goal,
				"tools", len(subTools), "maxSteps", cfg.MaxSteps)

			type result struct {
				output string
				err    error
			}
			// The sub-agent runs on a derived, cancellable context so a timeout
			// or a cancelled parent context stops it instead of leaving it to
			// keep calling tools in the background. The channel is buffered so
			// an abandoned goroutine can always deliver its result and exit.
			// A delegated agent has no authority over the session's goal; the
			// marker is what the goal tool checks (types.InSubagent).
			runCtx, cancel := context.WithCancel(types.WithSubagent(ctx))
			if tree.path != "" {
				runCtx = types.WithSandboxPolicy(runCtx, policyWithRoot(ctx, tree.path))
			} else if !mayWrite(cfg) {
				// A read-only agent narrows to the container when the host has one:
				// its commands lose the network and the host's filesystem, and
				// nothing it could do is granted (roadmap C6, S3).
				if narrowed, ok := ReadOnlyTier(runPolicy(ctx)); ok {
					runCtx = types.WithSandboxPolicy(runCtx, narrowed)
				}
			}
			defer cancel()
			ch := make(chan result, 1)
			go func() {
				out, err := sub.Run(runCtx, goal)
				ch <- result{out, err}
			}()

			var r result
			select {
			case r = <-ch:
			case <-time.After(taskTimeout):
				cancel()
				return "", fmt.Errorf("task: sub-agent %q timed out after 120s", name)
			case <-ctx.Done():
				// Prefer a result that is already available; only report the
				// cancellation when the sub-agent did not finish in time.
				select {
				case r = <-ch:
				default:
					cancel()
					return "", fmt.Errorf("task: sub-agent %q failed: %w", name, ctx.Err())
				}
			}

			// Two delegated tasks in one run can write the same file; the note
			// is what makes the collision visible instead of a silent lost
			// update (roadmap C3).
			if note := ConflictNote(ctx, label); note != "" {
				r.output = strings.TrimSpace(r.output + "\n" + note)
			}
			// A task that worked in its own tree is merged back here: the diff is
			// applied to the main tree, a path another task already applied is
			// refused, and a tree is kept whenever the apply could not finish
			// (roadmap C3, S3).
			if tree.path != "" {
				apply := applyWorktree(tree.toplevel, tree.path, label, parentRun)
				if apply.Err == nil && len(apply.Conflict) == 0 {
					if err := RemoveWorktree(tree.toplevel, tree.path); err != nil {
						tlog.Warn("task.worktree", "remove_failed", "path", tree.path, "error", err)
					}
				}
				wtNote = applyNote(tree.path, apply)
			}
			if wtNote != "" {
				r.output = strings.TrimSpace(r.output + "\n" + wtNote)
			}
			if r.err != nil {
				tlog.Debug("task", "error", "agent", name, "err", r.err)
				if strings.Contains(r.err.Error(), "max steps") {
					if r.output != "" {
						return fmt.Sprintf("[task %q hit max steps — partial result]\n%s", name, r.output), nil
					}
					return fmt.Sprintf("[task %q hit max steps — no output]", name), nil
				}
				return "", fmt.Errorf("task: sub-agent %q failed: %w", name, r.err)
			}
			tlog.Debug("task", "done", "agent", name, "output_size", len(r.output))
			return r.output, nil
		},
	}
}

// TaskCollectTool creates the tool for collecting background task results.
func TaskCollectTool(mgr *BackgroundTaskManager) agent.Tool {
	return agent.Tool{
		Name: "task_collect",
		Description: "Retrieve results from background tasks started with task(bg=true). " +
			"Blocks until the specified task completes. " +
			"Use this after launching multiple background tasks to collect their results.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "Task ID to collect (e.g., task_1). Use a single ID per call.",
				},
			},
			"required": []string{"id"},
		},
		Execute: func(ctx context.Context, args map[string]any) (string, error) {
			id, _ := args["id"].(string)
			if id == "" {
				return "", fmt.Errorf("task_collect: id is required")
			}
			result, err := mgr.CollectContext(ctx, id)
			if err != nil {
				return "", err
			}
			return result, nil
		},
	}
}
