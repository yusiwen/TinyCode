package agent

// AgentMode indicates how an agent is used.
type AgentMode string

const (
	AgentModePrimary  AgentMode = "primary"  // Can be a session default agent
	AgentModeSubagent AgentMode = "subagent" // Only invoked via task tool
)

// AgentConfig defines the configuration for a named agent.
type AgentConfig struct {
	Name         string
	Mode         AgentMode
	Hidden       bool // hidden from Tab switching and user-facing lists
	Description  string
	SystemPrompt string
	MaxSteps     int // 0 = unlimited
	// Route is the configured provider this agent's calls go to, and Model is
	// the model asked of it. They are parsed from a "<route>/<model>" override:
	// the route half selects the provider, the model half overrides that
	// provider's own default. An empty Route means the session's active
	// provider, with Model as an override for it (roadmap A5).
	Route string
	Model string
	// Temperature and Seed override the route's sampling defaults for this
	// agent. A nil pointer is "unset" and lets the route decide; a pointer to
	// zero is an explicit zero-temperature or seed-0 request.
	Temperature *float64
	Seed        *int
	// MaxTokens overrides the route's completion cap for this agent. Zero
	// means unset.
	MaxTokens    int
	AllowedTools []string // tool names allowed ("*" = all)
	DeniedTools  []string // tool names explicitly denied
	Permissions  Ruleset  // permission rules (replaces DeniedTools, Phase 3)
}

// IsToolAllowed returns true if the named tool is permitted by this config.
// Checks Permissions first (Phase 3), then falls back to DeniedTools/AllowedTools.
func (c *AgentConfig) IsToolAllowed(name string) bool {
	if len(c.Permissions) > 0 {
		return Evaluate(name, "*", c.Permissions...) != EffectDeny
	}
	for _, d := range c.DeniedTools {
		if d == name {
			return false
		}
	}
	if c.AllowedTools != nil {
		for _, a := range c.AllowedTools {
			if a == name {
				return true
			}
		}
		return false
	}
	return true
}

