package serve

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// auditLog is the append-only record of what the service did and who asked: one
// JSON object per line. It is a file rather than a memory buffer because the
// question it answers ("which client started or cancelled what, and what was
// refused") is asked after the fact (issue #418).
type auditLog struct {
	mu   sync.Mutex
	file *os.File
	now  func() time.Time
}

// openAuditLog opens (or creates) the log with mode 0600. An audit log that
// cannot be opened fails the start: a service that accepts remote callers
// without being able to say who they were is not one to run.
func openAuditLog(path string, now func() time.Time) (*auditLog, error) {
	if path == "" {
		return nil, fmt.Errorf("serve: an audit log path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("serve: audit directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("serve: audit log: %w", err)
	}
	return &auditLog{file: file, now: now}, nil
}

// record appends one entry. A write failure is returned to the caller so a
// request that cannot be recorded is not silently served as if it had been; the
// handlers log it and continue, because losing the record must not take the run
// down mid-stream.
func (a *auditLog) record(fields map[string]any) error {
	entry := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		entry[key] = value
	}
	entry["ts"] = a.now().UTC().Format(time.RFC3339Nano)
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file == nil {
		// Closed by shutdown; a late entry is dropped rather than reviving the
		// handle.
		return fmt.Errorf("serve: audit log is closed")
	}
	if _, err := a.file.Write(append(raw, '\n')); err != nil {
		return fmt.Errorf("serve: write audit entry: %w", err)
	}
	return nil
}

// Close is idempotent: the command closes it on the way out, and a run that
// finishes during shutdown may still try to record.
func (a *auditLog) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file == nil {
		return nil
	}
	err := a.file.Close()
	a.file = nil
	return err
}

// DefaultAuditPath is the audit log's home beside the configuration, the same
// place the token lives: <session-dir>/../serve.audit.jsonl.
func DefaultAuditPath(sessionDir string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(sessionDir)), "serve.audit.jsonl")
}
