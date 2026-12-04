package tui

import (
	"strings"
	"testing"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/types"
	"path/filepath"
)

// seedHistory gives the model n turns of two messages each, the shape a real
// transcript has.
func seedHistory(m *TuiModel, n int) {
	for i := 0; i < n; i++ {
		m.agent.History = append(m.agent.History,
			types.Message{Role: types.RoleUser, Content: "question"},
			types.Message{Role: types.RoleAssistant, Content: "answer"},
		)
	}
}

// TestPinCommand pins the reply and the effect: the newest turn, marked.
func TestPinCommand(t *testing.T) {
	m := newTestTUI()
	seedHistory(m, 2)

	m.handleCommand("/pin")

	if got := lastMessage(m); !strings.Contains(got, "pinned 1 turn(s); 1 pinned in total") {
		t.Fatalf("reply = %q", got)
	}
	if !m.agent.History[2].Pinned || !m.agent.History[3].Pinned {
		t.Fatal("the newest turn is not pinned")
	}
	if m.agent.History[0].Pinned {
		t.Fatal("an older turn was pinned too")
	}
}

// TestPinCommandWithACount reads the optional number, and rejects a bad one with
// the usage line rather than a silent no-op.
func TestPinCommandWithACount(t *testing.T) {
	m := newTestTUI()
	seedHistory(m, 3)

	m.handleCommand("/pin 2")
	if got := lastMessage(m); !strings.Contains(got, "pinned 2 turn(s); 2 pinned in total") {
		t.Fatalf("reply = %q", got)
	}

	m.handleCommand("/pin zero")
	if got := lastMessage(m); !strings.Contains(got, "usage: /pin [turns]") {
		t.Fatalf("reply = %q", got)
	}
}

// TestUnpinCommand clears the newest pin first.
func TestUnpinCommand(t *testing.T) {
	m := newTestTUI()
	seedHistory(m, 2)
	m.handleCommand("/pin 2")

	m.handleCommand("/unpin")
	if got := lastMessage(m); !strings.Contains(got, "unpinned 1 turn(s); 1 pinned in total") {
		t.Fatalf("reply = %q", got)
	}
	if m.agent.History[2].Pinned {
		t.Fatal("the newest turn is still pinned")
	}
	if !m.agent.History[0].Pinned {
		t.Fatal("the older pin went with it")
	}
}

// TestDropCommand removes the turn from the live context and says where the
// record still is.
func TestDropCommand(t *testing.T) {
	m := newTestTUI()
	seedHistory(m, 3)

	m.handleCommand("/drop 2")

	if got := len(m.agent.History); got != 2 {
		t.Fatalf("history has %d messages, want the first turn's 2", got)
	}
	reply := lastMessage(m)
	if !strings.Contains(reply, "dropped 2 turn(s)") || !strings.Contains(reply, "session file still holds them") {
		t.Fatalf("reply = %q", reply)
	}
}

// TestContextCommandsOnAnEmptyHistory pins the message a user gets before there
// is anything to act on.
func TestContextCommandsOnAnEmptyHistory(t *testing.T) {
	for _, tc := range []struct{ cmd, want string }{
		{"/pin", "nothing to pin"},
		{"/unpin", "nothing to unpin"},
		{"/drop", "nothing to drop"},
	} {
		m := newTestTUI()
		m.handleCommand(tc.cmd)
		if got := lastMessage(m); !strings.Contains(got, tc.want) {
			t.Errorf("%s reply = %q, want %q", tc.cmd, got, tc.want)
		}
	}
}

// TestContextCommandsRefusedDuringARun pins the guard: these commands replace
// Agent.History while the run goroutine appends to it.
func TestContextCommandsRefusedDuringARun(t *testing.T) {
	for _, cmd := range []string{"/pin", "/unpin", "/drop"} {
		m := newTestTUI()
		seedHistory(m, 2)
		m.runMu.Lock()
		m.runActive = true
		m.runMu.Unlock()

		m.handleCommand(cmd)

		if got := m.statusMsg; !strings.Contains(got, "a run is in progress") {
			t.Errorf("%s status = %q", cmd, got)
		}
		if len(m.agent.History) != 4 {
			t.Errorf("%s changed the history during a run", cmd)
		}
		m.runMu.Lock()
		m.runActive = false
		m.runMu.Unlock()
	}
}

// TestContextPaletteListsTheCommands pins discoverability.
func TestContextPaletteListsTheCommands(t *testing.T) {
	want := map[string]bool{"/pin": false, "/unpin": false, "/drop": false}
	for _, entry := range commandList() {
		if _, ok := want[entry.Name]; ok {
			want[entry.Name] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("%s is missing from the command palette", name)
		}
	}
}

// TestPinSurvivesTheSessionFile pins S2's other half: the flag has to travel
// through the transcript into the session file, or a resumed session loses it.
func TestPinSurvivesTheSessionFile(t *testing.T) {
	m := newTestTUI()
	m.SessionDir = t.TempDir()
	for _, pair := range [][2]string{{"first", "first answer"}, {"second", "second answer"}} {
		m.agent.History = append(m.agent.History,
			types.Message{Role: types.RoleUser, Content: pair[0]},
			types.Message{Role: types.RoleAssistant, Content: pair[1]})
		m.messages = append(m.messages,
			chatMessage{Role: "user", Content: pair[0]},
			chatMessage{Role: "assistant", Content: pair[1]})
	}

	m.handleCommand("/pin") // the last turn

	if !m.messages[2].Pinned || !m.messages[3].Pinned {
		t.Fatalf("the transcript was not marked: %+v", m.messages)
	}
	if m.messages[0].Pinned || m.messages[1].Pinned {
		t.Fatalf("an older turn was marked: %+v", m.messages)
	}

	saved, err := session.Load(m.currentBranch, m.SessionDir)
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	if len(saved.Messages) != 4 {
		t.Fatalf("session has %d messages, want 4", len(saved.Messages))
	}
	if !saved.Messages[2].Pinned || !saved.Messages[3].Pinned {
		t.Fatalf("the pin did not reach the session file: %+v", saved.Messages)
	}

	// And the resume path restores it into the history the compressor reads.
	restored := agent.HistoryFromSession(saved.Messages)
	if len(restored) != 4 || !restored[2].Pinned || restored[0].Pinned {
		t.Fatalf("historyFromSession lost the pin: %+v", restored)
	}
}