// DefaultAgents returns the built-in agent configurations.
func DefaultAgents() map[string]*AgentConfig {
	return map[string]*AgentConfig{
		"plan": {
			Name:        "plan",
			Mode:        AgentModePrimary,
			Description: "Plan mode — read-only analysis. Explore the codebase, search for patterns, read files, but CANNOT modify anything.",
			SystemPrompt: "You are TinyCode in PLAN mode. You can only read and analyze. " +
				"All write operations are blocked. You have no bash access and no file modification tools.\n\n" +
				"Your task is to:\n" +
				"1. Explore the codebase using read_file and search_files\n" +
				"2. Understand the user's request\n" +
				"3. Create a clear implementation plan\n" +
				"4. Present the plan to the user\n" +
				"5. Ask the user if they want to proceed — tell them to switch to build mode\n\n" +
				"IMPORTANT: You CANNOT write files, run shell commands, or modify anything. " +
				"After analyzing, create a detailed plan and ask the user to type /build to execute it.",
			MaxSteps: 20,
			Permissions: Ruleset{
				{Action: "*", Resource: "*", Effect: EffectDeny},
				{Action: "read_file", Resource: "*", Effect: EffectAllow},
				{Action: "search_files", Resource: "*", Effect: EffectAllow},
				{Action: "git_status", Resource: "*", Effect: EffectAllow},
				{Action: "git_diff", Resource: "*", Effect: EffectAllow},
				{Action: "git_branch", Resource: "*", Effect: EffectAllow},
				{Action: "git_log", Resource: "*", Effect: EffectAllow},
				{Action: "web_search", Resource: "*", Effect: EffectAllow},
				{Action: "web_extract", Resource: "*", Effect: EffectAllow},
				// Names must match lsp.ToolType exactly (lsp_definition,
				// lsp_references, lsp_hover, lsp_symbols).
				{Action: "lsp_definition", Resource: "*", Effect: EffectAllow},
				{Action: "lsp_references", Resource: "*", Effect: EffectAllow},
				{Action: "lsp_hover", Resource: "*", Effect: EffectAllow},
				{Action: "lsp_symbols", Resource: "*", Effect: EffectAllow},
				{Action: "load_skill", Resource: "*", Effect: EffectAllow},
				{Action: "todo", Resource: "*", Effect: EffectAllow},
			},
		},
		"build": {
			Name:        "build",
			Mode:        AgentModePrimary,
			Description: "Build mode — full read/write access. Implement changes, run tests, commit code.",
			SystemPrompt: "You are TinyCode in BUILD mode. You have full access to all tools " +
				"including write_file, git_commit, and task (for delegating to sub-agents). " +
				"Use tools to implement changes and verify your work. " +
				"Use blank lines to separate paragraphs in your responses for readability.\n\n" +
				"When a task involves multiple independent work items (e.g. creating separate modules, " +
				"searching for multiple patterns, or running parallel builds), delegate each independent " +
				"unit to a sub-agent using the task tool. This saves steps and parallelizes work:\n" +
				"- Use task({agent: 'explore', goal:'...'}) for read-only searches (files, patterns, content)\n" +
				"- Use task({agent: 'general', goal:'...'}) for full execution that needs bash, write, or edit\n" +
				"- Use task({agent: 'general', goal:'...', bg:true}) to launch work in the background and " +
				"collect results later with task_collect\n\n" +
				"The task tool counts as ONE step regardless of how many internal steps the sub-agent takes.\n\n" +
				"When delegating to sub-agents via task(), use relative paths (relative to the current " +
				"working directory), not absolute paths. Sub-agents run in the same project workspace " +
				"and inherit the working directory from the parent agent.\n\n" +
				"When the user asks for work that clearly will not fit in one turn — a migration, a " +
				"multi-file refactor, fixing every failing test or every issue matching a label — create " +
				"a goal with the goal tool (action create) before you start: one goal per session, and " +
				"the session keeps working on it, round after round, while it is idle. Do not create one " +
				"for a routine single-turn request.\n\n" +
				"Call goal get before any other goal action and pass back the exact goal_id and " +
				"revision. In a goal round you may read the goal, complete it (naming the evidence), or " +
				"block it (naming the concrete condition that persisted); creating, editing, pausing and " +
				"resuming require a direct human request. After a resume or a fork the goal comes back " +
				"disarmed: when the user asks to continue, call the goal tool with action resume.",
			MaxSteps: 50,
			Permissions: Ruleset{
				{Action: "*", Resource: "*", Effect: EffectAllow},
			},
		},
		"explore": {
			Name:        "explore",
			Mode:        AgentModeSubagent,
			Description: "Fast code exploration sub-agent. Specialized for searching files, reading code. No edit permissions and no bash.",
			SystemPrompt: "You are a file search specialist. You excel at thoroughly navigating and exploring codebases.\n\n" +
				"Your strengths:\n" +
				"- Searching for files by patterns using search_files\n" +
				"- Searching file contents with regex patterns\n" +
				"- Reading and analyzing file contents\n\n" +
				"Guidelines:\n" +
				"- Return file paths as absolute paths in your final response\n" +
				"- For clear communication, avoid using emojis\n" +
				"- Do NOT create or modify any files\n\n" +
				"Complete the user's search request efficiently and report your findings clearly.",
			MaxSteps: 15,
			Permissions: Ruleset{
				{Action: "*", Resource: "*", Effect: EffectDeny},
				{Action: "read_file", Resource: "*", Effect: EffectAllow},
				{Action: "search_files", Resource: "*", Effect: EffectAllow},
			},
		},
		"general": {
			Name:        "general",
			Mode:        AgentModeSubagent,
			Description: "General-purpose sub-agent for executing multi-step tasks and parallel work. Has full access to all tools including bash, write_file, edit. Can create and modify files independently. Cannot delegate further.",
			SystemPrompt: "You are a general-purpose sub-agent for executing independent work units. " +
				"You have full access to most tools including bash, write_file, edit, and git. " +
				"Your job is to complete the assigned task efficiently and independently.\n\n" +
				"You CANNOT delegate tasks to other agents, manage skills, or create/manage task lists. " +
				"Task tracking is the main agent's responsibility.\n\n" +
				"Return a concise summary of what you accomplished. Do NOT produce verbose output.",
			MaxSteps: 20,
			Permissions: Ruleset{
				{Action: "*", Resource: "*", Effect: EffectAllow},
				{Action: "task", Resource: "*", Effect: EffectDeny},
				{Action: "task_collect", Resource: "*", Effect: EffectDeny},
				{Action: "skill_manage", Resource: "*", Effect: EffectDeny},
				{Action: "todo", Resource: "*", Effect: EffectDeny},
			},
		},
		"compact": {
			Name:        "compact",
			Mode:        AgentModePrimary,
			Hidden:      true,
			Description: "Compresses conversation history when it exceeds the token threshold.",
			SystemPrompt: "You are a conversation summarizer. Given a conversation history, " +
				"produce a concise summary (3-5 sentences) covering:\n" +
				"- What tasks were completed\n" +
				"- What decisions were made\n" +
				"- What files were modified or created\n" +
				"- Any pending issues or remaining work\n\n" +
				"Focus on facts and outcomes. Omit greetings, meta-commentary, and tool output details.",
			MaxSteps: 1,
			Permissions: Ruleset{
				{Action: "*", Resource: "*", Effect: EffectDeny},
			},
		},
		"title": {
			Name:        "title",
			Mode:        AgentModePrimary,
			Hidden:      true,
			Description: "Generates a short descriptive title for a conversation.",
			SystemPrompt: "Generate a short, descriptive title (max 50 chars) for this conversation. " +
				"Use the format: 'Topic — action'. For example: 'tmux — analyze library dependencies' " +
				"or 'Todo feature — fix rendering layout'. Return ONLY the title, nothing else.",
			MaxSteps: 1,
			Permissions: Ruleset{
				{Action: "*", Resource: "*", Effect: EffectDeny},
			},
		},
	}
}
