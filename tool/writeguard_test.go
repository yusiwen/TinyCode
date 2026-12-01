package tool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/internal/readstate"
	"github.com/yusiwen/tinycode/types"
)

// guardSetup gives one test a project root, a checkpoint store, an empty
// observation store and the default guard mode, and restores all four.
func guardSetup(t *testing.T) (project string) {
	t.Helper()
	project, _ = checkpointTestSetup(t)
	readstate.Reset()
	SetWriteGuard(WriteGuardPartial)
	t.Cleanup(func() {
		readstate.Reset()
		SetWriteGuard(WriteGuardPartial)
	})
	return project
}

func sessionScope(session string) context.Context {
	return types.WithToolCallScope(context.Background(), types.ToolCallScope{
		Tool: "read_file", Session: session, Run: 1, Step: 1, Call: 1,
	})
}

// guardedLines writes a file of n numbered lines and returns its path and
// content.
func guardedLines(t *testing.T, project string, n int, prefix string) (string, string) {
	t.Helper()
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("%s %d", prefix, i+1)
	}
	content := strings.Join(lines, "\n") + "\n"
	path := filepath.Join(project, "target.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, content
}

func readTool(t *testing.T, ctx context.Context, path string, extra map[string]any) string {
	t.Helper()
	args := jsonArgs(extra)
	args["path"] = path
	out, err := ReadFile().Execute(ctx, args)
	if err != nil {
		t.Fatalf("read_file(%v): %v", extra, err)
	}
	return out
}

func writeTool(t *testing.T, ctx context.Context, path, content string, extra map[string]any) (string, error) {
	t.Helper()
	args := jsonArgs(extra)
	args["path"] = path
	args["content"] = content
	return WriteFile().Execute(ctx, args)
}

// jsonArgs reproduces the types a tool argument has when it arrives from the
// model: numbers are float64, because the loop decodes the call's JSON.
func jsonArgs(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+2)
	for k, v := range in {
		if n, ok := v.(int); ok {
			out[k] = float64(n)
			continue
		}
		out[k] = v
	}
	return out
}

func TestWriteAfterFullReadIsAllowed(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 10, "old")
	ctx := sessionScope("s-full")

	readTool(t, ctx, path, nil)
	out, err := writeTool(t, ctx, path, "replaced\n", nil)
	if err != nil {
		t.Fatalf("a write after a full read was refused: %v", err)
	}
	if !strings.HasPrefix(out, "Wrote 9 bytes to ") {
		t.Errorf("result = %q, want the existing Wrote/bytes wording", out)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "replaced\n" {
		t.Errorf("file = %q, want the payload", got)
	}
	// The guard must not disturb the checkpoint: the write is undoable.
	if _, found, err := LastCall("s-full"); err != nil || !found {
		t.Fatalf("no checkpoint manifest for an allowed write: found=%v err=%v", found, err)
	}
}

func TestWriteAfterPartialReadIsRefused(t *testing.T) {
	project := guardSetup(t)
	path, original := guardedLines(t, project, 420, "line")
	ctx := sessionScope("s-partial")

	readTool(t, ctx, path, map[string]any{"offset": 61, "limit": 360})
	before, _ := os.ReadFile(path)

	_, err := writeTool(t, ctx, path, "clobbered\n", nil)
	if err == nil {
		t.Fatal("a 420-line write after reading lines 61-420 was allowed")
	}
	msg := err.Error()
	for _, want := range []string{"cannot overwrite", "lines 1-60", "force=true"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not name %q", msg, want)
		}
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) || string(after) != original {
		t.Error("the refused write changed the file's bytes")
	}
	if _, found, err := LastCall("s-partial"); err != nil || found {
		t.Fatalf("a refused write recorded a checkpoint manifest: found=%v err=%v", found, err)
	}
}

func TestPagedReadsThatCoverTheFileAuthorize(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 400, "line")
	ctx := sessionScope("s-paged")

	readTool(t, ctx, path, map[string]any{"offset": 1, "limit": 200})
	readTool(t, ctx, path, map[string]any{"offset": 201, "limit": 200})
	if _, err := writeTool(t, ctx, path, "whole\n", nil); err != nil {
		t.Fatalf("a view that covers every line was refused: %v", err)
	}
}

