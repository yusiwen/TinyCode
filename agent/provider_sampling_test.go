package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yusiwen/tinycode/types"
)

func floatPtr(value float64) *float64 { return &value }
func intPtr(value int) *int           { return &value }

// TestOpenAISamplingDefaultsAndExplicitZero pins the two facts the record must
// tell apart: a route default fills an unset request field, and an explicit
// zero overrides it and is written as zero.
func TestOpenAISamplingDefaultsAndExplicitZero(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()

	p := NewOpenAIProvider("sk-test", srv.URL, "m")
	p.SetGenerationSettings(GenerationSettings{Temperature: floatPtr(0.25), Seed: intPtr(7)})

	msgs := []types.Message{{Role: types.RoleUser, Content: "hi"}}
	resp, err := p.Chat(context.Background(), types.ChatRequest{Messages: msgs, MaxTokens: 16})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotBody["temperature"] != 0.25 || gotBody["seed"] != float64(7) {
		t.Fatalf("body temperature/seed = %v / %v, want the route defaults", gotBody["temperature"], gotBody["seed"])
	}
	if resp.Sent == nil || resp.Sent.Temperature == nil || *resp.Sent.Temperature != 0.25 ||
		resp.Sent.Seed == nil || *resp.Sent.Seed != 7 || !resp.Sent.SeedSent {
		t.Fatalf("sent = %+v, want the route defaults", resp.Sent)
	}

	zero, zeroSeed := 0.0, 0
	resp, err = p.Chat(context.Background(), types.ChatRequest{
		Messages: msgs, MaxTokens: 16, Temperature: &zero, Seed: &zeroSeed,
	})
	if err != nil {
		t.Fatalf("Chat with explicit zero: %v", err)
	}
	if v, ok := gotBody["temperature"]; !ok || v != 0.0 {
		t.Fatalf("body temperature = %v (present=%v), want an explicit 0", v, ok)
	}
	if v, ok := gotBody["seed"]; !ok || v != 0.0 {
		t.Fatalf("body seed = %v (present=%v), want an explicit 0", v, ok)
	}
	if resp.Sent == nil || resp.Sent.Temperature == nil || *resp.Sent.Temperature != 0 ||
		resp.Sent.Seed == nil || *resp.Sent.Seed != 0 || !resp.Sent.SeedSent {
		t.Fatalf("sent = %+v, want explicit zeros", resp.Sent)
	}
}

