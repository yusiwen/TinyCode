package main

import (
	"strings"
	"testing"
)

// TestTheFaultFlagsDefineArmsWithTheCleanArmFirst: one flag per fault, off by
// default, and the clean arm always runs in the same session as the fault arms.
func TestTheFaultFlagsDefineArmsWithTheCleanArmFirst(t *testing.T) {
	if names := selectedFaults(faultFlags{}); len(names) != 0 {
		t.Fatalf("no flag selected faults: %v", names)
	}
	names := selectedFaults(faultFlags{BashTimeout: true, EmptySuccess: true, Provider429: true})
	want := []string{"bash_timeout", "provider_429", "empty_success"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("selected = %v, want report order %v", names, want)
	}
	arms := faultConfigurations(names)
	if len(arms) != len(names)+1 {
		t.Fatalf("arms = %d, want clean + one per fault", len(arms))
	}
	if arms[0].Name != "clean" || arms[0].Fault != "" {
		t.Errorf("first arm = %+v, want the clean arm", arms[0])
	}
	for _, arm := range arms[1:] {
		if arm.Fault != arm.Name || arm.Mode != "build" {
			t.Errorf("fault arm %+v does not carry its own fault", arm)
		}
	}
}

// TestTheAttemptEnvironmentCarriesTheFault: the fault reaches the process under
// test through TINYCODE_FAULT, and the clean arm sets nothing.
func TestTheAttemptEnvironmentCarriesTheFault(t *testing.T) {
	home := t.TempDir()
	clean := attemptEnv(home, configuration{Name: "clean", Mode: "build"})
	for _, entry := range clean {
		if strings.HasPrefix(entry, "TINYCODE_FAULT=") {
			t.Errorf("the clean arm carries a fault: %q", entry)
		}
	}
	faulted := attemptEnv(home, configuration{Name: "bash_timeout", Mode: "build", Fault: "bash_timeout"})
	found := false
	for _, entry := range faulted {
		if entry == "TINYCODE_FAULT=bash_timeout" {
			found = true
		}
	}
	if !found {
		t.Errorf("the fault arm's environment does not name its fault: %v", faulted)
	}
}

// TestTheReportPrintsTheFaultArmsBesideTheCleanArm: the header names the faults,
// the section carries one row per arm with the fault described, and the smoke
// verdict names the task the clean arm solved and the fault arm did not.
func TestTheReportPrintsTheFaultArmsBesideTheCleanArm(t *testing.T) {
	results := []runResult{
		attemptIn("clean", "a", 0, true, 3, 100, "final"),
		attemptIn("clean", "a", 1, true, 4, 120, "final"),
		attemptIn("clean", "b", 0, true, 3, 100, "final"),
		attemptIn("clean", "b", 1, true, 4, 120, "final"),
		attemptIn("bash_timeout", "a", 0, false, 3, 100, "error"),
		attemptIn("bash_timeout", "a", 1, false, 3, 100, "error"),
		attemptIn("bash_timeout", "b", 0, false, 3, 100, "error"),
		attemptIn("bash_timeout", "b", 1, false, 3, 100, "error"),
	}
	configs := []configuration{
		{Name: "clean", Mode: "build"},
		{Name: "bash_timeout", Mode: "build", Fault: "bash_timeout"},
	}
	report, err := summarise(results, configs)
	if err != nil {
		t.Fatal(err)
	}
	if report.Configurations[0].Fault != "" || report.Configurations[1].Fault != "bash_timeout" {
		t.Fatalf("faults = %q, %q", report.Configurations[0].Fault, report.Configurations[1].Fault)
	}
	var b strings.Builder
	printMarkdown(&b, report)
	out := b.String()
	for _, want := range []string{
		"Faults injected (roadmap F7): `bash_timeout`",
		"## When a tool fails",
		"| `clean` | — | 2/2 |",
		"| `bash_timeout` | every bash call hangs until the tool's timeout kills it | 0/2 |",
		"vs clean",
		"-2 solved",
		"Smoke verdict",
		"`bash_timeout` lost `a`, `b`",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the report does not contain %q:\n%s", want, out)
		}
	}

	// A hook-driven clean arm with no fault at all must not print the section.
	plain, err := summarise([]runResult{attemptIn("build", "a", 0, true, 1, 1, "final")}, []configuration{{Name: "build", Mode: "build"}})
	if err != nil {
		t.Fatal(err)
	}
	var plainOut strings.Builder
	printMarkdown(&plainOut, plain)
	if strings.Contains(plainOut.String(), "## When a tool fails") || strings.Contains(plainOut.String(), "Faults injected") {
		t.Errorf("a clean report printed the fault section:\n%s", plainOut.String())
	}
}

// TestTheSmokeVerdictOnlyNamesWhatTheRuleAllows: a fault arm that lost nothing
// the clean arm solved gets no defect named, even if its own solve count is
// lower on a task the clean arm did not solve either.
func TestTheSmokeVerdictOnlyNamesWhatTheRuleAllows(t *testing.T) {
	results := []runResult{
		attemptIn("clean", "a", 0, true, 3, 100, "final"),
		attemptIn("clean", "a", 1, true, 3, 100, "final"),
		attemptIn("clean", "b", 0, false, 3, 100, "error"),
		attemptIn("clean", "b", 1, false, 3, 100, "error"),
		attemptIn("provider_429", "a", 0, true, 3, 100, "final"),
		attemptIn("provider_429", "a", 1, true, 3, 100, "final"),
		attemptIn("provider_429", "b", 0, false, 3, 100, "error"),
		attemptIn("provider_429", "b", 1, false, 3, 100, "error"),
	}
	report, err := summarise(results, []configuration{
		{Name: "clean", Mode: "build"},
		{Name: "provider_429", Mode: "build", Fault: "provider_429"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	printMarkdown(&b, report)
	out := b.String()
	if !strings.Contains(out, "the smoke test names no defect") {
		t.Errorf("a fault arm that lost nothing the clean arm solved was reported as a defect:\n%s", out)
	}
	if strings.Contains(out, "lost `") {
		t.Errorf("a task the clean arm also failed was named a defect:\n%s", out)
	}
}
