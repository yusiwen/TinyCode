package agent

import (
	"context"
	"testing"

	"github.com/yusiwen/tinycode/internal/readstate"
	"github.com/yusiwen/tinycode/types"
)

func TestNoteTruncatedReadInvalidatesOnlyThatCall(t *testing.T) {
	readstate.Reset()
	t.Cleanup(readstate.Reset)
	ctx := types.WithToolCallScope(context.Background(), types.ToolCallScope{Session: "s"})
	readstate.NoteComplete(ctx, "/a.go", "sum", 10)

	noteTruncatedRead(ctx, types.ToolCallScope{Session: "s"}, "bash", `{"path":"/a.go"}`, 5)
	if v := readstate.Check(ctx, "/a.go", "sum"); v.Status != readstate.Complete {
		t.Fatalf("a truncated bash result invalidated a read: %v", v.Status)
	}

	noteTruncatedRead(ctx, types.ToolCallScope{Session: "s"}, "read_file", `{"path":"/a.go"}`, 0)
	if v := readstate.Check(ctx, "/a.go", "sum"); v.Status != readstate.Complete {
		t.Fatalf("a read that fit was invalidated: %v", v.Status)
	}

	noteTruncatedRead(ctx, types.ToolCallScope{Session: "s"}, "read_file", `not json`, 5)
	if v := readstate.Check(ctx, "/a.go", "sum"); v.Status != readstate.Complete {
		t.Fatalf("unparsable args invalidated a read: %v", v.Status)
	}

	noteTruncatedRead(ctx, types.ToolCallScope{Session: "s"}, "read_file", `{"path":"/a.go"}`, 5)
	if v := readstate.Check(ctx, "/a.go", "sum"); v.Status != readstate.Truncated {
		t.Fatalf("a truncated read left a coverage claim: %v", v.Status)
	}
}
