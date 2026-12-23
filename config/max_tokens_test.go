package config

import (
	"encoding/json"
	"testing"
)

// TestMaxTokensAndEmptyBoundConfig: the cap knobs are plain ints (zero means
// unset), and the top-level empty bound merges like the other positive knobs.
func TestMaxTokensAndEmptyBoundConfig(t *testing.T) {
	const raw = `{
		"max_consecutive_empty": 3,
		"providers": [{"name": "p", "type": "openai", "max_tokens": 1500, "max_tokens_ceiling": 6000}],
		"agents": {"build": {"max_tokens": 800}}
	}`
	var cfg Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if cfg.MaxConsecutiveEmpty != 3 {
		t.Fatalf("max_consecutive_empty = %d, want 3", cfg.MaxConsecutiveEmpty)
	}
	if cfg.Providers[0].MaxTokens != 1500 || cfg.Providers[0].MaxTokensCeiling != 6000 {
		t.Fatalf("provider cap = %+v", cfg.Providers[0])
	}
	if cfg.Agents["build"].MaxTokens != 800 {
		t.Fatalf("agent max_tokens = %d, want 800", cfg.Agents["build"].MaxTokens)
	}

	merged := merge(cfg, Config{
		MaxConsecutiveEmpty: 5,
		Agents:              map[string]AgentOverride{"build": {MaxTokens: 900}},
	})
	if merged.MaxConsecutiveEmpty != 5 || merged.Agents["build"].MaxTokens != 900 {
		t.Fatalf("merge did not override: %+v", merged)
	}
	// Zero in a later layer is "unset": it must not erase what an earlier layer set.
	merged = merge(merged, Config{Agents: map[string]AgentOverride{"build": {MaxSteps: 4}}})
	if merged.Agents["build"].MaxTokens != 900 {
		t.Fatalf("a later absent max_tokens cleared the value: %+v", merged.Agents["build"])
	}
}
