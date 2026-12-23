package agent

import (
	"testing"

	"github.com/yusiwen/tinycode/types"
)

// TestBoostedCapFollowsTheLadder pins min(base × 2^k, ceiling), the 4×base
// default ceiling and the rule that a ceiling never lowers an explicit base.
func TestBoostedCapFollowsTheLadder(t *testing.T) {
	cases := []struct {
		base, retries, ceiling int
		want                   int
	}{
		{1000, 0, 0, 1000},
		{1000, 1, 0, 2000},
		{1000, 2, 0, 4000},
		{1000, 3, 0, 4000},
		{1000, 1, 3000, 2000},
		{1000, 2, 3000, 3000},
		{1000, 2, 500, 1000}, // never lower the base
		{1000, 2, 1000, 1000},
		{1000, 1, 1500, 1500},
		{0, 1, 0, 8192}, // a zero base falls back to 4096 first
	}
	for _, tc := range cases {
		if got := boostedCap(tc.base, tc.retries, tc.ceiling); got != tc.want {
			t.Errorf("boostedCap(%d, %d, %d) = %d, want %d",
				tc.base, tc.retries, tc.ceiling, got, tc.want)
		}
	}
}

// TestMaxTokensResolution: request value → route default → 4096, with the
// ladder applied only after the base has been resolved.
func TestMaxTokensResolution(t *testing.T) {
	g := &generationDefaults{}
	if got := g.maxTokensFor(types.ChatRequest{}); got != defaultMaxTokens {
		t.Fatalf("unset = %d, want the 4096 fallback", got)
	}
	g.SetGenerationSettings(GenerationSettings{MaxTokens: 1000, MaxTokensCeiling: 3000})
	if got := g.maxTokensFor(types.ChatRequest{}); got != 1000 {
		t.Fatalf("route default = %d, want 1000", got)
	}
	if got := g.maxTokensFor(types.ChatRequest{MaxTokens: 500}); got != 500 {
		t.Fatalf("request override = %d, want 500", got)
	}
	if got := g.maxTokensFor(types.ChatRequest{EmptyRetries: 1}); got != 2000 {
		t.Fatalf("second call (retry 1) = %d, want 2000", got)
	}
	if got := g.maxTokensFor(types.ChatRequest{MaxTokens: 500, EmptyRetries: 2}); got != 2000 {
		t.Fatalf("request override at retry 2 = %d, want 2000 (500×4, capped by ceiling 3000)", got)
	}
	g.SetGenerationSettings(GenerationSettings{MaxTokens: 1000})
	if got := g.maxTokensFor(types.ChatRequest{EmptyRetries: 2}); got != 4000 {
		t.Fatalf("no-ceiling retry 2 = %d, want the 4×base default", got)
	}
}

// TestRequestedMaxTokensPrefersTheAgentConfig: the config override wins over
// the runtime field, as MaxSteps does; zero means unset and reaches the
// provider as zero so its route default, then 4096, can apply.
func TestRequestedMaxTokensPrefersTheAgentConfig(t *testing.T) {
	a := &Agent{MaxTokens: 100}
	if got := a.requestedMaxTokens(); got != 100 {
		t.Fatalf("runtime field = %d, want 100", got)
	}
	a.Config = &AgentConfig{MaxTokens: 300}
	if got := a.requestedMaxTokens(); got != 300 {
		t.Fatalf("config override = %d, want 300", got)
	}
	a.Config.MaxTokens = 0
	if got := a.requestedMaxTokens(); got != 100 {
		t.Fatalf("after clearing the override = %d, want the runtime field", got)
	}
	if got := (&Agent{}).requestedMaxTokens(); got != 0 {
		t.Fatalf("unset = %d, want 0 (provider resolves)", got)
	}
}
