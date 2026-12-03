package agent

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yusiwen/tinycode/types"
)

// TestRunEventsCarryToolIdentityAndOutcome is the seam issue #406 exists for: a
// consumer must be able to tell which call a result belongs to, how it ended,
// and how much text the model received. The string callbacks stay in place for
// the TUI, and the same run pins that they still fire exactly once per call.
func TestRunEventsCarryToolIdentityAndOutcome(t *testing.T) {
	denied := types.Refusal{
		Subject: `path "/etc/passwd"`,
		Reason:  "outside the writable roots",
		Ask:     types.AskInteractive,
	}.Message()

	llm := NewMockLLM([]MockStep{
		{
			ToolCalls: []types.ToolCall{
				{ID: "call_ok", Name: "ok_tool", Arguments: `{"x":"1"}`},
				{ID: "call_denied", Name: "denied_tool", Arguments: "{}"},
			},
		},
		{Content: "done"},
	})
	ag := MockAgent(llm, nil)
	ag.AddTool(mockTool("ok_tool", "fine result"))
	ag.AddTool(mockTool("denied_tool", denied))

	var mu sync.Mutex
	var events []types.RunEvent
	var calls, results, boundaries atomic.Int64
	ag.StreamCallbacks = &types.StreamCallbacks{
		OnToolCall:   func(string, string) { calls.Add(1) },
		OnToolResult: func(string) { results.Add(1) },
		OnStepDone:   func() { boundaries.Add(1) },
		OnRunEvent: func(ev types.RunEvent) {
			// Tool results arrive from the execution goroutines.
			mu.Lock()
			defer mu.Unlock()
			events = append(events, ev)
		},
	}

	if _, err := ag.Run(context.Background(), "use both tools"); err != nil {
		t.Fatalf("run: %v", err)
	}

	// The display callbacks keep their old behaviour: one call and one result
	// per tool, and one boundary after the step whose tools finished.
	if calls.Load() != 2 || results.Load() != 2 {
		t.Fatalf("string callbacks fired %d calls / %d results, want 2 / 2", calls.Load(), results.Load())
	}
	if boundaries.Load() != 1 {
		t.Fatalf("step boundaries fired %d times, want 1", boundaries.Load())
	}

	called := map[string]types.RunEvent{}
	resultByCall := map[string]types.RunEvent{}
	var boundarySteps []int
	for _, ev := range events {
		switch ev.Type {
		case types.RunEventToolCall:
			if _, ok := called[ev.CallID]; ok {
				t.Fatalf("call %q was announced twice", ev.CallID)
			}
			called[ev.CallID] = ev
		case types.RunEventToolResult:
			if _, ok := called[ev.CallID]; !ok {
				t.Fatalf("result for %q arrived before its call was announced", ev.CallID)
			}
			if _, ok := resultByCall[ev.CallID]; ok {
				t.Fatalf("result for %q was emitted twice", ev.CallID)
			}
			resultByCall[ev.CallID] = ev
		case types.RunEventStepDone:
			boundarySteps = append(boundarySteps, ev.Step)
		default:
			t.Fatalf("unknown event type %q", ev.Type)
		}
	}

	if len(called) != 2 || len(resultByCall) != 2 {
		t.Fatalf("got %d calls and %d results, want 2 and 2", len(called), len(resultByCall))
	}

	okCall, okResult := called["call_ok"], resultByCall["call_ok"]
	if okCall.Name != "ok_tool" || okCall.Step != 0 || okCall.Index != 0 {
		t.Fatalf("ok call event = %+v, want ok_tool at step 0 index 0", okCall)
	}
	if okResult.Status != types.RunStatusOK || okResult.Bytes != len("fine result") || okResult.Step != 0 || okResult.Index != 0 {
		t.Fatalf("ok result event = %+v, want status ok and %d bytes", okResult, len("fine result"))
	}

	deniedCall, deniedResult := called["call_denied"], resultByCall["call_denied"]
	if deniedCall.Name != "denied_tool" || deniedCall.Step != 0 || deniedCall.Index != 1 {
		t.Fatalf("denied call event = %+v, want denied_tool at step 0 index 1", deniedCall)
	}
	if deniedResult.Status != types.RunStatusDenied || deniedResult.Bytes != len(denied) || deniedResult.Step != 0 || deniedResult.Index != 1 {
		t.Fatalf("denied result event = %+v, want status denied and %d bytes", deniedResult, len(denied))
	}

	if len(boundarySteps) != 1 || boundarySteps[0] != 0 {
		t.Fatalf("step.done events = %v, want [0]", boundarySteps)
	}
}

// TestWireToolStatusMapping pins the one place the trajectory's finer vocabulary
// becomes the client's coarser one (issue #406).
func TestWireToolStatusMapping(t *testing.T) {
	cases := []struct {
		name   string
		result string
		want   string
	}{
		{"plain result", "fine", types.RunStatusOK},
		{"error prefix", "error: boom", types.RunStatusError},
		{"loop marker", "[LOOP] the same call repeated\n", types.RunStatusError},
		{"interactive refusal", types.Refusal{Ask: types.AskInteractive}.Message(), types.RunStatusDenied},
		{"policy refusal", types.Refusal{Ask: types.AskPolicy}.Message(), types.RunStatusDenied},
		{"capability refusal", types.Refusal{Ask: types.AskCapability}.Message(), types.RunStatusDenied},
		{"unknown tool", "unknown tool: nope", types.RunStatusError},
	}
	for _, tc := range cases {
		if got := WireToolStatus(tc.result); got != tc.want {
			t.Errorf("%s: WireToolStatus(%q) = %q, want %q", tc.name, tc.result, got, tc.want)
		}
	}
}
