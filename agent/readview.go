package agent

import (
	"context"
	"encoding/json"

	"github.com/yusiwen/tinycode/internal/readstate"
	"github.com/yusiwen/tinycode/types"
)

// noteTruncatedRead invalidates what a session has seen of a file when the
// harness cut the read result before the model got it.
//
// The file tools record a read window as soon as they return it, so a large
// read that TruncateOutput turns into a head+tail preview would otherwise leave
// a claim that the model saw lines it never did — and a later full-file write
// built on that claim would erase them. Only read_file carries a window; any
// other tool's truncated output says nothing about a file's coverage (issue #387).
func noteTruncatedRead(ctx context.Context, scope types.ToolCallScope, toolName, argsJSON string, omitted int) {
	if omitted == 0 || toolName != "read_file" {
		return
	}
	var args struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || args.Path == "" {
		return
	}
	readstate.Truncate(types.WithToolCallScope(ctx, scope), args.Path)
}
