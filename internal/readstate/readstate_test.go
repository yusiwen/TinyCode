package readstate

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/yusiwen/tinycode/types"
)

func scopeCtx(session, task string) context.Context {
	return types.WithToolCallScope(context.Background(), types.ToolCallScope{
		Tool: "read_file", Session: session, Task: task,
	})
}

func TestNoteRecordsAPartialWindow(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Note(ctx, "/a.go", "sum", 61, 420, 900)

	v := Check(ctx, "/a.go", "sum")
	if v.Status != Partial {
		t.Fatalf("status = %v, want Partial", v.Status)
	}
	if v.Total != 900 {
		t.Errorf("total = %d, want 900", v.Total)
	}
	want := []Range{{1, 60}, {421, 900}}
	if fmt.Sprint(v.Missing) != fmt.Sprint(want) {
		t.Errorf("missing = %v, want %v", v.Missing, want)
	}
}

func TestPagedReadsMergeIntoOneView(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Note(ctx, "/a.go", "sum", 1, 200, 400)
	Note(ctx, "/a.go", "sum", 201, 400, 400)

	if v := Check(ctx, "/a.go", "sum"); v.Status != Complete {
		t.Fatalf("status = %v, want Complete (windows 1-200 and 201-400 join)", v.Status)
	}
}

func TestOutOfOrderWindowsMerge(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Note(ctx, "/a.go", "sum", 201, 400, 400)
	Note(ctx, "/a.go", "sum", 1, 200, 400)

	if v := Check(ctx, "/a.go", "sum"); v.Status != Complete {
		t.Fatalf("status = %v, want Complete", v.Status)
	}
}

func TestStaleChecksumWins(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Note(ctx, "/a.go", "old", 1, 10, 10)

	if v := Check(ctx, "/a.go", "new"); v.Status != Stale {
		t.Fatalf("status = %v, want Stale", v.Status)
	}
}

func TestTruncatedReadReplacesACompleteView(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Note(ctx, "/a.go", "sum", 1, 10, 10)
	Truncate(ctx, "/a.go")

	if v := Check(ctx, "/a.go", "sum"); v.Status != Truncated {
		t.Fatalf("status = %v, want Truncated", v.Status)
	}
	// A later read that did reach the model restores the claim.
	Note(ctx, "/a.go", "sum", 1, 10, 10)
	if v := Check(ctx, "/a.go", "sum"); v.Status != Complete {
		t.Fatalf("after a fresh read: status = %v, want Complete", v.Status)
	}
}

func TestTruncateOnAnUnreadPathStillRefuses(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Truncate(ctx, "/a.go")

	if v := Check(ctx, "/a.go", "sum"); v.Status != Truncated {
		t.Fatalf("status = %v, want Truncated: a truncated read is not a view", v.Status)
	}
}

func TestClearForgets(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Note(ctx, "/a.go", "sum", 1, 10, 10)
	Clear(ctx, "/a.go")

	if v := Check(ctx, "/a.go", "sum"); v.Status != Unobserved {
		t.Fatalf("status = %v, want Unobserved", v.Status)
	}
}

func TestSessionsAndTasksDoNotShareObservations(t *testing.T) {
	Reset()
	Note(scopeCtx("a", ""), "/a.go", "sum", 1, 10, 10)

	for _, other := range []context.Context{scopeCtx("b", ""), scopeCtx("a", "general#7")} {
		if v := Check(other, "/a.go", "sum"); v.Status != Unobserved {
			t.Fatalf("another scope saw the observation: %v", v.Status)
		}
	}
}

func TestNoScopeRecordsNothing(t *testing.T) {
	Reset()
	ctx := context.Background()
	Note(ctx, "/a.go", "sum", 1, 10, 10)

	if v := Check(ctx, "/a.go", "sum"); v.Status != Unobserved {
		t.Fatalf("status = %v, want Unobserved: a scope-less call must stay inert", v.Status)
	}
}

func TestCanonicalMakesRelativeAndAbsoluteTheSameKey(t *testing.T) {
	Reset()
	abs, err := filepath.Abs("a.go")
	if err != nil {
		t.Fatal(err)
	}
	Note(scopeCtx("s", ""), "a.go", "sum", 1, 10, 10)

	if v := Check(scopeCtx("s", ""), abs, "sum"); v.Status != Complete {
		t.Fatalf("status = %v, want Complete: the same file must key the same", v.Status)
	}
}

func TestTheStoreDropsRatherThanRefuses(t *testing.T) {
	Reset()
	ctx := scopeCtx("s", "")
	for i := 0; i < maxEntries+1; i++ {
		Note(ctx, fmt.Sprintf("/f%d.go", i), "sum", 1, 10, 10)
	}
	// The oldest observations are gone, and the guard falls back to "unobserved",
	// which allows the write; refusing would be the worse degradation.
	if v := Check(ctx, "/f0.go", "sum"); v.Status != Unobserved {
		t.Fatalf("status = %v, want Unobserved after the store was bounded", v.Status)
	}
}

func TestReanchorKeepsAWindowedViewWindowed(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Note(ctx, "/a.go", "before", 61, 420, 900)
	Reanchor(ctx, "/a.go", "after", 900)

	v := Check(ctx, "/a.go", "after")
	if v.Status != Partial {
		t.Fatalf("status = %v, want Partial: an edit must not widen the view", v.Status)
	}
	if len(v.Missing) != 2 || v.Missing[0] != (Range{1, 60}) || v.Missing[1] != (Range{421, 900}) {
		t.Errorf("missing = %v, want [1-60 421-900]", v.Missing)
	}
	if stale := Check(ctx, "/a.go", "before"); stale.Status != Stale {
		t.Errorf("the pre-edit checksum still matches: %v", stale.Status)
	}
}

func TestReanchorKeepsACompleteViewComplete(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Note(ctx, "/a.go", "before", 1, 10, 10)
	Reanchor(ctx, "/a.go", "after", 11)

	if v := Check(ctx, "/a.go", "after"); v.Status != Complete {
		t.Fatalf("status = %v, want Complete: the model knows the file and its change", v.Status)
	}
}

func TestReanchorOnAnUnreadPathInventsNothing(t *testing.T) {
	Reset()
	ctx := scopeCtx("s1", "")
	Reanchor(ctx, "/a.go", "after", 10)

	if v := Check(ctx, "/a.go", "after"); v.Status != Unobserved {
		t.Fatalf("status = %v, want Unobserved", v.Status)
	}
}
