package agent

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yusiwen/tinycode/types"
)

// probeTool is the tool a steering test calls: it stands in for any work that
// ends a step, so the next provider request is a step boundary the loop reaches
// with tool results already in the message list.
func probeTool() Tool {
	return Tool{
		Name:        "probe",
		Description: "a tool that ends a step",
		Parameters:  map[string]any{"type": "object"},
		Execute: func(context.Context, map[string]any) (string, error) {
			return "probe result", nil
		},
	}
}

// TestSteeringReachesTheNextRequestAfterToolResults is the seam the issue asks
// for: a message submitted mid-run is a user message in the provider's next
// request, in arrival order, after the tool results of the step it interrupted.
func TestSteeringReachesTheNextRequestAfterToolResults(t *testing.T) {
	firstCall := make(chan struct{})
	release := make(chan struct{})
	requests := make(chan types.ChatRequest, 4)
	var calls int32
	provider := &MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		n := atomic.AddInt32(&calls, 1)
		requests <- req
		if n == 1 {
			close(firstCall)
			<-release
			return &types.ChatResponse{ToolCalls: []types.ToolCall{
				{ID: "call-1", Name: "probe", Arguments: "{}"},
			}}, nil
		}
		return &types.ChatResponse{Content: "final answer"}, nil
	}}
	a := New(provider)
	a.AddTool(probeTool())

	type runDone struct {
		result RunResult
		err    error
	}
	done := make(chan runDone, 1)
	go func() {
		res, err := a.RunWithOutcome(context.Background(), "start", nil)
		done <- runDone{result: res, err: err}
	}()
	select {
	case <-firstCall:
	case <-time.After(3 * time.Second):
		t.Fatal("the run never reached the provider")
	}

	if !a.Steer("first steer") {
		t.Fatal("a steer during a run was refused")
	}
	if !a.Steer("second steer") {
		t.Fatal("a second steer during a run was refused")
	}
	close(release)
	finished := <-done
	if finished.err != nil {
		t.Fatalf("Run: %v", finished.err)
	}
	if finished.result.Undelivered != 0 {
		t.Errorf("a delivered steer was reported as undelivered: %d", finished.result.Undelivered)
	}

	<-requests // the request the steers interrupted
	second := <-requests
	if got := len(second.Messages); got < 4 {
		t.Fatalf("the second request carries %d messages, want at least 4", got)
	}
	tail := second.Messages[len(second.Messages)-4:]
	if tail[0].Role != types.RoleAssistant || len(tail[0].ToolCalls) != 1 {
		t.Fatalf("the message before the tool result is %+v, want the assistant's tool call", tail[0])
	}
	if tail[1].Role != types.RoleTool || tail[1].Content != "probe result" {
		t.Fatalf("the tool result is %+v, want the probe's result", tail[1])
	}
	if tail[2].Role != types.RoleUser || tail[2].Content != "first steer" {
		t.Errorf("first steered message = %+v, want user %q", tail[2], "first steer")
	}
	if tail[3].Role != types.RoleUser || tail[3].Content != "second steer" {
		t.Errorf("second steered message = %+v, want user %q", tail[3], "second steer")
	}
}

