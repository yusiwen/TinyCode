// Package release turns the changelog into a release page.
//
// The alternative was to hand-write the release body a second time in the workflow,
// which is how a release page and a changelog drift apart. This reads the section the
// changelog already curates: the block between the release-notes markers when the
// section has one, so the page can be a summary while the section stays the full
// record.
package main

import (
	"fmt"
	"strings"
)

const (
	startMarker = "<!-- release-notes:start -->"
	endMarker   = "<!-- release-notes:end -->"
)

// Notes returns the text a release page should show for version.
//
// version may arrive as "v0.0.8" or as the workflow's "refs/tags/v0.0.8"; the
// heading is matched on the whole token, so v0.0.8 never picks up v0.0.80's
// section. When the section carries both markers, what is between them wins: it is
// written to stand alone. Otherwise the whole section is returned, which is what
// every release before the markers did.
func Notes(changelog []byte, version string) (string, error) {
	version = NormalizeVersion(version)
	if version == "" {
		return "", fmt.Errorf("release: no version given")
	}
	lines := strings.Split(string(changelog), "\n")

	start := -1
	for i, line := range lines {
		if heading(line) == version {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return "", fmt.Errorf("release: no section for %q", version)
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}

	section := lines[start:end]
	if body, ok := markedBlock(section); ok {
		return body, nil
	}
	return strings.TrimSpace(strings.Join(section, "\n")), nil
}

// NormalizeVersion strips the ref prefix a workflow hands over.
func NormalizeVersion(version string) string {
	version = strings.TrimSpace(version)
	version = strings.TrimPrefix(version, "refs/tags/")
	return version
}

// heading reports the level-2 heading's version, or "" for any other line. The
// heading may carry a date or a note after the version: "## v0.0.8 — 2026-12-02".
func heading(line string) string {
	if !strings.HasPrefix(line, "## ") {
		return ""
	}
	rest := strings.TrimPrefix(line, "## ")
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	token := fields[0]
	if !strings.HasPrefix(token, "v") {
		return ""
	}
	// The token must be the whole version: "v0.0.8," is not a version heading.
	token = strings.TrimRight(token, ",;:")
	return token
}

// markedBlock returns what is between the markers, when both are present in order.
func markedBlock(section []string) (string, bool) {
	start, end := -1, -1
	for i, line := range section {
		switch strings.TrimSpace(line) {
		case startMarker:
			if start < 0 {
				start = i + 1
			}
		case endMarker:
			if start >= 0 && end < 0 {
				end = i
			}
		}
	}
	if start < 0 || end < start {
		return "", false
	}
	return strings.TrimSpace(strings.Join(section[start:end], "\n")), true
}
