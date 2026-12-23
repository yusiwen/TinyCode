package agent

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yusiwen/tinycode/types"
)

// TestTrajectoryWritesOptionalRunDetails pins the writer half of the optional
// record fields added for #369/#370/#371: sampling on run.start, what a call
// actually sent on llm.call, and the ending explanation on run.end.
func TestTrajectoryWritesOptionalRunDetails(t *testing.T) {
	dir := t.TempDir()
	traj := NewTrajectory(dir, TrajectoryCaptureFull)
	temp := 0.0
	seed := 7
	run := traj.Start(RunMetadata{
		Provider: "route",
		Model:    "m",
		Sampling: &types.Sampling{Temperature: &temp, Seed: &seed},
	})
	if run == nil {
		t.Fatal("Start returned nil")
	}
	maxTokens := 8192
	run.LLMCall(0, time.Second, 0, trajectoryOutcomeEmpty, types.Usage{}, false, nil,
		"route", "m", &types.SentParams{MaxTokens: &maxTokens, Temperature: &temp, Seed: &seed, SeedSent: true})

	reason := "provider_error"
	errText := "boom"
	emptyCalls := 0
	run.EndWithDetails("error", 1, time.Second, types.Usage{}, nil, 0, RunEndDetails{
		Reason:     &reason,
		Error:      &errText,
		EmptyCalls: &emptyCalls,
	})

	_, events := onlyRun(t, dir)
	start := ofType(events, TrajectoryRunStart)[0]
	sampling, ok := start["sampling"].(map[string]any)
	if !ok {
		t.Fatalf("run.start sampling = %v, want an object", start["sampling"])
	}
	if sampling["temperature"] != float64(0) || sampling["seed"] != float64(7) {
		t.Fatalf("run.start sampling = %v, want temperature 0 and seed 7", sampling)
	}

	call := ofType(events, TrajectoryLLMCall)[0]
	sent, ok := call["sent"].(map[string]any)
	if !ok {
		t.Fatalf("llm.call sent = %v, want an object", call["sent"])
	}
	if sent["max_tokens"] != float64(8192) || sent["temperature"] != float64(0) ||
		sent["seed"] != float64(7) || sent["seed_sent"] != true {
		t.Fatalf("llm.call sent = %v", sent)
	}

	end := ofType(events, TrajectoryRunEnd)[0]
	if end["reason"] != "provider_error" || end["error"] != "boom" || end["empty_calls"] != float64(0) {
		t.Fatalf("run.end details = %v", end)
	}

	// The shorthand must keep writing the old, smaller line: absent is not a zero.
	second := traj.Start(RunMetadata{})
	second.End(trajectoryStopFinal, 1, time.Second, types.Usage{}, nil, 0)
	files := trajectoryFiles(t, dir)
	if len(files) != 2 {
		t.Fatalf("want two trajectory files, got %d", len(files))
	}
	secondEvents := trajectoryLines(t, filepath.Join(dir, files[1]))
	last := ofType(secondEvents, TrajectoryRunEnd)[0]
	for _, field := range []string{"reason", "error", "empty_calls"} {
		if _, present := last[field]; present {
			t.Fatalf("End wrote %s = %v; an unrecorded optional field must be absent", field, last[field])
		}
	}
}

// TestRecordCallWritesWhatTheProviderSaidItSent is the agent-side seam: the
// record uses the provider's report rather than the request's values.
func TestRecordCallWritesWhatTheProviderSaidItSent(t *testing.T) {
	dir := t.TempDir()
	temp := 0.25
	seed := 11
	maxTokens := 2048
	provider := &MockProvider{ChatFunc: func(_ context.Context, _ types.ChatRequest) (*types.ChatResponse, error) {
		return &types.ChatResponse{
			Content: "done",
			Sent:    &types.SentParams{MaxTokens: &maxTokens, Temperature: &temp, Seed: &seed, SeedSent: true},
		}, nil
	}}
	a := New(provider)
	a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatalf("run: %v", err)
	}
	_, events := onlyRun(t, dir)
	call := ofType(events, TrajectoryLLMCall)[0]
	sent, ok := call["sent"].(map[string]any)
	if !ok {
		t.Fatalf("llm.call sent = %v, want the provider's report", call["sent"])
	}
	if sent["max_tokens"] != float64(2048) || sent["temperature"] != 0.25 || sent["seed"] != float64(11) {
		t.Fatalf("llm.call sent = %v", sent)
	}
}
