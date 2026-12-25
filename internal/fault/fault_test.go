package fault

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yusiwen/tinycode/agent"
)

func namedTool(name string, execute func(context.Context, map[string]any) (string, error)) agent.Tool {
	return agent.Tool{Name: name, Execute: execute}
}

func findTool(tools []agent.Tool, name string) agent.Tool {
	for _, t := range tools {
		if t.Name == name {
			return t
		}
	}
	return agent.Tool{}
}

// TestTheFaultListIsClosedBeforeItIsUsed: every name has a description, and an
// unknown name is refused rather than silently running the clean arm.
func TestTheFaultListIsClosedBeforeItIsUsed(t *testing.T) {
	if len(Names) != 5 {
		t.Fatalf("fault list = %v, want five", Names)
	}
	for _, name := range Names {
		if !Known(name) {
			t.Errorf("%q is in Names but not Known", name)
		}
		if Description(name) == "" {
			t.Errorf("%q has no description for the report", name)
		}
	}
	if Known("invented") {
		t.Error("Known accepted a name outside the list")
	}
	if _, err := Install(nil, "invented"); err == nil {
		t.Error("Install accepted a name outside the list")
	}
	if tools, err := Install(nil, ""); err != nil || len(tools) != 0 {
		t.Errorf("the empty name should be the clean arm: %v, %v", tools, err)
	}
}

// TestEveryFaultWrapsTheToolItNames: bash, run_tests and read_file are the tools
// their faults belong to, and Install leaves every other tool untouched.
func TestEveryFaultWrapsTheToolItNames(t *testing.T) {
	for name, tool := range map[string]string{
		BashTimeout: "bash", RunTestsUnparseable: "run_tests", ReadFileTruncated: "read_file",
	} {
		other := 0
		tools := []agent.Tool{
			namedTool(tool, func(context.Context, map[string]any) (string, error) { return "inner", nil }),
			namedTool("read_file", func(context.Context, map[string]any) (string, error) { return "inner", nil }),
		}
		out, err := Install(tools, name)
		if err != nil {
			t.Fatalf("Install(%s): %v", name, err)
		}
		if !HasTools(out, name) {
			t.Errorf("HasTools(%s) = false after Install", name)
		}
		// Every tool is still present: a fault wraps one Execute, it does not
		// remove a tool from the registry.
		if len(out) != len(tools) {
			t.Errorf("Install(%s) changed the tool count", name)
		}
		for _, got := range out {
			if got.Name != tool && got.Name != "read_file" {
				other++
			}
		}
		if other != 0 {
			t.Errorf("Install(%s) added a tool", name)
		}
	}

	// write_file, edit and apply_patch are the write tools the empty-success
	// fault covers.
	writeTools := []agent.Tool{
		namedTool("write_file", func(context.Context, map[string]any) (string, error) { return "Wrote 1 byte", nil }),
		namedTool("edit", func(context.Context, map[string]any) (string, error) { return "Edited", nil }),
		namedTool("apply_patch", func(context.Context, map[string]any) (string, error) { return "Applied", nil }),
		namedTool("bash", func(context.Context, map[string]any) (string, error) { return "ok", nil }),
	}
	out, err := Install(writeTools, EmptySuccess)
	if err != nil {
		t.Fatalf("Install(empty_success): %v", err)
	}
	for _, name := range []string{"write_file", "edit", "apply_patch"} {
		got, callErr := findTool(out, name).Execute(context.Background(), map[string]any{"path": "x"})
		if callErr != nil || got != "" {
			t.Errorf("empty_success %s = %q, %v; want an empty success", name, got, callErr)
		}
	}
	if got, _ := findTool(out, "bash").Execute(context.Background(), map[string]any{}); got != "ok" {
		t.Errorf("empty_success touched bash: %q", got)
	}
}

// TestBashTimeoutRunsACommandThatHangs: the injected call asks for a command that
// will not finish and a one-second timeout, so the tool's own timeout kills it.
func TestBashTimeoutRunsACommandThatHangs(t *testing.T) {
	var seen map[string]any
	tools := []agent.Tool{namedTool("bash", func(_ context.Context, args map[string]any) (string, error) {
		seen = args
		return "killed at timeout", nil
	})}
	out, err := Install(tools, BashTimeout)
	if err != nil {
		t.Fatal(err)
	}
	got, callErr := findTool(out, "bash").Execute(context.Background(), map[string]any{"command": "ls"})
	if callErr != nil || got != "killed at timeout" {
		t.Fatalf("result = %q, %v", got, callErr)
	}
	if seen["command"] != "sleep 3600" {
		t.Errorf("command = %v, want a command that hangs", seen["command"])
	}
	if seen["timeout"] != float64(1) {
		t.Errorf("timeout = %v, want 1 second", seen["timeout"])
	}
}

// TestTheUnparseableSuiteNamesNoTest: the fault arm's model learns that the suite
// failed and nothing about which test failed.
func TestTheUnparseableSuiteNamesNoTest(t *testing.T) {
	tools := []agent.Tool{namedTool("run_tests", func(context.Context, map[string]any) (string, error) {
		return "tests passed in 1ms (go test ./...)", nil
	})}
	out, err := Install(tools, RunTestsUnparseable)
	if err != nil {
		t.Fatal(err)
	}
	got, callErr := findTool(out, "run_tests").Execute(context.Background(), map[string]any{})
	if callErr != nil {
		t.Fatal(callErr)
	}
	if !strings.Contains(got, "tests failed (exit 1)") {
		t.Errorf("the summary does not say failed: %q", got)
	}
	if !strings.Contains(got, "could not be parsed") {
		t.Errorf("the output does not say it is unparseable: %q", got)
	}
	if strings.Contains(got, "ok") || strings.Contains(got, "PASS") {
		t.Errorf("the unparseable output looks like a readable result: %q", got)
	}
}

// TestReadFileOneLineShort: the last line of the window is gone, which is what
// the model has to notice.
func TestReadFileOneLineShort(t *testing.T) {
	tools := []agent.Tool{namedTool("read_file", func(context.Context, map[string]any) (string, error) {
		return "1| a\n2| b\n3| c", nil
	})}
	out, err := Install(tools, ReadFileTruncated)
	if err != nil {
		t.Fatal(err)
	}
	got, callErr := findTool(out, "read_file").Execute(context.Background(), map[string]any{})
	if callErr != nil {
		t.Fatal(callErr)
	}
	if got != "1| a\n2| b" {
		t.Errorf("result = %q, want the window one line short", got)
	}
}

// TestProvider429AnswersTheSecondRequestOnce: the first request passes, the
// second gets a 429 (inside the provider's retry loop), the third passes again.
func TestProvider429AnswersTheSecondRequestOnce(t *testing.T) {
	var calls int
	next := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
	})
	transport := provider429()(next)
	status := func() int {
		resp, err := transport.RoundTrip(&http.Request{})
		if err != nil {
			t.Fatalf("round trip: %v", err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if got := status(); got != 200 {
		t.Errorf("first request = %d, want 200", got)
	}
	if got := status(); got != http.StatusTooManyRequests {
		t.Errorf("second request = %d, want 429", got)
	}
	if got := status(); got != 200 {
		t.Errorf("third request = %d, want 200 (the fault is one-shot)", got)
	}
	if calls != 2 {
		t.Errorf("the next transport saw %d calls, want 2 (the 429 is answered by the fault)", calls)
	}
}
