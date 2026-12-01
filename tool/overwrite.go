package tool

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/yusiwen/tinycode/internal/readstate"
	"github.com/yusiwen/tinycode/tlog"
)

// The write guard's modes. `partial` is the default: it refuses a full-file
// replacement whose payload this session's own reads prove incomplete. `off`
// restores the behaviour before issue #387. `require_read` adds the stricter
// rule that an existing file must have been read at all before it is replaced.
const (
	WriteGuardOff         = "off"
	WriteGuardPartial     = "partial"
	WriteGuardRequireRead = "require_read"
)

// writeGuardMode is the process-wide policy, set once at startup from
// `write_guard` (see SetWriteGuard).
var writeGuardMode = WriteGuardPartial

// WriteGuardMode reports the mode SetWriteGuard installed, for the posture
// report and for tests.
func WriteGuardMode() string {
	return writeGuardMode
}

// SetWriteGuard applies the configured mode. An unknown value keeps the default
// instead of disabling the guard: a typo in a config file must not silently
// turn off the check that this option exists for.
func SetWriteGuard(mode string) {
	switch mode {
	case "", WriteGuardPartial:
		writeGuardMode = WriteGuardPartial
	case WriteGuardOff:
		writeGuardMode = WriteGuardOff
	case WriteGuardRequireRead:
		writeGuardMode = WriteGuardRequireRead
	default:
		writeGuardMode = WriteGuardPartial
		tlog.Warn("write_guard", "unknown_mode", mode, "using", WriteGuardPartial)
	}
}

// overwriteCheck is what the guard learned about one full-file replacement.
type overwriteCheck struct {
	verdict readstate.Verdict
	// exists is false when the target could not be read — most often because it
	// is not there. A create loses nothing, so the guard has nothing to say.
	exists bool
	// identical means the payload is already the file's content, so the write
	// drops no bytes whichever view it was built from.
	identical bool
}

// judgeOverwrite reads the target through the sandbox and asks the observation
// store what this scope has seen of it. It performs the one read the verdict
// needs and nothing else.
func judgeOverwrite(ctx context.Context, safePath, path string, payload []byte) overwriteCheck {
	current, err := readSandboxed(ctx, safePath)
	if err != nil {
		// A target this call cannot read is the write path's own error to
		// report; the guard must not invent a second, less accurate one.
		return overwriteCheck{verdict: readstate.Verdict{Status: readstate.Unobserved}}
	}
	return overwriteCheck{
		verdict:   readstate.Check(ctx, path, readstate.Sum(current)),
		exists:    true,
		identical: bytes.Equal(current, payload),
	}
}

// guardOverwrite judges a replacement and returns the refusal, if any. force
// skips the decision: it is the caller's stated intent to replace bytes the
// session has not seen, and the result records what that cost.
func guardOverwrite(ctx context.Context, safePath, path string, payload []byte, force bool) (overwriteCheck, error) {
	check := judgeOverwrite(ctx, safePath, path, payload)
	if writeGuardMode == WriteGuardOff || force || !check.exists || check.identical {
		return check, nil
	}
	switch check.verdict.Status {
	case readstate.Stale:
		return check, fmt.Errorf(
			"cannot overwrite %s: the file changed since this session read it — re-read it, then retry",
			path)
	case readstate.Truncated:
		return check, fmt.Errorf(
			"cannot overwrite %s: the last read of it was truncated before it reached you, so this session has not seen the whole file — read it in ranges (offset/limit) or use edit/apply_patch. Pass force=true to overwrite anyway",
			path)
	case readstate.Partial:
		return check, fmt.Errorf(
			"cannot overwrite %s: this session read lines %s of %d, and write_file replaces the whole file, so lines %s would be lost — read them (%s) or use edit/apply_patch. Pass force=true to overwrite anyway",
			path, rangeList(check.verdict.Covered), check.verdict.Total,
			rangeList(check.verdict.Missing), readHints(check.verdict.Missing))
	case readstate.Unobserved:
		if writeGuardMode == WriteGuardRequireRead {
			return check, fmt.Errorf(
				"cannot overwrite %s: this session has not read it — read the file, then retry",
				path)
		}
	}
	return check, nil
}

// forcedLoss describes what a forced overwrite discarded, for the result the
// model reads. Empty when the write was fully authorised, except under
// `require_read` where an unread target is still worth naming.
func forcedLoss(check overwriteCheck) string {
	if !check.exists {
		return ""
	}
	switch check.verdict.Status {
	case readstate.Partial:
		return fmt.Sprintf(" [forced: lines %s were never read by this session]", rangeList(check.verdict.Missing))
	case readstate.Truncated:
		return " [forced: the file was never read in full by this session]"
	case readstate.Stale:
		return " [forced: the file changed since this session read it]"
	case readstate.Unobserved:
		if writeGuardMode == WriteGuardRequireRead {
			return " [forced: the file was never read by this session]"
		}
	}
	return ""
}

// rangeList renders windows the way a reader of the error counts lines:
// "61-420", or "1-60 and 421-900".
func rangeList(ranges []readstate.Range) string {
	parts := make([]string, 0, len(ranges))
	for _, r := range ranges {
		if r.Start == r.End {
			parts = append(parts, fmt.Sprint(r.Start))
			continue
		}
		parts = append(parts, fmt.Sprintf("%d-%d", r.Start, r.End))
	}
	switch len(parts) {
	case 0:
		return "none"
	case 1:
		return parts[0]
	default:
		return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
	}
}

// readHints turns the missing windows into the read calls that would fix them.
func readHints(ranges []readstate.Range) string {
	hints := make([]string, 0, len(ranges))
	for _, r := range ranges {
		if n := r.End - r.Start + 1; n > 1 {
			hints = append(hints, fmt.Sprintf("offset=%d limit=%d", r.Start, n))
			continue
		}
		hints = append(hints, fmt.Sprintf("offset=%d", r.Start))
	}
	return strings.Join(hints, "; ")
}

// lineCount is the line count the guard works in: one line per newline plus a
// final line that has no newline, ignoring the empty element a trailing newline
// leaves behind, and never zero. read_file's own header counts that trailing
// element, so a 400-line file reports 401 lines; the guard must not, or a model
// that read every line would still owe the empty one.
func lineCount(content string) int {
	if content == "" {
		return 1
	}
	n := strings.Count(content, "\n")
	if strings.HasSuffix(content, "\n") {
		return n
	}
	return n + 1
}
