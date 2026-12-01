package tui

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yusiwen/tinycode/internal/readstate"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/types"
)

// TestAdoptSessionRestoresTheWriteGuardState pins the wiring #389 needs: the
// guard's record is part of what a session owns, so the function that swaps
// everything else must swap it too. Without the restore, `--resume` and
// `/session` both leave the session unobserved.
func TestAdoptSessionRestoresTheWriteGuardState(t *testing.T) {
	readstate.Reset()
	t.Cleanup(readstate.Reset)

	path := filepath.Join(t.TempDir(), "a.go")
	saved := session.New("TUI-guard", t.TempDir())
	saved.Observations = []readstate.Observation{{
		Path: path, SHA256: "sum", Total: 10, Windows: [][2]int{{1, 10}},
	}}

	m := newTestTUI()
	m.adoptSession(saved)

	ctx := types.WithToolCallScope(context.Background(), types.ToolCallScope{Session: "TUI-guard"})
	if v := readstate.Check(ctx, path, "sum"); v.Status != readstate.Complete {
		t.Fatalf("adoptSession left the guard state at %v, want Complete", v.Status)
	}
}

// TestAdoptSessionDropsThePreviousSessionsRecord is the other half: a switch
// must not let one session's reads authorise another's writes.
func TestAdoptSessionDropsThePreviousSessionsRecord(t *testing.T) {
	readstate.Reset()
	t.Cleanup(readstate.Reset)

	old := filepath.Join(t.TempDir(), "old.go")
	readstate.Restore("TUI-first", []readstate.Observation{{
		Path: old, SHA256: "sum", Total: 10, Windows: [][2]int{{1, 10}},
	}})

	m := newTestTUI()
	m.adoptSession(session.New("TUI-second", t.TempDir()))

	ctx := types.WithToolCallScope(context.Background(), types.ToolCallScope{Session: "TUI-first"})
	if v := readstate.Check(ctx, old, "sum"); v.Status != readstate.Unobserved {
		t.Fatalf("the previous session's record survived a switch: %v", v.Status)
	}
}
