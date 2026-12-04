package agent

import (
	"testing"

	"github.com/yusiwen/tinycode/types"
)

// TestHistoryFromSessionKeepsTheDialogue pins what a resumed run sends as
// context: the dialogue and nothing else. The interface renders command output
// as a system entry in the transcript, and a model that read one back would be
// answering a message nobody sent it.
func TestHistoryFromSessionKeepsTheDialogue(t *testing.T) {
	image := types.Image{MediaType: "image/png", Data: []byte("x"), Name: "shot.png"}
	messages := []types.Message{
		{Role: types.RoleSystem, Content: "Unknown command"},
		{Role: types.RoleUser, Content: "question", Pinned: true},
		{Role: types.RoleAssistant, Content: "answer", ReasoningContent: "thinking"},
		{Role: types.RoleUser, Content: "   "},
		{Role: types.RoleUser, Content: "", Images: []types.Image{image}},
	}

	history := HistoryFromSession(messages)
	if len(history) != 3 {
		t.Fatalf("history = %d messages, want 3 (pinned question, answer, image)", len(history))
	}
	if history[0].Content != "question" || !history[0].Pinned {
		t.Fatalf("first message = %+v, want the pinned question", history[0])
	}
	if history[1].Content != "answer" || history[1].ReasoningContent != "" {
		t.Fatalf("second message = %+v, want the answer without reasoning", history[1])
	}
	if len(history[2].Images) != 1 || history[2].Images[0].Name != "shot.png" {
		t.Fatalf("third message = %+v, want the image carried", history[2])
	}
}