// TestCompressPreviewCommand prints the partition without compressing: the
// history must be untouched and the output must name the kept regions.
func TestCompressPreviewCommand(t *testing.T) {
	m := newTestTUI()
	m.agent.ContextLength = 1000
	m.agent.CompressionThreshold = 1
	seedHistory(m, 6)
	before := len(m.agent.History)

	m.handleCommand("/compress preview")

	reply := lastMessage(m)
	for _, want := range []string{"Compression preview", "kept: head", "summarized: middle", "kept: tail"} {
		if !strings.Contains(reply, want) {
			t.Fatalf("reply is missing %q:\n%s", want, reply)
		}
	}
	if got := len(m.agent.History); got != before {
		t.Fatalf("the preview changed the history: %d -> %d", before, got)
	}
}

// TestCompressPreviewRefusedDuringARun pins the guard: reading the history while
// the run goroutine appends to it is a data race even though nothing is written.
func TestCompressPreviewRefusedDuringARun(t *testing.T) {
	m := newTestTUI()
	m.agent.ContextLength = 1000
	m.agent.CompressionThreshold = 1
	seedHistory(m, 6)
	m.runMu.Lock()
	m.runActive = true
	m.runMu.Unlock()
	t.Cleanup(func() {
		m.runMu.Lock()
		m.runActive = false
		m.runMu.Unlock()
	})

	m.handleCommand("/compress preview")

	if !strings.Contains(m.statusMsg, "a run is in progress") {
		t.Fatalf("status = %q", m.statusMsg)
	}
}

// TestKeepCommands pins the path rule's commands: add, list, drop, and the
// message a user gets for each.
func TestKeepCommands(t *testing.T) {
	m := newTestTUI()

	// The path is echoed and stored the way the platform spells it, so the
	// expectation is built with filepath.Join rather than written with a slash.
	kept := filepath.Join("internal", "store.go")
	m.handleCommand("/keep internal/store.go")
	// The reply quotes the path as it was typed; what is stored is the cleaned
	// platform form.
	if !strings.Contains(lastMessage(m), "kept internal/store.go") {
		t.Fatalf("reply = %q", lastMessage(m))
	}
	if len(m.agent.KeptPaths) != 1 || m.agent.KeptPaths[0] != kept {
		t.Fatalf("kept paths = %v", m.agent.KeptPaths)
	}

	m.handleCommand("/keep")
	if !strings.Contains(lastMessage(m), kept) {
		t.Fatalf("listing = %q", lastMessage(m))
	}

	m.handleCommand("/keep internal/store.go")
	if !strings.Contains(lastMessage(m), "already kept") {
		t.Fatalf("duplicate reply = %q", lastMessage(m))
	}

	m.handleCommand("/unkeep internal/store.go")
	if !strings.Contains(lastMessage(m), "dropped internal/store.go") {
		t.Fatalf("unkeep reply = %q", lastMessage(m))
	}
	if len(m.agent.KeptPaths) != 0 {
		t.Fatalf("kept paths after unkeep = %v", m.agent.KeptPaths)
	}
	m.handleCommand("/unkeep internal/store.go")
	if !strings.Contains(lastMessage(m), "not kept") {
		t.Fatalf("unkeep twice reply = %q", lastMessage(m))
	}
}

// TestKeepPathSurvivesTheSessionFile pins S4's persistence acceptance: the rule
// is the user's, so it travels with the session and comes back on resume.
func TestKeepPathSurvivesTheSessionFile(t *testing.T) {
	m := newTestTUI()
	m.SessionDir = t.TempDir()
	m.messages = append(m.messages, chatMessage{Role: "user", Content: "hello"})
	m.agent.History = append(m.agent.History, types.Message{Role: types.RoleUser, Content: "hello"})

	m.handleCommand("/keep internal/store.go")
	kept := filepath.Join("internal", "store.go")

	saved, err := session.Load(m.currentBranch, m.SessionDir)
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	if len(saved.KeptPaths) != 1 || saved.KeptPaths[0] != kept {
		t.Fatalf("the session kept %v", saved.KeptPaths)
	}

	// The resume path restores it into the agent.
	next := newTestTUI()
	next.adoptSession(saved)
	if len(next.agent.KeptPaths) != 1 || next.agent.KeptPaths[0] != kept {
		t.Fatalf("adoptSession restored %v", next.agent.KeptPaths)
	}
}

// TestKeepRefusedDuringARun pins the guard: the rule is read by the run's
// compaction, so it must not change under one.
func TestKeepRefusedDuringARun(t *testing.T) {
	m := newTestTUI()
	m.runMu.Lock()
	m.runActive = true
	m.runMu.Unlock()
	t.Cleanup(func() {
		m.runMu.Lock()
		m.runActive = false
		m.runMu.Unlock()
	})

	m.handleCommand("/keep internal/store.go")

	if !strings.Contains(m.statusMsg, "a run is in progress") {
		t.Fatalf("status = %q", m.statusMsg)
	}
	if len(m.agent.KeptPaths) != 0 {
		t.Fatalf("the rule changed during a run: %v", m.agent.KeptPaths)
	}
}