func TestWriteRecordsItsOwnContent(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 10, "old")
	ctx := sessionScope("s-twice")

	readTool(t, ctx, path, nil)
	if _, err := writeTool(t, ctx, path, "one\n", nil); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if _, err := writeTool(t, ctx, path, "two\n", nil); err != nil {
		t.Fatalf("second write was refused; a write is its own full view: %v", err)
	}
}

func TestEditDoesNotWidenTheView(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 420, "line")
	ctx := sessionScope("s-edit")

	readTool(t, ctx, path, map[string]any{"offset": 61, "limit": 360})
	if _, err := Edit().Execute(ctx, map[string]any{
		"path": path,
		"edits": []any{
			map[string]any{"old_string": "line 100", "new_string": "changed 100"},
		},
	}); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if _, err := writeTool(t, ctx, path, "clobbered\n", nil); err == nil {
		t.Fatal("an edit widened a windowed view into a full one")
	}

	// A complete view survives an edit: the model knows the file and its change.
	full := filepath.Join(project, "whole.txt")
	if err := os.WriteFile(full, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	readTool(t, ctx, full, nil)
	if _, err := Edit().Execute(ctx, map[string]any{
		"path": full,
		"edits": []any{
			map[string]any{"old_string": "b", "new_string": "B"},
		},
	}); err != nil {
		t.Fatalf("edit whole: %v", err)
	}
	if _, err := writeTool(t, ctx, full, "whole\n", nil); err != nil {
		t.Fatalf("an edit voided a complete view: %v", err)
	}
}

func TestIdenticalPayloadIsNotRefused(t *testing.T) {
	project := guardSetup(t)
	path, original := guardedLines(t, project, 420, "line")
	ctx := sessionScope("s-identical")

	readTool(t, ctx, path, map[string]any{"offset": 61, "limit": 360})
	if _, err := writeTool(t, ctx, path, original, nil); err != nil {
		t.Fatalf("re-writing the identical bytes was refused, though nothing is lost: %v", err)
	}
}

func TestNewFileSkipsTheGuard(t *testing.T) {
	project := guardSetup(t)
	ctx := sessionScope("s-new")
	path := filepath.Join(project, "fresh.txt")

	if _, err := writeTool(t, ctx, path, "created\n", nil); err != nil {
		t.Fatalf("creating a new file was refused: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file not created: %v", err)
	}
}

func TestForceOverwritesFromPartialView(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 420, "line")
	ctx := sessionScope("s-force")

	readTool(t, ctx, path, map[string]any{"offset": 61, "limit": 360})
	out, err := writeTool(t, ctx, path, "forced\n", map[string]any{"force": true})
	if err != nil {
		t.Fatalf("force was refused: %v", err)
	}
	if !strings.Contains(out, "1-60") || !strings.Contains(out, "forced") {
		t.Errorf("result = %q, want it to name the unread lines", out)
	}
	if got, _ := os.ReadFile(path); string(got) != "forced\n" {
		t.Errorf("file = %q, want the payload", got)
	}
}

func TestGuardIsPerSessionAndPerTask(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 420, "line")

	readTool(t, sessionScope("owner"), path, map[string]any{"offset": 61, "limit": 360})

	// Another session, another task label, and a fresh session with no state
	// at all are all "unobserved", which the default mode allows (fail open).
	for name, ctx := range map[string]context.Context{
		"another session": sessionScope("stranger"),
		"another task": types.WithToolCallScope(context.Background(), types.ToolCallScope{
			Session: "owner", Task: "general#7",
		}),
		"a resumed session": types.WithToolCallScope(context.Background(), types.ToolCallScope{}),
	} {
		if _, err := writeTool(t, ctx, path, "other\n", nil); err != nil {
			t.Errorf("%s was judged by another scope's observation: %v", name, err)
		}
	}
}

