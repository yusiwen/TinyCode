package compose

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/config"
	"github.com/yusiwen/tinycode/tlog"
	"github.com/yusiwen/tinycode/types"
)

// projectContext reads the project-level context files (AGENTS.md, CLAUDE.md,
// .tinycode.md) from the current working directory. The first match wins.
func projectContext() string {
	names := []string{"AGENTS.md", "CLAUDE.md", ".tinycode.md"}
	for _, name := range names {
		path := filepath.Join(".", name)
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			return string(data)
		}
	}
	return ""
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
func ApplyAgentOverrides(reg *agent.Registry, cfg *config.Config, routes agent.RouteResolver) error {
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
		if override.Temperature != nil {
			aCfg.Temperature = override.Temperature
		}
		if override.Seed != nil {
			aCfg.Seed = override.Seed
		}
		if override.MaxTokens > 0 {
			aCfg.MaxTokens = override.MaxTokens
		}
	}
	return nil
}
