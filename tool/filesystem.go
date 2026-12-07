package tool

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yusiwen/tinycode/internal/readstate"
	"github.com/yusiwen/tinycode/lsp"
	"github.com/yusiwen/tinycode/tlog"
	"github.com/yusiwen/tinycode/types"
)

// ReadFile returns a Tool that reads file contents.
func ReadFile() Tool {
	return Tool{
		Name:        "read_file",
		Description: "Read the contents of a file. Returns file content with line numbers. Truncated to 2000 lines if the file is larger. Use offset to read beyond the 2000-line limit (e.g., offset=2001 reads from line 2001), and limit to control how many lines to return.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Absolute or relative path to the file",
				},
				"offset": map[string]any{
					"type":        "integer",
					"description": "Starting line number (1-based). Use this to read beyond the 2000-line truncation limit. Default: 1.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "Maximum number of lines to return (default: 2000, max: 2000).",
				},
			},
			"required": []string{"path"},
		},
		Execute: func(ctx context.Context, args map[string]any) (string, error) {
			path, _ := args["path"].(string)
			if path == "" {
				return "", fmt.Errorf("path is required")
			}

			// Layer 2: Path restriction check (with Pattern C interactive prompt).
			// All I/O uses the resolved path returned by the gate.
			safePath, denied, err := CheckPathAccess(ctx, path)
			if err != nil {
				return "", err
			}
			if denied != "" {
				return denied, nil
			}

			data, err := readSandboxed(ctx, safePath)
			if err != nil {
				return "", fmt.Errorf("read %s: %w", path, err)
			}

			// A picture is not text: reading its bytes as lines fills the model's
			// context with mojibake. The attachment path is the one that works
			// (roadmap D1), so the refusal names it instead of pretending.
			if mediaType := http.DetectContentType(data); types.IsImageMediaType(mediaType) {
				return fmt.Sprintf("=== %s is an image (%s, %d bytes) ===\n"+
					"read_file returns text only. To show it to the model, attach it: "+
					"`/image %s` in the TUI, or `tinycode --image %s \"...\"` on the command line.",
					path, mediaType, len(data), path, path), nil
			}

			const maxLines = 2000
			lines := strings.Split(string(data), "\n")
			totalLines := len(lines)

			startLine := 1
			if offset, ok := args["offset"].(float64); ok && offset > 1 {
				startLine = int(offset)
			}

			readLimit := maxLines
			if l, ok := args["limit"].(float64); ok && l > 0 {
				readLimit = int(l)
				if readLimit > maxLines {
					readLimit = maxLines
				}
			}

			// Convert from 1-based to 0-based slice indices
			startIdx := startLine - 1
			if startIdx >= totalLines {
				return fmt.Sprintf("=== %s (requested offset %d but file has only %d lines) ===\n", path, startLine, totalLines), nil
			}

			endIdx := startIdx + readLimit
			if endIdx > totalLines {
				endIdx = totalLines
			}

			slice := lines[startIdx:endIdx]
			actualLines := len(slice)

			// What the model was actually shown, so a later full-file write can
			// tell a complete view from a window (issue #387). The checksum is
			// of the whole file: a window is still evidence about this version.
			// The window is counted the guard's way, without the empty element a
			// trailing newline leaves in `lines`.
			if guardTotal := lineCount(string(data)); guardTotal >= 1 {
				end := startLine + actualLines - 1
				if end > guardTotal {
					end = guardTotal
				}
				readstate.Note(ctx, path, readstate.Sum(data), startLine, end, guardTotal)
			}

			var sb strings.Builder
			if startLine == 1 && actualLines == totalLines {
				sb.WriteString(fmt.Sprintf("=== %s (%d lines) ===\n", path, totalLines))
			} else {
				sb.WriteString(fmt.Sprintf("=== %s (%d lines, showing %d-%d) ===\n", path, totalLines, startLine, startLine+actualLines-1))
			}
			for i, line := range slice {
				sb.WriteString(fmt.Sprintf("%5d| %s\n", startLine+i, line))
			}
			if endIdx < totalLines {
				sb.WriteString(fmt.Sprintf("... (truncated, file has %d lines total; use offset=%d to read more)\n", totalLines, endIdx+1))
			}

			tlog.Debug("fs.read", "done", "file", path, "lines", actualLines, "total", totalLines, "offset", startLine)

			// LSP warmup (fire-and-forget, non-blocking). The bytes come from the
			// sandboxed read above, so nothing re-opens the path (issue #7 S2).
			// Initialised, not IsAvailable: the point of a warmup is to start the
			// server, and IsAvailable is only true once it already exists — gating on it
			// meant no file operation could ever start one (issue #111). lazyStart itself
			// refuses languages it has no server for.
			if lsp.Initialised() {
				warmup := string(data)
				go lsp.SyncFile(path, warmup, false)
			}

			return sb.String(), nil
		},
	}
}

