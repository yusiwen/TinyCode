package config

import (
	"encoding/json"
	"testing"
)

// TestSamplingPointersSurviveJSONAndMerge pins the two places a zero sampling
// value could disappear: JSON decoding into a plain float would collapse unset
// with zero, and the merge's "non-zero overrides" rule would ignore an explicit
// zero from a later layer.
func TestSamplingPointersSurviveJSONAndMerge(t *testing.T) {
	const raw = `{
		"providers": [{"name": "p", "type": "openai", "temperature": 0, "seed": 0}],
		"agents": {"build": {"temperature": 0, "seed": 0}}
	}`
	var cfg Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(cfg.Providers) != 1 || cfg.Providers[0].Temperature == nil || *cfg.Providers[0].Temperature != 0 ||
		cfg.Providers[0].Seed == nil || *cfg.Providers[0].Seed != 0 {
		t.Fatalf("provider sampling = %+v, want recorded zeros", cfg.Providers)
	}
	if cfg.Agents["build"].Temperature == nil || *cfg.Agents["build"].Temperature != 0 ||
		cfg.Agents["build"].Seed == nil || *cfg.Agents["build"].Seed != 0 {
		t.Fatalf("agent sampling = %+v, want recorded zeros", cfg.Agents["build"])
	}

	high, highSeed := 0.7, 9
	merged := merge(cfg, Config{Agents: map[string]AgentOverride{
		"build": {Temperature: &high, Seed: &highSeed},
	}})
	if *merged.Agents["build"].Temperature != 0.7 || *merged.Agents["build"].Seed != 9 {
		t.Fatalf("a later layer did not override: %+v", merged.Agents["build"])
	}
	zero, zeroSeed := 0.0, 0
	merged = merge(merged, Config{Agents: map[string]AgentOverride{
		"build": {Temperature: &zero, Seed: &zeroSeed},
	}})
	if merged.Agents["build"].Temperature == nil || *merged.Agents["build"].Temperature != 0 ||
		merged.Agents["build"].Seed == nil || *merged.Agents["build"].Seed != 0 {
		t.Fatalf("an explicit zero was dropped by the merge: %+v", merged.Agents["build"])
	}

	// An absent field in a later layer must leave the earlier value alone.
	merged = merge(merged, Config{Agents: map[string]AgentOverride{"build": {MaxSteps: 4}}})
	if merged.Agents["build"].Temperature == nil || *merged.Agents["build"].Temperature != 0 {
		t.Fatalf("a later absent sampling field cleared the value: %+v", merged.Agents["build"])
	}
}