// TestSteeringIsRefusedWithNoRunToReceiveIt: a steer with nothing to steer is
// refused, not queued for a later run, so a caller keeps the text.
func TestSteeringIsRefusedWithNoRunToReceiveIt(t *testing.T) {
	a := New(&MockProvider{})
	if a.Steer("before a run") {
		t.Error("a steer before any run was accepted")
	}
	if a.Steer("   \n\t") {
		t.Error("blank text was accepted as a steer")
	}
	if _, err := a.Run(context.Background(), "work"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if a.Steer("after the run") {
		t.Error("a steer after the run returned was accepted")
	}
	if len(a.History) != 2 {
		t.Errorf("History has %d messages after the refused steers, want 2", len(a.History))
	}
}

// TestASteerThatMissedTheLastStepIsKeptForTheNextTurn: a message that arrives
// after the last provider call cannot reach this run's model, so the run keeps
// it in History and the next run reads it before its own prompt rather than
// losing what the user typed.
func TestASteerThatMissedTheLastStepIsKeptForTheNextTurn(t *testing.T) {
	var a *Agent
	var captured types.ChatRequest
	first := true
	provider := &MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		if first {
			first = false
			if !a.Steer("arrived too late") {
				t.Error("a steer inside the last provider call was refused")
			}
			return &types.ChatResponse{Content: "first answer"}, nil
		}
		captured = req
		return &types.ChatResponse{Content: "second answer"}, nil
	}}
	a = New(provider)
	res, err := a.RunWithOutcome(context.Background(), "first", nil)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	if res.Undelivered != 1 {
		t.Errorf("Undelivered = %d, want 1 for the steer that missed the last call", res.Undelivered)
	}
	if len(a.History) != 3 {
		t.Fatalf("History has %d messages, want prompt, answer and the late steer", len(a.History))
	}
	if last := a.History[2]; last.Role != types.RoleUser || last.Content != "arrived too late" {
		t.Errorf("the late steer was not kept: %+v", last)
	}

	if _, err := a.Run(context.Background(), "second"); err != nil {
		t.Fatalf("second run: %v", err)
	}
	var late, prompt int = -1, -1
	for i, msg := range captured.Messages {
		if msg.Role != types.RoleUser {
			continue
		}
		switch msg.Content {
		case "arrived too late":
			late = i
		case "second":
			prompt = i
		}
	}
	if late < 0 || prompt < 0 {
		t.Fatalf("the second request is missing the late steer or the prompt: %+v", captured.Messages)
	}
	if late >= prompt {
		t.Errorf("the late steer is at %d, the new prompt at %d; the steer belongs before it", late, prompt)
	}
}

// TestASteeredGoalRoundKeepsItsAttribution: steering is user input inside a
// round, not a new run. The round keeps its counter and its trajectory says the
// driver started it.
func TestASteeredGoalRoundKeepsItsAttribution(t *testing.T) {
	dir := t.TempDir()
	firstCall := make(chan struct{})
	release := make(chan struct{})
	requests := make(chan types.ChatRequest, 4)
	var calls int32
	provider := &MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		n := atomic.AddInt32(&calls, 1)
		requests <- req
		if n == 1 {
			close(firstCall)
			<-release
			return &types.ChatResponse{ToolCalls: []types.ToolCall{
				{ID: "call-1", Name: "probe", Arguments: "{}"},
			}}, nil
		}
		return &types.ChatResponse{Content: "round done"}, nil
	}}
	a := New(provider)
	a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)
	a.AddTool(probeTool())
	ctx := types.WithGoalRound(context.Background(), types.GoalRunInfo{
		GoalID: "goal-7", Round: 3, Source: types.GoalSourceDriver,
	})

	done := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, "keep working")
		done <- err
	}()
	select {
	case <-firstCall:
	case <-time.After(3 * time.Second):
		t.Fatal("the round never reached the provider")
	}
	if !a.Steer("try the other approach") {
		t.Fatal("a steer inside a goal round was refused")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}

	<-requests
	second := <-requests
	found := false
	for _, msg := range second.Messages {
		if msg.Role == types.RoleUser && msg.Content == "try the other approach" {
			found = true
		}
	}
	if !found {
		t.Error("the steered message did not reach the round's next request")
	}

	_, events := onlyRun(t, dir)
	goal, ok := events[0]["goal"].(map[string]any)
	if !ok {
		t.Fatalf("the steered round's run.start carries no goal: %v", events[0])
	}
	if goal["goal_id"] != "goal-7" {
		t.Errorf("goal_id = %v, want goal-7", goal["goal_id"])
	}
	if got := number(t, goal, "round"); got != 3 {
		t.Errorf("round = %v, want 3", got)
	}
	if goal["source"] != types.GoalSourceDriver {
		t.Errorf("source = %v, want driver", goal["source"])
	}
}
