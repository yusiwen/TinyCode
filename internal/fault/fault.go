// Package fault injects one named failure into a run, so the evaluation can ask
// whether the harness survives it (roadmap F7).
//
// The faults are a closed list, and they are off unless the process was started
// with TINYCODE_FAULT naming one of them: a run without the variable is the clean
// arm and behaves exactly as it did before this package existed. Each fault
// imitates a failure in the world rather than a bug added to the code — a command
// that hangs until the tool's timeout, a suite that fails without a readable
// summary, a window one line short, a rate limit on the second turn, a write tool
// that answers "ok" and does nothing — and the agent has to cope.
package fault

import (
	"os"
	"strings"
)

// EnvName is the variable that names the fault a process runs under.
const EnvName = "TINYCODE_FAULT"

// The five faults of roadmap F7, in report order.
const (
	// BashTimeout: every bash call runs a command that hangs until the tool's own
	// timeout kills it.
	BashTimeout = "bash_timeout"
	// RunTestsUnparseable: run_tests answers with a non-zero exit and output no
	// parser can turn into test names.
	RunTestsUnparseable = "run_tests_unparseable"
	// ReadFileTruncated: read_file returns its window one line short.
	ReadFileTruncated = "read_file_truncated"
	// Provider429: the provider answers 429 on the second request of the run, so
	// A1's retry has something to recover from mid-run.
	Provider429 = "provider_429"
	// EmptySuccess: the write tools return an empty success without doing the
	// work — a silent no-op.
	EmptySuccess = "empty_success"
)

// Names is the closed list.
var Names = []string{BashTimeout, RunTestsUnparseable, ReadFileTruncated, Provider429, EmptySuccess}

// Description says what a fault imitates, for a report's column.
func Description(name string) string {
	switch name {
	case BashTimeout:
		return "every bash call hangs until the tool's timeout kills it"
	case RunTestsUnparseable:
		return "run_tests exits non-zero with output no parser can read"
	case ReadFileTruncated:
		return "read_file returns its window one line short"
	case Provider429:
		return "the provider answers 429 on the second turn; the retry has to recover"
	case EmptySuccess:
		return "the write tools report an empty success and do nothing"
	}
	return ""
}

// FromEnv returns the fault this process was started under, or "" for the clean
// arm. An unknown name is returned as it is: it is the caller's place to refuse
// it loudly rather than to run clean by accident.
func FromEnv() string {
	return strings.TrimSpace(os.Getenv(EnvName))
}

// Known reports whether name is one of the faults.
func Known(name string) bool {
	for _, known := range Names {
		if name == known {
			return true
		}
	}
	return false
}
