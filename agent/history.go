package agent

import (
	"strings"

	"github.com/yusiwen/tinycode/types"
)

// HistoryFromSession turns a persisted transcript back into the multi-turn
// history the agent loop sends as context. The TUI adopts a branch with it, and
// a headless run resumes a session with it, so a resumed conversation reads the
// same whichever front end started it.
//
// Only user and assistant turns are restored. A "system" entry in the session
// is command output the interface rendered ("Unknown command", "Switched
// theme", …), not dialogue, and feeding it to the model would invent a
// conversation that never happened. Reasoning is dropped on purpose: the
// provider resends reasoning_content verbatim, and a thinking block from an
// earlier turn is not input the model should read back.
func HistoryFromSession(messages []types.Message) []types.Message {
	history := make([]types.Message, 0, len(messages))
	for _, m := range messages {
		if m.Role != types.RoleUser && m.Role != types.RoleAssistant {
			continue
		}
		if strings.TrimSpace(m.Content) == "" && len(m.Images) == 0 {
			continue
		}
		history = append(history, types.Message{Role: m.Role, Content: m.Content, Pinned: m.Pinned, Images: m.Images})
	}
	return history
}
