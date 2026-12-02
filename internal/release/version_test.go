package main

import (
	"strings"
	"testing"
	"testing/fstest"
)

func tree(changelog, readme string) fstest.MapFS {
	return fstest.MapFS{
		"CHANGELOG.md": {Data: []byte(changelog)},
		"README.md":    {Data: []byte(readme)},
	}
}

const badgeV8 = `<img src="https://img.shields.io/badge/TinyCode-v0.0.8-%23FFD700" alt="TinyCode v0.0.8"/>`

// TestCheckVersionAcceptsAConsistentTree is the passing case: both statements and
// the newest changelog section name the tag.
func TestCheckVersionAcceptsAConsistentTree(t *testing.T) {
	problems, err := CheckVersion(tree("## Unreleased\n\n### next\n\n## v0.0.8 — 2026-12-02\n\nbody\n", badgeV8), "v0.0.8")
	if err != nil {
		t.Fatalf("CheckVersion: %v", err)
	}
	if len(problems) != 0 {
		t.Fatalf("problems = %v", problems)
	}
}

// TestCheckVersionCatchesTheBadgeThatShipped: v0.0.8 went out with a v0.0.7 badge,
// which is exactly the drift this gate exists to stop.
func TestCheckVersionCatchesTheBadgeThatShipped(t *testing.T) {
	readme := strings.ReplaceAll(badgeV8, "v0.0.8", "v0.0.7")
	problems, err := CheckVersion(tree("## v0.0.8 — 2026-12-02\n\nbody\n", readme), "v0.0.8")
	if err != nil {
		t.Fatalf("CheckVersion: %v", err)
	}
	if len(problems) != 2 {
		t.Fatalf("problems = %v, want one per badge occurrence", problems)
	}
	for _, p := range problems {
		if !strings.Contains(p, "README.md") || !strings.Contains(p, "v0.0.7") || !strings.Contains(p, "v0.0.8") {
			t.Errorf("unhelpful problem: %q", p)
		}
	}
}

// TestCheckVersionRequiresTheTagToBeTheNewestSection: a tag for an older version
// would publish a page that does not describe it.
func TestCheckVersionRequiresTheTagToBeTheNewestSection(t *testing.T) {
	problems, err := CheckVersion(tree("## v0.1.0 — 2026-12-20\n\nthe new one\n\n## v0.0.8 — 2026-12-02\n\nold\n", badgeV8), "v0.0.8")
	if err != nil {
		t.Fatalf("CheckVersion: %v", err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "newest release section") {
		t.Fatalf("problems = %v", problems)
	}
}

// TestCheckVersionTreatsAMissingClaimAsDrift: a claim that stops matching is as
// broken as one that disagrees, because the file no longer says what it said.
func TestCheckVersionTreatsAMissingClaimAsDrift(t *testing.T) {
	problems, err := CheckVersion(tree("## v0.0.8 — 2026-12-02\n\nbody\n", "# README without a badge\n"), "v0.0.8")
	if err != nil {
		t.Fatalf("CheckVersion: %v", err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "not found") {
		t.Fatalf("problems = %v", problems)
	}
}

// TestCheckVersionNeedsTheChangelog: without it there is nothing to compare, and a
// missing file must not read as a pass.
func TestCheckVersionNeedsTheChangelog(t *testing.T) {
	if _, err := CheckVersion(tree("", badgeV8), "v0.0.8"); err != nil {
		// CHANGELOG.md exists but is empty: that is a drift, not an error.
		t.Fatalf("empty changelog should be a problem, got error %v", err)
	}
	fsys := fstest.MapFS{"README.md": {Data: []byte(badgeV8)}}
	if _, err := CheckVersion(fsys, "v0.0.8"); err == nil {
		t.Fatal("CheckVersion passed without a changelog")
	}
}
