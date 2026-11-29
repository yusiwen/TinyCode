package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yusiwen/tinycode/types"
)

// seedEditSession writes a session of n user messages into dir.
func seedEditSession(t *testing.T, dir, id string, n int) {
	t.Helper()
	s := New(id, dir)
	for i := 1; i <= n; i++ {
		s.Append(types.Message{Role: types.RoleUser, Content: fmt.Sprintf("message %d", i)})
	}
	if err := s.Flush(); err != nil {
		t.Fatalf("flush %s: %v", id, err)
	}
}

// TestRenameRewritesTheFileAndItsChildren: a rename moves the file, rewrites the
// id, and re-links every branch that named the old id — a child's parent_session
// is the authoritative link, and leaving it behind would orphan the branch.
func TestRenameRewritesTheFileAndItsChildren(t *testing.T) {
	dir := t.TempDir()
	seedEditSession(t, dir, "parent", 3)
	store := NewStore(dir)
	for _, label := range []string{"a", "b"} {
		if _, err := store.Fork("parent", 2, label); err != nil {
			t.Fatalf("fork %s: %v", label, err)
		}
	}

	renamed, relinked, err := store.Rename("parent", "root")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if renamed.ID != "root" {
		t.Errorf("renamed session id = %q, want root", renamed.ID)
	}
	if relinked != 2 {
		t.Errorf("re-linked %d branches, want 2", relinked)
	}
	if _, err := os.Stat(filepath.Join(dir, "root.json")); err != nil {
		t.Errorf("the renamed file is missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "parent.json")); !os.IsNotExist(err) {
		t.Errorf("the old file still exists: %v", err)
	}
	for _, label := range []string{"parent-a", "parent-b"} {
		child, err := store.Load(label)
		if err != nil {
			t.Fatalf("load %s: %v", label, err)
		}
		if child.ParentSessionID != "root" {
			t.Errorf("%s still names parent %q, want root", label, child.ParentSessionID)
		}
	}
	roots := store.Tree()
	if len(roots) != 1 || len(roots[0].Children) != 2 {
		t.Errorf("the forest changed shape: %d roots", len(roots))
	}
}

// TestRenameRefusesWhatItCannotGuarantee: every refusal happens before the first
// write, so a failed rename leaves the store exactly as it was.
func TestRenameRefusesWhatItCannotGuarantee(t *testing.T) {
	dir := t.TempDir()
	seedEditSession(t, dir, "parent", 2)
	seedEditSession(t, dir, "taken", 1)
	store := NewStore(dir)
	if _, err := store.Fork("parent", 1, "a"); err != nil {
		t.Fatalf("fork: %v", err)
	}

	for _, tc := range []struct{ name, old, new, wantErr string }{
		{"taken", "parent", "taken", "already exists"},
		{"unknown", "nope", "fresh", "load session"},
		{"invalid", "parent", "../evil", "new session id"},
		{"same", "parent", "parent", "already has that id"},
	} {
		if _, _, err := store.Rename(tc.old, tc.new); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: error = %v, want it to contain %q", tc.name, err, tc.wantErr)
		}
		if _, err := store.Load("parent"); err != nil {
			t.Fatalf("%s: the parent file changed: %v", tc.name, err)
		}
		child, err := store.Load("parent-a")
		if err != nil {
			t.Fatalf("%s: the child file changed: %v", tc.name, err)
		}
		if child.ParentSessionID != "parent" {
			t.Errorf("%s: the child was re-linked: %q", tc.name, child.ParentSessionID)
		}
	}
}

// TestSetParentAttachesAndRefusesCycles: a re-parent rewrites the link and the
// fork point, never the transcripts, and refuses anything that would make the
// forest inconsistent.
func TestSetParentAttachesAndRefusesCycles(t *testing.T) {
	dir := t.TempDir()
	seedEditSession(t, dir, "parent", 3)
	seedEditSession(t, dir, "other", 4)
	store := NewStore(dir)
	child, err := store.Fork("parent", 2, "child")
	if err != nil {
		t.Fatalf("fork: %v", err)
	}

	at, err := store.SetParent("parent-child", "other", 3)
	if err != nil {
		t.Fatalf("re-parent: %v", err)
	}
	if at != 3 {
		t.Errorf("recorded fork point = %d, want 3", at)
	}
	got, err := store.Load("parent-child")
	if err != nil {
		t.Fatalf("load child: %v", err)
	}
	if got.ParentSessionID != "other" || got.ForkAt != 3 {
		t.Errorf("link = %q at %d, want other at 3", got.ParentSessionID, got.ForkAt)
	}
	if len(got.Messages) != len(child.Messages) {
		t.Errorf("the re-parent rewrote the transcript: %d messages, want %d", len(got.Messages), len(child.Messages))
	}

	// A negative fork point means the parent's newest message.
	if at, err := store.SetParent("parent-child", "other", -1); err != nil || at != 4 {
		t.Errorf("default fork point = %d (%v), want 4", at, err)
	}

	// A cycle is refused: other would be a child of its own grandchild.
	for _, tc := range []struct {
		name, child, parent string
		at                  int
		wantErr             string
	}{
		{"self", "other", "other", 0, "own parent"},
		{"cycle", "other", "parent-child", 1, "cycle"},
		{"unknown", "nope", "other", 1, "load session"},
		{"unknown parent", "parent-child", "nope", 1, "load parent"},
		{"zero", "parent-child", "other", 0, "outside parent"},
		{"past the end", "parent-child", "other", 9, "outside parent"},
	} {
		if _, err := store.SetParent(tc.child, tc.parent, tc.at); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: error = %v, want it to contain %q", tc.name, err, tc.wantErr)
		}
	}
	got, err = store.Load("parent-child")
	if err != nil {
		t.Fatalf("load child after refusals: %v", err)
	}
	if got.ParentSessionID != "other" || got.ForkAt != 4 {
		t.Errorf("a refusal changed the link: %q at %d", got.ParentSessionID, got.ForkAt)
	}
}
