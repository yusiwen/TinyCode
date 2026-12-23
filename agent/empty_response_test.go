package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/yusiwen/tinycode/types"
)

// TestConsecutiveEmptyResponsesStopAtTheBound is #369's acceptance: with a
// high step budget the loop still stops after the consecutive-empty bound, the
// second request differs from the first, and run.end carries the count and the
// class it paid for.
func TestConsecutiveEmptyResponsesStopAtTheBound(t *testing.T) {
	var requests []types.ChatRequest
	provider := &MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		copied := req
		copied.Messages = append([]types.Message(nil), req.Messages...)
		requests = append(requests, copied)
		return &types.ChatResponse{}, nil
	}}
	a := New(provider)
	a.MaxSteps = 100 // the bound must stop it long before the step budget would
	dir := t.TempDir()
	a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)

	result, err := a.RunWithOutcome(context.Background(), "go", nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Stop != types.RunStopEmpty {
		t.Fatalf("stop = %q, want empty_response", result.Stop)
	}
	if result.Reason == nil || *result.Reason != types.RunStopEmpty {
		t.Fatalf("reason = %v, want empty_response", result.Reason)
	}
	if result.Steps != 2 {
		t.Fatalf("steps = %d, want the two calls the bound paid for", result.Steps)
	}
	if len(requests) != 2 {
		t.Fatalf("provider calls = %d, want 2 (one retry then the bound), not the step budget", len(requests))
	}
	if requests[0].EmptyRetries != 0 || requests[1].EmptyRetries != 1 {
		t.Fatalf("EmptyRetries = %d, %d; want 0 then 1", requests[0].EmptyRetries, requests[1].EmptyRetries)
	}
	last := requests[1].Messages[len(requests[1].Messages)-1]
	if last.Role != types.RoleUser || !strings.Contains(last.Content, "spent the whole completion budget") {
		t.Fatalf("the retry message = %+v, want a directive telling the model what happened", last)
	}
	if len(requests[1].Messages) <= len(requests[0].Messages) {
		t.Fatal("the second request was identical to the first")
	}
	for _, message := range requests[1].Messages {
		if strings.Contains(message.Content, "model produced no output") {
			t.Fatalf("the old assistant placeholder is still in the request: %q", message.Content)
		}
	}

	runs, err := ListRuns(dir, 0)
	if err != nil || len(runs) != 1 {
		t.Fatalf("ListRuns = %v, %v", runs, err)
	}
	if runs[0].EmptyCalls == nil || *runs[0].EmptyCalls != 2 {
		t.Fatalf("run.end empty_calls = %v, want 2", runs[0].EmptyCalls)
	}
	if runs[0].Reason == nil || *runs[0].Reason != types.RunStopEmpty {
		t.Fatalf("run.end reason = %v, want empty_response", runs[0].Reason)
	}
}

// TestAnEmptyResponseRetryCanRecover: a retry that is not empty resets the
// consecutive count; the run can still finish normally, and the count of what
// was paid for stays on the record.
func TestAnEmptyResponseRetryCanRecover(t *testing.T) {
	var requests []types.ChatRequest
	calls := 0
	provider := &MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		calls++
		copied := req
		copied.Messages = append([]types.Message(nil), req.Messages...)
		requests = append(requests, copied)
		switch calls {
		case 1:
			return &types.ChatResponse{}, nil
		case 2:
			return &types.ChatResponse{ToolCalls: []types.ToolCall{{ID: "c1", Name: "noop", Arguments: `{}`}}}, nil
		default:
			return &types.ChatResponse{Content: "done"}, nil
		}
	}}
	a := New(provider)
	a.MaxSteps = 100
	a.AddTool(mockTool("noop", "ok"))
	dir := t.TempDir()
	a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)

	result, err := a.RunWithOutcome(context.Background(), "go", nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Stop != types.RunStopFinal || result.Answer != "done" {
		t.Fatalf("result = %+v, want a recovered final answer", result)
	}
	if calls != 3 {
		t.Fatalf("provider calls = %d, want empty, tool call, answer", calls)
	}
	if requests[1].EmptyRetries != 1 || requests[2].EmptyRetries != 0 {
		t.Fatalf("EmptyRetries = %d then %d, want 1 then reset to 0", requests[1].EmptyRetries, requests[2].EmptyRetries)
	}
	runs, err := ListRuns(dir, 0)
	if err != nil || len(runs) != 1 {
		t.Fatalf("ListRuns = %v, %v", runs, err)
	}
	if runs[0].EmptyCalls == nil || *runs[0].EmptyCalls != 1 {
		t.Fatalf("run.end empty_calls = %v, want 1", runs[0].EmptyCalls)
	}
	if runs[0].Stop != types.RunStopFinal {
		t.Fatalf("stop = %q, want final", runs[0].Stop)
	}
}

// TestZeroEmptyCallsIsARecordedFact: a normal run records 0, not an absent
// field — the presence that tells a reader it is a measurement rather than an
// old record.
func TestZeroEmptyCallsIsARecordedFact(t *testing.T) {
	a := New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
		return &types.ChatResponse{Content: "done"}, nil
	}})
	dir := t.TempDir()
	a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)
	if _, err := a.RunWithOutcome(context.Background(), "go", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	_, events := onlyRun(t, dir)
	end := ofType(events, TrajectoryRunEnd)[0]
	if value, ok := end["empty_calls"].(float64); !ok || value != 0 {
		t.Fatalf("run.end empty_calls = %v, want a recorded 0", end["empty_calls"])
	}
}

// TestEmptySummaryCallCountsAsAnEmptyCall: the count is derived from the same
// llm.call outcome the record uses, so the forced summary call that comes back
// empty is not silently excluded.
func TestEmptySummaryCallCountsAsAnEmptyCall(t *testing.T) {
	calls := 0
	provider := &MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
		calls++
		if calls == 1 {
			return &types.ChatResponse{ToolCalls: []types.ToolCall{{ID: "c1", Name: "noop", Arguments: `{}`}}}, nil
		}
		return &types.ChatResponse{}, nil
	}}
	a := New(provider)
	a.MaxSteps = 1
	a.AddTool(mockTool("noop", "ok"))
	dir := t.TempDir()
	a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)
	result, err := a.RunWithOutcome(context.Background(), "go", nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Stop != types.RunStopStepLimit {
		t.Fatalf("stop = %q, want step_limit", result.Stop)
	}
	runs, err := ListRuns(dir, 0)
	if err != nil || len(runs) != 1 {
		t.Fatalf("ListRuns = %v, %v", runs, err)
	}
	if runs[0].EmptyCalls == nil || *runs[0].EmptyCalls != 1 {
		t.Fatalf("empty_calls = %v, want the empty summary call counted", runs[0].EmptyCalls)
	}
}