// TestOllamaSamplingGoesIntoOptions: Ollama has no top-level temperature/seed
// fields; its options map is the wire format and must carry the resolved value.
func TestOllamaSamplingGoesIntoOptions(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		io.WriteString(w, `{"message":{"role":"assistant","content":"hi"}}`)
	}))
	defer srv.Close()

	p := NewOllamaProvider(srv.URL, "m")
	p.SetGenerationSettings(GenerationSettings{Temperature: floatPtr(0.1), Seed: intPtr(3)})
	resp, err := p.Chat(context.Background(), types.ChatRequest{
		Messages: []types.Message{{Role: types.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	options, _ := gotBody["options"].(map[string]any)
	if options["temperature"] != 0.1 || options["seed"] != float64(3) {
		t.Fatalf("options = %v, want temperature 0.1 and seed 3", options)
	}
	if resp.Sent == nil || resp.Sent.Seed == nil || *resp.Sent.Seed != 3 {
		t.Fatalf("sent = %+v", resp.Sent)
	}
}

// TestNativeSamplingWireFields covers the three native request shapes that are
// pure body builders: Anthropic's top-level temperature, Gemini's generation
// config, and Bedrock's inferenceConfig (which has no seed).
func TestNativeSamplingWireFields(t *testing.T) {
	msgs := []types.Message{{Role: types.RoleUser, Content: "hi"}}
	req := types.ChatRequest{Messages: msgs, MaxTokens: 16}

	t.Run("anthropic", func(t *testing.T) {
		p := NewAnthropicProvider("k", "http://example.invalid", "m")
		p.SetGenerationSettings(GenerationSettings{Temperature: floatPtr(0.4)})
		body, err := p.requestBody("m", req)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		if got["temperature"] != 0.4 {
			t.Fatalf("temperature = %v, want 0.4", got["temperature"])
		}
		zero := 0.0
		reqZero := req
		reqZero.Temperature = &zero
		body, err = p.requestBody("m", reqZero)
		if err != nil {
			t.Fatalf("explicit zero: %v", err)
		}
		got = nil
		_ = json.Unmarshal(body, &got)
		if got["temperature"] != 0.0 {
			t.Fatalf("explicit-zero temperature = %v", got["temperature"])
		}

		withSeed := req
		withSeed.Seed = intPtr(1)
		if _, err := p.requestBody("m", withSeed); err == nil {
			t.Fatal("anthropic accepted a seed")
		}
		p.SetThinkingBudget(1024)
		p.SetGenerationSettings(GenerationSettings{Temperature: floatPtr(0.4)})
		if _, err := p.requestBody("m", req); err == nil {
			t.Fatal("extended thinking with temperature 0.4 was accepted")
		}
	})

	t.Run("gemini", func(t *testing.T) {
		p := NewGeminiProvider("k", "http://example.invalid", "m")
		p.SetGenerationSettings(GenerationSettings{Temperature: floatPtr(0.4), Seed: intPtr(7)})
		body, err := p.requestBody(req)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		gen, _ := got["generationConfig"].(map[string]any)
		if gen["temperature"] != 0.4 || gen["seed"] != float64(7) {
			t.Fatalf("generationConfig = %v, want temperature 0.4 and seed 7", gen)
		}
	})

	t.Run("bedrock", func(t *testing.T) {
		p := NewBedrockProvider("ak", "sk", "", "us-east-1", "http://example.invalid", "m")
		p.SetGenerationSettings(GenerationSettings{Temperature: floatPtr(0.4)})
		body, err := p.requestBody(req)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		config, _ := got["inferenceConfig"].(map[string]any)
		if config["temperature"] != 0.4 {
			t.Fatalf("inferenceConfig = %v, want temperature 0.4", config)
		}
		p.SetGenerationSettings(GenerationSettings{Seed: intPtr(1)})
		if _, err := p.requestBody(req); err == nil {
			t.Fatal("bedrock accepted a seed")
		}
	})
}

// TestAgentRecordsConfiguredSampling: the plan is on run.start (always a
// recorded object), the request carries the explicit zero, and RunSummary reads
// the plan back.
func TestAgentRecordsConfiguredSampling(t *testing.T) {
	zero, zeroSeed := 0.0, 0
	var got types.ChatRequest
	provider := &MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		got = req
		return &types.ChatResponse{Content: "done"}, nil
	}}
	a := New(provider)
	a.Config = &AgentConfig{Name: "build", Temperature: &zero, Seed: &zeroSeed}
	dir := t.TempDir()
	a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)

	result, err := a.RunWithOutcome(context.Background(), "go", nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Stop != types.RunStopFinal {
		t.Fatalf("stop = %q", result.Stop)
	}
	if got.Temperature == nil || *got.Temperature != 0 || got.Seed == nil || *got.Seed != 0 {
		t.Fatalf("request sampling = %v/%v, want explicit zeros", got.Temperature, got.Seed)
	}

	_, events := onlyRun(t, dir)
	start := ofType(events, TrajectoryRunStart)[0]
	sampling, ok := start["sampling"].(map[string]any)
	if !ok {
		t.Fatalf("run.start sampling = %v, want an object", start["sampling"])
	}
	if sampling["temperature"] != 0.0 || sampling["seed"] != 0.0 {
		t.Fatalf("run.start sampling = %v, want recorded zeros", sampling)
	}
	runs, err := ListRuns(dir, 0)
	if err != nil || len(runs) != 1 {
		t.Fatalf("ListRuns = %v, %v", runs, err)
	}
	if runs[0].Sampling == nil || runs[0].Sampling.Temperature == nil || *runs[0].Sampling.Temperature != 0 ||
		runs[0].Sampling.Seed == nil || *runs[0].Sampling.Seed != 0 {
		t.Fatalf("summary sampling = %+v, want recorded zeros", runs[0].Sampling)
	}
}

// TestAgentRecordsAnEmptySamplingPlan: no explicit config still records the
// fact as an empty object rather than leaving the field absent.
func TestAgentRecordsAnEmptySamplingPlan(t *testing.T) {
	a := New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
		return &types.ChatResponse{Content: "done"}, nil
	}})
	dir := t.TempDir()
	a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)
	if _, err := a.RunWithOutcome(context.Background(), "go", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	_, events := onlyRun(t, dir)
	start := ofType(events, TrajectoryRunStart)[0]
	if _, ok := start["sampling"].(map[string]any); !ok {
		t.Fatalf("run.start sampling = %v, want an empty object", start["sampling"])
	}
}
