package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yusiwen/tinycode/types"
)

// TestRunReasonNamesTheErrorClass pins the closed vocabulary for an error
// stop: the three error returns in RunWithOutcome each get their own class,
// and the class is the same on the result and in run.end.
func TestRunReasonNamesTheErrorClass(t *testing.T) {
	cases := []struct {
		name  string
		agent func() *Agent
		want  string
	}{
		{
			name: "provider call",
			agent: func() *Agent {
				return New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
					return nil, errors.New("upstream exploded")
				}})
			},
			want: stopReasonProvider,
		},
		{
			name: "route resolution",
			agent: func() *Agent {
				a := New(&MockProvider{})
				a.Config = &AgentConfig{Name: "build", Route: "nowhere"}
				return a
			},
			want: stopReasonResolve,
		},
		{
			name: "step limit summary",
			agent: func() *Agent {
				calls := 0
				a := New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
					calls++
					if calls == 1 {
						return &types.ChatResponse{ToolCalls: []types.ToolCall{{ID: "c1", Name: "noop", Arguments: `{}`}}}, nil
					}
					return nil, errors.New("summary down")
				}})
				a.MaxSteps = 1
				a.AddTool(mockTool("noop", "ok"))
				return a
			},
			want: stopReasonStepLimitSummary,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			a := tc.agent()
			a.Trajectory = NewTrajectory(dir, TrajectoryCaptureMetadata)
			result, err := a.RunWithOutcome(context.Background(), "go", nil)
			if err == nil {
				t.Fatal("a stopped run returned no error")
			}
			if result.Stop != types.RunStopError {
				t.Fatalf("stop = %q, want error", result.Stop)
			}
			if result.Reason == nil || *result.Reason != tc.want {
				t.Fatalf("reason = %v, want %q", result.Reason, tc.want)
			}
			_, events := onlyRun(t, dir)
			end := ofType(events, TrajectoryRunEnd)[0]
			if end["reason"] != tc.want {
				t.Fatalf("run.end reason = %v, want %q", end["reason"], tc.want)
			}
			if _, ok := end["error"]; ok {
				t.Fatalf("metadata capture wrote the error text: %v", end["error"])
			}
		})
	}
}

// TestRunReasonFallsBackToOtherError makes the catch-all explicit rather than
// something a reader has to guess at from an empty reason.
func TestRunReasonFallsBackToOtherError(t *testing.T) {
	if got := stopReason(errors.New("nobody tagged this")); got != stopReasonOther {
		t.Fatalf("stopReason(untagged) = %q, want %q", got, stopReasonOther)
	}
	sentinel := errors.New("sentinel")
	wrapped := withStopReason(stopReasonProvider, fmt.Errorf("context: %w", sentinel))
	if !errors.Is(wrapped, sentinel) {
		t.Fatal("the reason wrapper broke errors.Is")
	}
	if got := stopReason(wrapped); got != stopReasonProvider {
		t.Fatalf("stopReason(wrapped) = %q", got)
	}
}

// TestRunErrorTextIsBoundedAndFullCaptureOnly: the class is metadata, the text
// is a payload. A metadata record must not carry it, and a full one is valid
// UTF-8 and no longer than the bound.
func TestRunErrorTextIsBoundedAndFullCaptureOnly(t *testing.T) {
	long := strings.Repeat("é", 600) // 1200 bytes: the bound cuts inside the rune if naive
	for _, capture := range []string{TrajectoryCaptureMetadata, TrajectoryCaptureFull} {
		t.Run(capture, func(t *testing.T) {
			dir := t.TempDir()
			a := New(&MockProvider{ChatFunc: func(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
				return nil, errors.New(long)
			}})
			a.Trajectory = NewTrajectory(dir, capture)
			result, err := a.RunWithOutcome(context.Background(), "go", nil)
			if err == nil {
				t.Fatal("a provider error run returned no error")
			}
			if result.Reason == nil || *result.Reason != stopReasonProvider {
				t.Fatalf("reason = %v, want provider_error", result.Reason)
			}
			_, events := onlyRun(t, dir)
			end := ofType(events, TrajectoryRunEnd)[0]
			text, ok := end["error"].(string)
			if capture == TrajectoryCaptureMetadata {
				if ok {
					t.Fatalf("metadata capture wrote error text (%d bytes)", len(text))
				}
				return
			}
			if !ok || text == "" {
				t.Fatalf("full capture has no error text: %v", end["error"])
			}
			if len(text) > runEndErrorBytes || !utf8.ValidString(text) {
				t.Fatalf("error text = %d bytes, valid utf8 = %v, want <= %d valid",
					len(text), utf8.ValidString(text), runEndErrorBytes)
			}
		})
	}
}
