package agent

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yusiwen/tinycode/types"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestTheProviderFaultIsSeenByTheRetryLoop is the seam roadmap F7 relies on: a
// fault installed as the OpenAI-compatible provider's transport sits inside the
// provider's retry loop, so the retry that recovers from the injected 429 is
// A1's own.
func TestTheProviderFaultIsSeenByTheRetryLoop(t *testing.T) {
	oldBase, oldJitter := retryBaseDelay, retryJitter
	retryBaseDelay = time.Millisecond
	retryJitter = func() float64 { return 0 }
	t.Cleanup(func() { retryBaseDelay, retryJitter = oldBase, oldJitter })

	var served atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served.Add(1)
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()

	var calls int
	var mu sync.Mutex
	SetProviderTransport(func(next http.RoundTripper) http.RoundTripper {
		return roundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			calls++
			n := calls
			mu.Unlock()
			if n == 2 {
				return &http.Response{
					StatusCode: http.StatusTooManyRequests,
					Body:       io.NopCloser(io.MultiReader()),
					Header:     http.Header{},
					Request:    req,
				}, nil
			}
			return next.RoundTrip(req)
		})
	})
	defer SetProviderTransport(nil)

	p := NewOpenAIProvider("sk-test", srv.URL, "deepseek-flash")
	req := types.ChatRequest{Messages: []types.Message{{Role: types.RoleUser, Content: "hi"}}}
	for i := 0; i < 2; i++ {
		if _, err := p.Chat(context.Background(), req); err != nil {
			t.Fatalf("chat %d: %v", i+1, err)
		}
	}
	if got := served.Load(); got != 2 {
		t.Errorf("server saw %d requests, want 2 (the 429 was answered by the transport and retried)", got)
	}
	if calls != 3 {
		t.Errorf("transport saw %d requests, want 3 (one first turn, one injected 429, one retry)", calls)
	}
}