// WriteFile returns a Tool that writes content to a file.
func WriteFile() Tool {
	return Tool{
		Name:        "write_file",
		Description: "Write content to a file. Creates parent directories if needed. Read an existing file before replacing it: an overwrite built from a partial read loses the lines you did not see, and is refused.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Absolute or relative path to the file",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "Full content to write",
				},
				"force": map[string]any{
					"type":        "boolean",
					"description": "Overwrite even if this session has not read the whole file. Every unread line is discarded, and the result says so. Use only when the intent is a wholesale replacement.",
				},
			},
			"required": []string{"path", "content"},
		},
		Execute: func(ctx context.Context, args map[string]any) (string, error) {
			path, _ := args["path"].(string)
			content, _ := args["content"].(string)
			force, _ := args["force"].(bool)
			if path == "" {
				return "", fmt.Errorf("path is required")
			}

			// Layer 2: Path restriction check (with Pattern C interactive prompt).
			// All I/O uses the resolved path returned by the gate.
			safePath, denied, err := CheckPathAccess(ctx, path)
			if err != nil {
				return "", err
			}
			if denied != "" {
				return denied, nil
			}

			// The write guard (issue #387) sits after the fence, because its
			// verdict needs the target's current bytes read through that fence,
			// and before every write: a refused call must leave no pre-image, no
			// baseline and no manifest behind.
			check, err := guardOverwrite(ctx, safePath, path, []byte(content), force)
			if err != nil {
				return "", err
			}

			if lsp.IsAvailable() {
				// Snapshot baseline BEFORE write, from the pre-write bytes read
				// through the sandbox. A file that does not exist yet has no
				// baseline, which is what a failed read means here.
				if previous, readErr := readSandboxed(ctx, safePath); readErr == nil {
					lsp.SnapshotBaseline(safePath, string(previous))
				}
			}

			if err := os.MkdirAll(filepath.Dir(safePath), 0755); err != nil {
				return "", fmt.Errorf("mkdir: %w", err)
			}

			if err := writeSandboxed(ctx, safePath, []byte(content), 0644); err != nil {
				return "", fmt.Errorf("write %s: %w", path, err)
			}

			// The write is this session's own view of the file from here on —
			// it just produced every byte of it — so a second write needs no
			// re-read in between.
			readstate.NoteComplete(ctx, path, readstate.Sum([]byte(content)), lineCount(content))

			result := fmt.Sprintf("Wrote %d bytes to %s%s%s", len(content), path, containmentNote(), forcedLoss(check))
			tlog.Info("fs.write", "done", "file", path, "bytes", len(content))

			// LSP diagnostics: only new errors introduced by this edit
			if lsp.IsAvailable() {
				if newDiags := lsp.GetNewDiagnostics(safePath, content); len(newDiags) > 0 {
					result += lsp.FormatDiagnostics(path, newDiags)
				}
			}

			return result, nil
		},
	}
}

// SearchFiles returns a Tool that searches file contents.
// Uses a priority ladder: ripgrep (fastest) → grep (universal on Linux) → Go native (portable).
func SearchFiles() Tool {
	return Tool{
		Name:        "search_files",
		Description: "Search for text patterns in files. Supports regex. Returns matching lines with file paths and line numbers. Searches recursively.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pattern": map[string]any{
					"type":        "string",
					"description": "Regex pattern to search for",
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Directory or file to search in (default: current directory)",
				},
				"file_glob": map[string]any{
					"type":        "string",
					"description": "File pattern to filter (e.g. *.go, *.py, *.md)",
				},
			},
			"required": []string{"pattern"},
		},
		Execute: func(ctx context.Context, args map[string]any) (string, error) {
			pattern, _ := args["pattern"].(string)
			if pattern == "" {
				return "", fmt.Errorf("pattern is required")
			}

			searchPath := "."
			if p, ok := args["path"].(string); ok && p != "" {
				searchPath = p
			}

			// Layer 2: searching reads file contents, so the search root must
			// respect the path sandbox like read_file does.
			safePath, denied, err := CheckPathAccess(ctx, searchPath)
			if err != nil {
				return "", err
			}
			if denied != "" {
				return denied, nil
			}
			searchPath = safePath

			glob, _ := args["file_glob"].(string)

			// Priority ladder: rg → grep → Go native. A tool that is installed but
			// fails (a broken shim, a missing flag, a permission problem) falls
			// through to the next rung instead of failing the search: the portable
			// implementation is always available and is what the caller wants when
			// the fast one cannot run (issue #4). A cancelled context stops the
			// ladder rather than retrying every rung against a dead context.
			type searcher struct {
				name string
				run  func() (string, error)
			}
			var ladder []searcher
			if isAvailable("rg") {
				ladder = append(ladder, searcher{"rg", func() (string, error) {
					return searchWithRG(ctx, pattern, searchPath, glob)
				}})
			}
			if isAvailable("grep") {
				ladder = append(ladder, searcher{"grep", func() (string, error) {
					return searchWithGrep(ctx, pattern, searchPath, glob)
				}})
			}
			ladder = append(ladder, searcher{"go-native", func() (string, error) {
				return searchGoNative(ctx, pattern, searchPath, glob)
			}})

			var searchResult string
			var searchErr error
			for i, s := range ladder {
				searchResult, searchErr = s.run()
				if searchErr == nil {
					break
				}
				if i == len(ladder)-1 || ctx.Err() != nil {
					return searchResult, searchErr
				}
				tlog.Warn("fs.search", "fallback", "tool", s.name, "error", searchErr.Error())
			}
			if searchErr != nil {
				return searchResult, searchErr
			}
			tlog.Debug("fs.search", "done", "pattern", pattern, "path", searchPath, "result_len", len(searchResult))
			return searchResult, nil
		},
	}
}

