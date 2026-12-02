package main

import (
	"strings"
	"testing"
)

const sample = `# Changelog

## Unreleased

Nothing has landed since v0.0.8.

## v0.0.8 — 2026-12-02

<!-- release-notes:start -->
### Highlights

- one
- two
<!-- release-notes:end -->

### The full entry

The detail a reader opens the file for.

## v0.0.7 — 2026-10-01

### An older entry
`

// TestNotesPrefersTheMarkedBlock is the property the release page depends on: the
// summary is published, the full list stays in the file.
func TestNotesPrefersTheMarkedBlock(t *testing.T) {
	notes, err := Notes([]byte(sample), "v0.0.8")
	if err != nil {
		t.Fatalf("Notes: %v", err)
	}
	if !strings.Contains(notes, "### Highlights") || !strings.Contains(notes, "- two") {
		t.Errorf("notes do not carry the marked block:\n%s", notes)
	}
	if strings.Contains(notes, "The full entry") || strings.Contains(notes, "release-notes:") {
		t.Errorf("notes carry text outside the markers:\n%s", notes)
	}
}

// TestNotesFallsBackToTheWholeSection: a section written before the markers existed
// is still publishable, which is what makes the convention additive.
func TestNotesFallsBackToTheWholeSection(t *testing.T) {
	notes, err := Notes([]byte(sample), "v0.0.7")
	if err != nil {
		t.Fatalf("Notes: %v", err)
	}
	if strings.TrimSpace(notes) != "### An older entry" {
		t.Errorf("notes = %q", notes)
	}
}

// TestNotesDoesNotConfuseAVersionWithItsPrefix: the section boundary is a heading,
// and v0.0.80's heading is not v0.0.8's.
func TestNotesDoesNotConfuseAVersionWithItsPrefix(t *testing.T) {
	changelog := "## v0.0.80 — later\n\nwrong section\n\n## v0.0.8 — earlier\n\nright section\n"
	notes, err := Notes([]byte(changelog), "v0.0.8")
	if err != nil {
		t.Fatalf("Notes: %v", err)
	}
	if !strings.Contains(notes, "right section") || strings.Contains(notes, "wrong section") {
		t.Errorf("notes = %q", notes)
	}
}

// TestNotesAcceptsTheWorkflowForm: the workflow hands over refs/tags/v0.0.8 when it
// passes GITHUB_REF, so the prefix is stripped rather than silently not matching.
func TestNotesAcceptsTheWorkflowForm(t *testing.T) {
	for _, version := range []string{"v0.0.8", "refs/tags/v0.0.8", " v0.0.8 "} {
		notes, err := Notes([]byte(sample), version)
		if err != nil {
			t.Fatalf("Notes(%q): %v", version, err)
		}
		if !strings.Contains(notes, "### Highlights") {
			t.Errorf("Notes(%q) = %q", version, notes)
		}
	}
}

// TestNotesRefusesAMissingVersion: a tag with no changelog section must fail the
// release rather than publish an empty page.
func TestNotesRefusesAMissingVersion(t *testing.T) {
	if _, err := Notes([]byte(sample), "v9.9.9"); err == nil {
		t.Fatal("Notes accepted a version with no section")
	}
	if _, err := Notes([]byte(sample), ""); err == nil {
		t.Fatal("Notes accepted an empty version")
	}
}
