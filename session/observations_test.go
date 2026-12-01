package session

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yusiwen/tinycode/internal/readstate"
	"github.com/yusiwen/tinycode/types"
)

// noteRead records one full read for session id, the way the file tools do.
func noteRead(t *testing.T, id, path string) {
	t.Helper()
	ctx := types.WithToolCallScope(context.Background(), types.ToolCallScope{Session: id})
	readstate.Note(ctx, path, "sum", 1, 10, 10)
}

func observationTestSetup(t *testing.T) string {
	t.Helper()
	readstate.Reset()
	t.Cleanup(readstate.Reset)
	return t.TempDir()
}

func TestFlushPersistsObservations(t *testing.T) {
	dir := observationTestSetup(t)
	s := New("TUI-x", dir)
	noteRead(t, "TUI-x", filepath.Join(dir, "a.go"))

	if err := s.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "TUI-x.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !containsKey(t, data, "observations") {
		t.Fatal("the session file has no observations field after a read")
	}
	loaded, err := Load("TUI-x", dir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.Observations) != 1 {
		t.Fatalf("loaded %d observations, want 1", len(loaded.Observations))
	}
	got := loaded.Observations[0]
	if got.Path != readstate.Canonical(filepath.Join(dir, "a.go")) || got.SHA256 != "sum" || got.Total != 10 {
		t.Errorf("observation = %+v, want the recorded path, checksum and total", got)
	}
}

func TestAFlushWithoutObservationsWritesNoField(t *testing.T) {
	dir := observationTestSetup(t)
	s := New("TUI-empty", dir)
	if err := s.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "TUI-empty.json"))
	if err != nil {
		t.Fatal(err)
	}
	if containsKey(t, data, "observations") {
		t.Fatal("an empty session wrote an observations field")
	}
}

func TestACorruptObservationFieldDoesNotLoseTheTranscript(t *testing.T) {
	dir := observationTestSetup(t)
	file := filepath.Join(dir, "TUI-bad.json")
	body := `{"id":"TUI-bad","messages":[{"role":"user","content":"hello"}],"observations":"not a list"}`
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Load("TUI-bad", dir)
	if err != nil {
		t.Fatalf("a corrupt cache made the transcript unreadable: %v", err)
	}
	if len(s.Messages) != 1 || s.Messages[0].Content != "hello" {
		t.Errorf("messages = %+v, want the one stored turn", s.Messages)
	}
	if len(s.Observations) != 0 {
		t.Errorf("observations = %+v, want the field dropped", s.Observations)
	}
}

func TestForkStartsWithNoObservations(t *testing.T) {
	dir := observationTestSetup(t)
	store := NewStore(dir)
	parent := store.Create("TUI-parent")
	if err := parent.Append(types.Message{Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	noteRead(t, "TUI-parent", filepath.Join(dir, "a.go"))
	if err := parent.Flush(); err != nil {
		t.Fatalf("flush parent: %v", err)
	}

	branch, err := store.Fork("TUI-parent", 1, "br")
	if err != nil {
		t.Fatalf("fork: %v", err)
	}
	if len(branch.Observations) != 0 {
		t.Errorf("fork carried %d observations; a branch is a different context", len(branch.Observations))
	}
	reloaded, err := Load("TUI-parent", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Observations) != 1 {
		t.Errorf("the parent lost its observation when the branch was created")
	}
}

func TestRenameCarriesObservations(t *testing.T) {
	dir := observationTestSetup(t)
	store := NewStore(dir)
	s := store.Create("TUI-old")
	noteRead(t, "TUI-old", filepath.Join(dir, "a.go"))
	if err := s.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	if _, _, err := store.Rename("TUI-old", "TUI-new"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	renamed, err := Load("TUI-new", dir)
	if err != nil {
		t.Fatalf("load renamed: %v", err)
	}
	if len(renamed.Observations) != 1 {
		t.Fatalf("the rename dropped the observation; the guard would be disarmed")
	}
	if _, err := os.Stat(filepath.Join(dir, "TUI-old.json")); !os.IsNotExist(err) {
		t.Errorf("the old file still exists: %v", err)
	}
}

// containsKey reports whether the JSON object has the named top-level key.
func containsKey(t *testing.T, data []byte, key string) bool {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("unmarshal session: %v", err)
	}
	_, ok := fields[key]
	return ok
}

// TestARelinkFlushKeepsTheBranchesRecord: a rename re-flushes each branch to
// rewrite its parent link. That flush knows nothing about the branch's reads —
// the restore before it cleared the store — so it must keep the field it loaded
// instead of writing an empty one over it.
func TestARelinkFlushKeepsTheBranchesRecord(t *testing.T) {
	dir := observationTestSetup(t)
	store := NewStore(dir)
	parent := store.Create("TUI-p")
	if err := parent.Append(types.Message{Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	if err := parent.Flush(); err != nil {
		t.Fatal(err)
	}
	branch, err := store.Fork("TUI-p", 1, "br")
	if err != nil {
		t.Fatalf("fork: %v", err)
	}
	noteRead(t, branch.ID, filepath.Join(dir, "b.go"))
	if err := branch.Flush(); err != nil {
		t.Fatal(err)
	}

	if _, _, err := store.Rename("TUI-p", "TUI-q"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	reloaded, err := Load(branch.ID, dir)
	if err != nil {
		t.Fatalf("load branch: %v", err)
	}
	if len(reloaded.Observations) != 1 {
		t.Fatalf("the re-link flush dropped the branch's record (%d left)", len(reloaded.Observations))
	}
}
