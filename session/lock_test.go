package session

import (
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/yusiwen/tinycode/types"
)

// TestFlushRefusesAWriteAnotherProcessMade is issue #408's case: two holders of
// one session id. The first writer's transcript survives; the second flush is
// refused by name instead of silently replacing it.
//
// The two Sessions here stand in for two processes: the check and the write are
// under the file lock, so the ordering is the same either way.
func TestFlushRefusesAWriteAnotherProcessMade(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	first := store.Create("S-408")
	first.Append(types.Message{Role: types.RoleUser, Content: "question one"})
	if err := first.Flush(); err != nil {
		t.Fatalf("first flush: %v", err)
	}

	second, err := store.Load("S-408")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	second.Append(types.Message{Role: types.RoleUser, Content: "question two"})

	first.Append(types.Message{Role: types.RoleAssistant, Content: "answer one"})
	if err := first.Flush(); err != nil {
		t.Fatalf("the owner's second flush: %v", err)
	}

	err = second.Flush()
	if !errors.Is(err, ErrSessionChanged) {
		t.Fatalf("the stale writer's flush returned %v, want ErrSessionChanged", err)
	}

	saved, err := store.Load("S-408")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(saved.Messages) != 2 {
		t.Fatalf("messages = %d, want the owner's two", len(saved.Messages))
	}
	for _, msg := range saved.Messages {
		if msg.Content == "question two" {
			t.Fatal("the refused writer's message reached the file")
		}
	}
}

// TestFlushRefusesWhenTheFileWasDeleted covers the other half of "changed":
// a reload of a session another process removed must not silently recreate it.
func TestFlushRefusesWhenTheFileWasDeleted(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	saved := store.Create("S-deleted")
	saved.Append(types.Message{Role: types.RoleUser, Content: "hi"})
	if err := saved.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	loaded, err := store.Load("S-deleted")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	path, err := pathFor(dir, "S-deleted")
	if err != nil {
		t.Fatalf("path: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := loaded.Flush(); !errors.Is(err, ErrSessionChanged) {
		t.Fatalf("flush after deletion returned %v, want ErrSessionChanged", err)
	}
}

// TestFlushWritesRepeatedlyForTheOwner is the control: the guard must not fire
// on a session's own successive flushes.
func TestFlushWritesRepeatedlyForTheOwner(t *testing.T) {
	store := NewStore(t.TempDir())
	owner := store.Create("S-owner")
	for i := 0; i < 3; i++ {
		owner.Append(types.Message{Role: types.RoleUser, Content: "turn"})
		if err := owner.Flush(); err != nil {
			t.Fatalf("flush %d: %v", i, err)
		}
	}
	saved, err := store.Load("S-owner")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(saved.Messages) != 3 {
		t.Fatalf("messages = %d, want 3", len(saved.Messages))
	}
}

// TestCreatedSessionMayWriteAPreExistingFile keeps the legacy scratch-session
// case: the CLI creates its in-memory session under a fixed id and overwrites
// whatever a previous run left there. Only a session that was *loaded* can tell
// another writer's work from its own, and only a load is a resume.
func TestCreatedSessionMayWriteAPreExistingFile(t *testing.T) {
	store := NewStore(t.TempDir())
	earlier := store.Create("default")
	earlier.Append(types.Message{Role: types.RoleUser, Content: "yesterday"})
	if err := earlier.Flush(); err != nil {
		t.Fatalf("seed: %v", err)
	}

	today := store.Create("default")
	today.Append(types.Message{Role: types.RoleUser, Content: "today"})
	if err := today.Flush(); err != nil {
		t.Fatalf("a created session on a pre-existing scratch file: %v", err)
	}
}

// TestConcurrentFlushesLeaveOneWinner drives both writers at once: the lock
// serializes them, and exactly one of the two flushes is refused. Run under
// -race, it also proves the guard is not reading a file mid-write.
func TestConcurrentFlushesLeaveOneWinner(t *testing.T) {
	store := NewStore(t.TempDir())
	seed := store.Create("S-race")
	seed.Append(types.Message{Role: types.RoleUser, Content: "seed"})
	if err := seed.Flush(); err != nil {
		t.Fatalf("seed: %v", err)
	}

	a, err := store.Load("S-race")
	if err != nil {
		t.Fatalf("load a: %v", err)
	}
	b, err := store.Load("S-race")
	if err != nil {
		t.Fatalf("load b: %v", err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, sess := range []*Session{a, b} {
		wg.Add(1)
		go func(i int, sess *Session) {
			defer wg.Done()
			sess.Append(types.Message{Role: types.RoleUser, Content: "writer"})
			errs <- sess.Flush()
		}(i, sess)
	}
	wg.Wait()
	close(errs)

	refused, written := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			written++
		case errors.Is(err, ErrSessionChanged):
			refused++
		default:
			t.Fatalf("unexpected flush error: %v", err)
		}
	}
	if written != 1 || refused != 1 {
		t.Fatalf("writes = %d, refusals = %d; want exactly one of each", written, refused)
	}
}
