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

// TestOpenAICapResolutionAndEmptyLadder: a cap left unset reaches the provider
// as unset, the route default then the 4096 fallback wins, and EmptyRetries
// raises the cap on the route's own ceiling. The report carries the cap the
// request actually sent, not the one the agent asked for.
func TestOpenAICapResolutionAndEmptyLadder(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()

	p := NewOpenAIProvider("sk-test", srv.URL, "m")
	msgs := []types.Message{{Role: types.RoleUser, Content: "hi"}}

	resp, err := p.Chat(context.Background(), types.ChatRequest{Messages: msgs})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotBody["max_tokens"] != float64(4096) {
		t.Fatalf("unset max_tokens = %v, want the 4096 fallback", gotBody["max_tokens"])
	}
	if resp.Sent == nil || resp.Sent.MaxTokens == nil || *resp.Sent.MaxTokens != 4096 {
		t.Fatalf("sent = %+v, want max_tokens 4096", resp.Sent)
	}

	p.SetGenerationSettings(GenerationSettings{MaxTokens: 2000, MaxTokensCeiling: 3000})
	resp, err = p.Chat(context.Background(), types.ChatRequest{Messages: msgs})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotBody["max_tokens"] != float64(2000) || *resp.Sent.MaxTokens != 2000 {
		t.Fatalf("route default = %v / sent %v, want 2000", gotBody["max_tokens"], resp.Sent.MaxTokens)
	}

	resp, err = p.Chat(context.Background(), types.ChatRequest{Messages: msgs, MaxTokens: 500})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotBody["max_tokens"] != float64(500) || *resp.Sent.MaxTokens != 500 {
		t.Fatalf("request override = %v / sent %v, want 500", gotBody["max_tokens"], resp.Sent.MaxTokens)
	}

	resp, err = p.Chat(context.Background(), types.ChatRequest{Messages: msgs, EmptyRetries: 1})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotBody["max_tokens"] != float64(3000) || *resp.Sent.MaxTokens != 3000 {
		t.Fatalf("retry 1 cap = %v / sent %v, want the 3000 ceiling", gotBody["max_tokens"], resp.Sent.MaxTokens)
	}
}
