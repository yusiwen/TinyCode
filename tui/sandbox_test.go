package tui

import (
	"strings"
	"testing"

	"github.com/yusiwen/tinycode/tool"
)

// TestSandboxReportStatesTheCachePolicy is the "state it where a user meets it"
// half of issue #166: a grant nobody chose by hand has to be explained where it
// is visible, or the only way to learn why a toolchain's cache is writable — or
// why a cold `go mod download` failed — is to read the source.
func TestSandboxReportStatesTheCachePolicy(t *testing.T) {
	report := sandboxReport()

	for _, want := range []string{
		"writable roots:",             // the set itself
		"toolchain caches:",           // what grants the caches inside it
		"sandbox.allowed_path_grants", // the key that grants one more
		"~/.tinycode/config.json",     // and the file a project may not extend it from
		"checkpoints:",                // what can be undone, and where it lives (issue #234)
		"not captured:",               // and the half a user would otherwise assume
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the /sandbox report does not mention %q:\n%s", want, report)
		}
	}
}

// TestSandboxReportNamesTheTier: the tier is what a command runs *under*, and a
// host that cannot do the configured tier has to say so where /sandbox reads
// (roadmap C6).
func TestSandboxReportNamesTheTier(t *testing.T) {
	report := sandboxReport()
	if !strings.Contains(report, "tier:") {
		t.Fatalf("the report has no tier line:\n%s", report)
	}
	if !strings.Contains(report, "kernel") {
		t.Fatalf("the default tier is not named:\n%s", report)
	}
}

// TestSandboxReportNamesTheWriteGuard: the guard decides whether a whole-file
// overwrite needs a read first, so a posture report that omits it misleads — in
// the `off` direction most of all (issue #391).
func TestSandboxReportNamesTheWriteGuard(t *testing.T) {
	t.Cleanup(func() { tool.SetWriteGuard(tool.WriteGuardPartial) })
	for _, tc := range []struct{ mode, want string }{
		{tool.WriteGuardOff, "write guard: off"},
		{tool.WriteGuardPartial, "write guard: partial"},
		{tool.WriteGuardRequireRead, "write guard: require_read"},
	} {
		tool.SetWriteGuard(tc.mode)
		if report := sandboxReport(); !strings.Contains(report, tc.want) {
			t.Errorf("mode %q: the report has no %q:\n%s", tc.mode, tc.want, report)
		}
	}
}

// TestSandboxReportOffIsNotSilent is the direction that matters: `off` is where
// a missing line reads as reassurance about a write that has no guard at all.
func TestSandboxReportOffIsNotSilent(t *testing.T) {
	t.Cleanup(func() { tool.SetWriteGuard(tool.WriteGuardPartial) })
	tool.SetWriteGuard(tool.WriteGuardOff)
	if report := sandboxReport(); !strings.Contains(report, "needs no read") {
		t.Fatalf("the off mode does not say a write needs no read:\n%s", report)
	}
}
