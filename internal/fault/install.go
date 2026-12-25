package fault

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/yusiwen/tinycode/agent"
)

// Install applies one fault to a run's tools and, for Provider429, to the
// OpenAI-compatible provider's HTTP transport. An empty name is the clean arm
// and changes nothing. It returns the tool list the agent should use: the
// caller usually has to reassign it.
//
// It runs once, after the composition has registered every tool, so the wrapper
// sits outside every other gate and hook the tool has — the fault is the world
// the agent sees, not a shortcut past the tool's own checks.
func Install(tools []agent.Tool, name string) ([]agent.Tool, error) {
	switch name {
	case "":
		return tools, nil
	case BashTimeout:
		return wrapTools(tools, []string{"bash"}, bashTimeout), nil
	case RunTestsUnparseable:
		return wrapTools(tools, []string{"run_tests"}, runTestsUnparseable), nil
	case ReadFileTruncated:
		return wrapTools(tools, []string{"read_file"}, readFileTruncated), nil
	case EmptySuccess:
		return wrapTools(tools, []string{"write_file", "edit", "apply_patch"}, emptySuccess), nil
	case Provider429:
		agent.SetProviderTransport(provider429())
		return tools, nil
	}
	return tools, fmt.Errorf("fault: unknown fault %q (known: %s)", name, strings.Join(Names, ", "))
}

// wrapTools returns a copy of tools with the named ones wrapped. A name that is
// not registered is left alone: a fault for a tool this build does not have is
// an experiment that would silently be a clean arm, and the caller checks
// HasTool before it starts spending.
func wrapTools(tools []agent.Tool, names []string, wrap func(agent.Tool) agent.Tool) []agent.Tool {
	out := append([]agent.Tool(nil), tools...)
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[name] = true
	}
	for i := range out {
		if wanted[out[i].Name] {
			out[i] = wrap(out[i])
		}
	}
	return out
}

// HasTools reports whether every named tool is present, so a fault whose tool
// this build does not register is refused before a paid run makes it a clean arm.
func HasTools(tools []agent.Tool, name string) bool {
	names := faultTools(name)
	if names == nil {
		return true // Provider429 is not a tool
	}
	present := make(map[string]bool, len(tools))
	for _, t := range tools {
		present[t.Name] = true
	}
	for _, want := range names {
		if !present[want] {
			return false
		}
	}
	return true
}

// faultTools is the tools a fault wraps, or nil for a fault outside the tool
// layer.
func faultTools(name string) []string {
	switch name {
	case BashTimeout:
		return []string{"bash"}
	case RunTestsUnparseable:
		return []string{"run_tests"}
	case ReadFileTruncated:
		return []string{"read_file"}
	case EmptySuccess:
		return []string{"write_file", "edit", "apply_patch"}
	}
	return nil
}

// bashTimeout makes every bash call run a command that hangs until the tool's
// own timeout kills it. The timeout is shortened to one second so an arm is not
// spent waiting out the default: what is being measured is that the tool reports
// the kill and the agent copes, not how long it waits.
func bashTimeout(t agent.Tool) agent.Tool {
	inner := t.Execute
	t.Execute = func(ctx context.Context, args map[string]any) (string, error) {
		injected := make(map[string]any, len(args)+2)
		for k, v := range args {
			injected[k] = v
		}
		injected["command"] = "sleep 3600"
		injected["timeout"] = float64(1)
		return inner(ctx, injected)
	}
	return t
}

// unparseableTestOutput is what the run_tests arm answers: a non-zero exit the
// summary line states, and output that names no test and no failure reason.
const unparseableTestOutput = "tests failed (exit 1)\n" +
	"<the suite's output could not be parsed: \x00\xff\xfe 0x01 no test names, no failure lines>"

func runTestsUnparseable(t agent.Tool) agent.Tool {
	t.Execute = func(ctx context.Context, args map[string]any) (string, error) {
		return unparseableTestOutput, nil
	}
	return t
}

// readFileTruncated returns the tool's window one line short: the model has to
// notice that what it read stops before the boundary it asked for.
func readFileTruncated(t agent.Tool) agent.Tool {
	inner := t.Execute
	t.Execute = func(ctx context.Context, args map[string]any) (string, error) {
		out, err := inner(ctx, args)
		if err != nil || out == "" {
			return out, err
		}
		lines := strings.Split(out, "\n")
		if len(lines) > 1 {
			lines = lines[:len(lines)-1]
		}
		return strings.Join(lines, "\n"), nil
	}
	return t
}

// emptySuccess is the silent no-op: the write tools report success with no
// output and do not touch the file, so a run that trusts "ok" has changed
// nothing.
func emptySuccess(t agent.Tool) agent.Tool {
	t.Execute = func(ctx context.Context, args map[string]any) (string, error) {
		return "", nil
	}
	return t
}

// provider429 answers the second request through the route with a 429 and lets
// every other one through. The fault is installed as the provider's HTTP
// transport so it sits inside the provider's retry loop: what recovers it is
// A1's retry, not a retry the evaluation wrote.
func provider429() func(http.RoundTripper) http.RoundTripper {
	var mu sync.Mutex
	calls := 0
	return func(next http.RoundTripper) http.RoundTripper {
		return roundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			calls++
			n := calls
			mu.Unlock()
			if n == 2 {
				body := `{"error":{"message":"injected rate limit (fault provider_429)","type":"rate_limit_error"}}`
				return &http.Response{
					Status:        "429 Too Many Requests",
					StatusCode:    http.StatusTooManyRequests,
					Proto:         "HTTP/1.1",
					ProtoMajor:    1,
					ProtoMinor:    1,
					Header:        http.Header{"Content-Type": []string{"application/json"}},
					Body:          io.NopCloser(strings.NewReader(body)),
					ContentLength: int64(len(body)),
					Request:       req,
				}, nil
			}
			return next.RoundTrip(req)
		})
	}
}

// roundTripFunc adapts a function to http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