func TestStaleObservationIsRefusedWithADistinctRemedy(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 10, "old")
	ctx := sessionScope("s-stale")

	readTool(t, ctx, path, nil)
	if err := os.WriteFile(path, []byte("changed elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := writeTool(t, ctx, path, "clobbered\n", nil)
	if err == nil {
		t.Fatal("a write over a file that changed since the read was allowed")
	}
	if !strings.Contains(err.Error(), "changed since this session read it") {
		t.Errorf("error %q does not name the staleness", err)
	}

	readTool(t, ctx, path, nil)
	if _, err := writeTool(t, ctx, path, "clobbered\n", nil); err != nil {
		t.Fatalf("a re-read did not authorise the write: %v", err)
	}
}

func TestRestoreIsNeverGuarded(t *testing.T) {
	project := guardSetup(t)
	path, original := guardedLines(t, project, 420, "line")
	ctx := sessionScope("s-restore")

	readTool(t, ctx, path, map[string]any{"offset": 61, "limit": 360})
	if _, err := writeTool(t, ctx, path, "forced\n", map[string]any{"force": true}); err != nil {
		t.Fatalf("forced write: %v", err)
	}
	call, found, err := LastCall("s-restore")
	if err != nil || !found {
		t.Fatalf("no manifest to restore: found=%v err=%v", found, err)
	}
	// The restore writes bytes this session never read in full. If the guard sat
	// inside writeSandboxed, this would be refused — the check must stay in
	// write_file, where a full-file replacement is the actual operation.
	if _, err := RestoreCall(context.Background(), call); err != nil {
		t.Fatalf("undo was refused by the write guard: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != original {
		t.Error("the restore did not bring the original bytes back")
	}
}

func TestReadRecordedOnlyWhenBytesWereShown(t *testing.T) {
	project := guardSetup(t)
	ctx := sessionScope("s-nothing")

	// An image: read_file refuses to show bytes, so nothing was seen.
	img := filepath.Join(project, "pic.png")
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	if err := os.WriteFile(img, png, 0o644); err != nil {
		t.Fatal(err)
	}
	readTool(t, ctx, img, nil)
	if _, err := writeTool(t, ctx, img, "not a picture\n", nil); err != nil {
		t.Errorf("an image read recorded a view of the file: %v", err)
	}

	// An offset past EOF shows no lines.
	text, _ := guardedLines(t, project, 10, "old")
	readTool(t, ctx, text, map[string]any{"offset": 9999})
	if _, err := writeTool(t, ctx, text, "replaced\n", nil); err != nil {
		t.Errorf("an out-of-range read recorded a view of the file: %v", err)
	}
}

func TestWriteGuardOffIsTodaysBehaviour(t *testing.T) {
	project := guardSetup(t)
	SetWriteGuard(WriteGuardOff)
	path, _ := guardedLines(t, project, 420, "line")
	ctx := sessionScope("s-off")

	readTool(t, ctx, path, map[string]any{"offset": 61, "limit": 360})
	if _, err := writeTool(t, ctx, path, "clobbered\n", nil); err != nil {
		t.Fatalf("write_guard: off still refused: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "clobbered\n" {
		t.Errorf("file = %q, want the payload", got)
	}
}

func TestUnknownGuardModeKeepsTheGuard(t *testing.T) {
	project := guardSetup(t)
	SetWriteGuard("Partialy") // a typo must not disable the check
	path, _ := guardedLines(t, project, 420, "line")
	ctx := sessionScope("s-typo")

	readTool(t, ctx, path, map[string]any{"offset": 61, "limit": 360})
	if _, err := writeTool(t, ctx, path, "clobbered\n", nil); err == nil {
		t.Fatal("an unknown write_guard value disabled the guard")
	}
}

func TestRequireReadRefusesAnUnreadFile(t *testing.T) {
	project := guardSetup(t)
	SetWriteGuard(WriteGuardRequireRead)
	path, _ := guardedLines(t, project, 10, "old")
	ctx := sessionScope("s-strict")

	_, err := writeTool(t, ctx, path, "clobbered\n", nil)
	if err == nil {
		t.Fatal("require_read allowed an overwrite of a file this session never read")
	}
	if !strings.Contains(err.Error(), "has not read it") {
		t.Errorf("error %q does not name the missing read", err)
	}
	readTool(t, ctx, path, nil)
	if _, err := writeTool(t, ctx, path, "clobbered\n", nil); err != nil {
		t.Fatalf("a read did not authorise the write under require_read: %v", err)
	}
}

// TestTruncatedReadDoesNotAuthorizeAFullOverwrite drives the real loop: the
// harness truncates the read result before the model sees it, so the view the
// tool recorded cannot be used to justify a whole-file write (issue #387, D7).
func TestTruncatedReadDoesNotAuthorizeAFullOverwrite(t *testing.T) {
	project := guardSetup(t)
	path, original := guardedLines(t, project, 40, "a fairly long line")
	ctx := types.WithToolCallScope(context.Background(), types.ToolCallScope{Session: "s-loop"})

	previousTokens := agent.TruncMaxTokens
	agent.TruncMaxTokens = 8
	t.Cleanup(func() { agent.TruncMaxTokens = previousTokens })

	llm := agent.NewMockLLM([]agent.MockStep{
		{ToolCalls: []types.ToolCall{{ID: "c1", Name: "read_file", Arguments: `{"path":` + quoteJSON(path) + `}`}}},
		{ToolCalls: []types.ToolCall{{ID: "c2", Name: "write_file", Arguments: `{"path":` + quoteJSON(path) + `,"content":"clobbered\n"}`}}},
		{Content: "done"},
	})
	ag := agent.MockAgent(llm, nil)
	for _, tl := range []Tool{ReadFile(), WriteFile()} {
		tl := tl
		ag.AddTool(agent.Tool{
			Name: tl.Name, Description: tl.Description, Parameters: tl.Parameters,
			Execute: tl.Execute,
		})
	}
	if _, err := ag.Run(ctx, "read then overwrite"); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != original {
		t.Fatalf("a truncated read authorised a full overwrite: file = %q", got)
	}
}

// quoteJSON is a minimal JSON string encoder for the two paths in the mock
// calls. Paths under t.TempDir() are plain ASCII, but escaping keeps the calls
// valid on platforms whose separator or temporary path is not.
func quoteJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// resumeGuardState simulates the process boundary a --resume crosses: the
// session's record is snapshotted, the live store is thrown away, and the record
// is restored the way a new process would restore it (issue #389).
func resumeGuardState(t *testing.T, session string) {
	t.Helper()
	obs := readstate.Snapshot(session)
	if len(obs) == 0 {
		t.Fatalf("nothing to resume for %s: the read was never recorded", session)
	}
	readstate.Reset()
	readstate.Restore(session, obs)
}

func TestWriteAfterResumeIsAllowed(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 10, "old")
	ctx := sessionScope("s-resume")

	readTool(t, ctx, path, nil)
	resumeGuardState(t, "s-resume")

	if _, err := writeTool(t, ctx, path, "replaced\n", nil); err != nil {
		t.Fatalf("a complete view did not survive the resume: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "replaced\n" {
		t.Errorf("file = %q, want the payload", got)
	}
}

func TestPartialViewAfterResumeStillRefuses(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 420, "line")
	ctx := sessionScope("s-resume-partial")

	readTool(t, ctx, path, map[string]any{"offset": 61, "limit": 360})
	resumeGuardState(t, "s-resume-partial")

	_, err := writeTool(t, ctx, path, "clobbered\n", nil)
	if err == nil {
		t.Fatal("a windowed view survived the resume as a full one")
	}
	if !strings.Contains(err.Error(), "lines 1-60") {
		t.Errorf("error %q does not name the uncovered lines", err)
	}
}

func TestAChangedFileAfterResumeIsStale(t *testing.T) {
	project := guardSetup(t)
	path, _ := guardedLines(t, project, 10, "old")
	ctx := sessionScope("s-resume-stale")

	readTool(t, ctx, path, nil)
	resumeGuardState(t, "s-resume-stale")
	if err := os.WriteFile(path, []byte("changed while away\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := writeTool(t, ctx, path, "clobbered\n", nil)
	if err == nil {
		t.Fatal("a resumed observation authorised an overwrite of bytes it never described")
	}
	if !strings.Contains(err.Error(), "changed since this session read it") {
		t.Errorf("error %q does not name the staleness", err)
	}
}