// isAvailable checks if a command exists in PATH.
func isAvailable(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// searchRungFailure decides what a rung that failed means for the search. Exit
// 1 with nothing on stderr is the tool's own "searched, nothing matched", and
// the ladder takes it as the answer. Exit 1 *with* stderr is not: a wrapper
// that cannot run reports its reason there and exits 1 as well (mise's rg shim
// under a redirected HOME does exactly that), so reading it as "no matches"
// stopped the ladder on a rung that never searched (issue #400). Anything else
// is a plain failure.
func searchRungFailure(tool string, err error, stderr string) (string, error) {
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 && stderr == "" {
		return "No matches found.", nil
	}
	return "", fmt.Errorf("%s failed: %w\n%s", tool, err, stderr)
}

// searchWithRG uses ripgrep (fastest).
func searchWithRG(ctx context.Context, pattern, searchPath, glob string) (string, error) {
	args := []string{"--line-number", "--heading", "--color", "never"}
	if glob != "" {
		args = append(args, "--glob", glob)
	}
	args = append(args, pattern, searchPath)

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "rg", args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		return searchRungFailure("rg", err, stderr.String())
	}

	if stdout.Len() == 0 {
		return "No matches found.", nil
	}
	return strings.TrimSpace(stdout.String()), nil
}

// searchWithGrep uses grep -rn (universal on Linux).
func searchWithGrep(ctx context.Context, pattern, searchPath, glob string) (string, error) {
	// If a file glob is specified, we need to use --include
	args := []string{"-rn", "--color=never"}
	if glob != "" {
		args = append(args, "--include", glob)
	}
	args = append(args, pattern, searchPath)

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "grep", args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		return searchRungFailure("grep", err, stderr.String())
	}

	if stdout.Len() == 0 {
		return "No matches found.", nil
	}
	return strings.TrimSpace(stdout.String()), nil
}

// searchGoNative is the portable fallback using Go stdlib.
func searchGoNative(ctx context.Context, pattern, searchPath, glob string) (string, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("invalid regex %q: %w", pattern, err)
	}

	var globRe *regexp.Regexp
	if glob != "" {
		// Convert glob (e.g. *.go) to regex
		globPattern := strings.ReplaceAll(glob, ".", "\\.")
		globPattern = strings.ReplaceAll(globPattern, "*", ".*")
		globRe, err = regexp.Compile("^" + globPattern + "$")
		if err != nil {
			return "", fmt.Errorf("invalid glob %q: %w", glob, err)
		}
	}

	var sb strings.Builder
	matchCount := 0
	fileCount := 0

	err = filepath.Walk(searchPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // skip inaccessible files
		}
		if info.IsDir() {
			// Skip hidden directories
			if strings.HasPrefix(info.Name(), ".") && info.Name() != "." {
				return filepath.SkipDir
			}
			return nil
		}

		// Skip hidden files
		if strings.HasPrefix(info.Name(), ".") {
			return nil
		}

		// Apply file glob filter
		if globRe != nil && !globRe.MatchString(info.Name()) {
			return nil
		}

		// Skip binary files by checking first few bytes
		isBinary := false
		if f, err := os.Open(path); err == nil {
			buf := make([]byte, 512)
			n, _ := f.Read(buf)
			f.Close()
			isBinary = hasNullByte(buf[:n])
		}
		if isBinary {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		// Close per file: a defer inside the walk callback would keep every
		// visited file open until the whole walk finishes.
		scanner := bufio.NewScanner(f)
		lineNum := 0
		fileMatches := 0
		for scanner.Scan() {
			lineNum++
			line := scanner.Text()
			if re.MatchString(line) {
				if fileMatches == 0 {
					sb.WriteString(fmt.Sprintf("%s\n", path))
					fileCount++
				}
				sb.WriteString(fmt.Sprintf("%d:%s\n", lineNum, line))
				fileMatches++
				matchCount++
			}
		}
		f.Close()

		return nil
	})

	if err != nil {
		return "", fmt.Errorf("walk failed: %w", err)
	}

	if matchCount == 0 {
		return "No matches found.", nil
	}

	summary := fmt.Sprintf("Found %d matches in %d files:\n\n", matchCount, fileCount)
	return summary + strings.TrimSpace(sb.String()), nil
}

// hasNullByte checks if a byte slice contains a null byte (binary file heuristic).
func hasNullByte(buf []byte) bool {
	for _, b := range buf {
		if b == 0 {
			return true
		}
	}
	return false
}
