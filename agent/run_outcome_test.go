package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/yusiwen/tinycode/types"
)

// TestRunOutcomeNamesHowTheRunEnded is the point of #407: a caller that has to
// report a run — a service writing run.end — gets the stop reason instead of
// having to guess it from a nil error. The four endings are the ones the loop
// can produce without a cancellation, and each one is also compared with the
// trajectory the run recorded, so the two vocabularies stay one.
func TestRunOutcomeNamesHowTheRunEnded(t *testing.T) {
	usage := types.Usage{PromptTokens: 50, CompletionTokens: 50, TotalTokens: 100}
	refusal := types.Refusal{
		Subject: `command "rm -rf /"`,
		Reason:  "the rule forbids it",
		Ask:     types.AskPolicy,
	}.Message()
	oneCall := func(name, result string) []types.ToolCall {
		return []types.ToolCall{{ID: "call_1", Name: name, Arguments: `{}`}}
	}

	cases := []struct {
		name  string
		agent func() *Agent
		want  string
		steps int
		body  string
	}{
		{
			name: "final answer",
			agent: func() *Agent {
				return New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
					return &types.ChatResponse{Content: "the answer"}, nil
				}})
			},
			want: types.RunStopFinal, steps: 1, body: "the answer",
		},
		{
			name: "run budget",
			agent: func() *Agent {
				calls := 0
				a := New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
					calls++
					if calls == 1 {
						return &types.ChatResponse{ToolCalls: oneCall("noop", "ok"), Usage: &usage}, nil
					}
					return &types.ChatResponse{Content: "never reached", Usage: &usage}, nil
				}})
				a.BudgetTokensPerRun = 1
				a.AddTool(mockTool("noop", "ok"))
				return a
			},
			want: types.RunStopBudget, steps: 1, body: "run token budget",
		},
		{
			name: "step limit",
			agent: func() *Agent {
				calls := 0
				a := New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
					calls++
					if calls == 1 {
						return &types.ChatResponse{ToolCalls: oneCall("noop", "ok")}, nil
					}
					return &types.ChatResponse{Content: "the forced summary"}, nil
				}})
				a.MaxSteps = 1
				a.AddTool(mockTool("noop", "ok"))
				return a
			},
			want: types.RunStopStepLimit, steps: 1, body: "the forced summary",
		},
		{
			name: "terminal refusal",
			agent: func() *Agent {
				calls := 0
				a := New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
					calls++
					if calls == 1 {
						return &types.ChatResponse{ToolCalls: oneCall("blocked_tool", refusal)}, nil
					}
					return &types.ChatResponse{Content: "never reached"}, nil
				}})
				a.AddTool(mockTool("blocked_tool", refusal))
				return a
			},
			want: types.RunStopBlocked, steps: 1, body: refusal,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			a := tc.agent()
			a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)

			out, err := a.RunWithOutcome(context.Background(), "go", nil)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if out.Stop != tc.want {
				t.Fatalf("stop = %q, want %q", out.Stop, tc.want)
			}
			if out.Steps != tc.steps {
				t.Fatalf("steps = %d, want %d", out.Steps, tc.steps)
			}
			if tc.want == types.RunStopFinal {
				if out.Reason != nil {
					t.Fatalf("reason = %q on a final stop, want nil", *out.Reason)
				}
			} else if out.Reason == nil || *out.Reason != tc.want {
				t.Fatalf("reason = %v, want %q (a stop that is its own cause)", out.Reason, tc.want)
			}
			if !strings.Contains(out.Answer, tc.body) {
				t.Fatalf("answer = %q, want it to contain %q", out.Answer, tc.body)
			}

			// The record and the result must agree: one vocabulary, not two.
			_, events := onlyRun(t, dir)
			ends := ofType(events, TrajectoryRunEnd)
			if len(ends) != 1 {
				t.Fatalf("run.end events = %d, want 1", len(ends))
			}
			if ends[0]["stop"] != out.Stop {
				t.Fatalf("trajectory stop = %v, result stop = %q", ends[0]["stop"], out.Stop)
			}
			if got := number(t, ends[0], "steps"); int(got) != out.Steps {
				t.Fatalf("trajectory steps = %v, result steps = %d", got, out.Steps)
			}
			if tc.want != types.RunStopFinal && ends[0]["reason"] != tc.want {
				t.Fatalf("trajectory reason = %v, want %q", ends[0]["reason"], tc.want)
			}
		})
	}
}

// TestRunOutcomeReportsCancellation pins the half a returned error cannot say on
// its own: a run stopped by its caller ended cancelled, not error.
func TestRunOutcomeReportsCancellation(t *testing.T) {
	started := make(chan struct{})
	var once sync.Once
	provider := &MockProvider{ChatFunc: func(ctx context.Context, _ types.ChatRequest) (*types.ChatResponse, error) {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	dir := t.TempDir()
	a := New(provider)
	a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)

	ctx, cancel := context.WithCancel(context.Background())
	type outcome struct {
		result RunResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := a.RunWithOutcome(ctx, "go", nil)
		done <- outcome{result: result, err: err}
	}()

	<-started
	cancel()
	got := <-done

	if got.err == nil {
		t.Fatal("a cancelled run returned no error")
	}
	if !errors.Is(got.err, context.Canceled) {
		t.Fatalf("error = %v, want it to wrap context.Canceled", got.err)
	}
	if got.result.Stop != types.RunStopCancelled {
		t.Fatalf("stop = %q, want %q", got.result.Stop, types.RunStopCancelled)
	}
	if got.result.Reason == nil || *got.result.Reason != "ctx_cancelled" {
		t.Fatalf("reason = %v, want ctx_cancelled", got.result.Reason)
	}

	_, events := onlyRun(t, dir)
	ends := ofType(events, TrajectoryRunEnd)
	if len(ends) != 1 {
		t.Fatalf("run.end events = %d, want 1", len(ends))
	}
	if ends[0]["stop"] != types.RunStopCancelled {
		t.Fatalf("trajectory stop = %v, want %s", ends[0]["stop"], types.RunStopCancelled)
	}
	if ends[0]["reason"] != "ctx_cancelled" {
		t.Fatalf("trajectory reason = %v, want ctx_cancelled", ends[0]["reason"])
	}
}

// TestRunStillReturnsOnlyTheAnswer keeps the old contract: every existing
// caller of Run and RunWithImages gets the answer and the error, nothing else.
func TestRunStillReturnsOnlyTheAnswer(t *testing.T) {
	a := New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
		return &types.ChatResponse{Content: "plain"}, nil
	}})
	answer, err := a.Run(context.Background(), "go")
	if err != nil || answer != "plain" {
		t.Fatalf("Run = (%q, %v), want (\"plain\", nil)", answer, err)
	}
}
