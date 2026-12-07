package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const fakeSearcherEnv = "TINYCODE_FAKE_SEARCHER"

// TestMain gives the searcher tests a `rg` and a `grep` that fail on demand.
//
// They need two exit statuses that a real tool will not produce on request: exit
// 1 with a reason on stderr — the shape a wrapper that cannot run has, and what
// mise's rg shim does under a redirected HOME — and exit 1 with nothing on
// stderr, which is the tools' own "searched, nothing matched". A shell script
// would do on Unix, but the exit status is what the test is about and the suite
// runs on Windows too, so the fake is the test binary itself: copied into a
// temporary PATH entry under the tool's name and re-executed, where this hook
// answers with the selected behaviour. No shell and no `.bat` resolution rules;
// the same status on every platform.
func TestMain(m *testing.M) {
	switch os.Getenv(fakeSearcherEnv) {
	case "":
		os.Exit(m.Run())
	case "exit1-stderr":
		fmt.Fprintln(os.Stderr, "fake searcher: cannot read its configuration")
		os.Exit(1)
	case "exit1-silent":
		os.Exit(1)
	default:
		fmt.Fprintf(os.Stderr, "unknown %s mode %q\n", fakeSearcherEnv, os.Getenv(fakeSearcherEnv))
		os.Exit(2)
	}
}

// fakeSearcher installs the test binary as `name` on a PATH of its own and
// selects the behaviour TestMain implements for it.
func fakeSearcher(t *testing.T, name, mode string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("locate the test binary: %v", err)
	}
	content, err := os.ReadFile(self)
	if err != nil {
		t.Fatalf("read the test binary: %v", err)
	}
	dir := t.TempDir()
	fileName := name
	if runtime.GOOS == "windows" {
		fileName += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, fileName), content, 0o755); err != nil {
		t.Fatalf("install the fake %s: %v", name, err)
	}
	t.Setenv("PATH", dir)
	t.Setenv(fakeSearcherEnv, mode)
}
