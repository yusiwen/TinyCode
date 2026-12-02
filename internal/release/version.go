package main

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

// A version is stated in more than one place, and a release is the moment the
// statements must agree: the changelog says which version this is, the README badge
// says which version a visitor is reading about, and the tag says what is being
// published. v0.0.8 shipped with a v0.0.7 badge, which is the drift this check
// exists to stop.
//
// The list is deliberately short and explicit. A claim is a place that names the
// *current* version; historical mentions ("every release before v0.0.8") and
// examples are not claims, and adding a file here is a decision rather than a
// discovery.

// versionClaim is one place in the repository that names the current version.
type versionClaim struct {
	Path string
	// Pattern has one capture group: the version as that file writes it.
	Pattern *regexp.Regexp
	What    string
}

var versionClaims = []versionClaim{
	{
		Path:    "README.md",
		Pattern: regexp.MustCompile(`TinyCode[- ](v[0-9]+\.[0-9]+\.[0-9]+)`),
		What:    "the README version badge",
	},
}

// CheckVersion reports every place in fsys that disagrees with tag.
//
// The changelog must have tag as its newest release section: a tag for an older
// version, or a section added out of order, would otherwise pass the claims check
// and publish a release page for the wrong version. An empty result means the tree
// agrees with the tag.
func CheckVersion(fsys fs.FS, tag string) ([]string, error) {
	tag = NormalizeVersion(tag)
	if tag == "" {
		return nil, fmt.Errorf("release: no version given")
	}
	changelog, err := fs.ReadFile(fsys, "CHANGELOG.md")
	if err != nil {
		return nil, err
	}
	if newest := newestRelease(string(changelog)); newest != tag {
		return []string{fmt.Sprintf("CHANGELOG.md: newest release section is %q, but the tag is %q", newest, tag)}, nil
	}

	var problems []string
	for _, claim := range versionClaims {
		body, err := fs.ReadFile(fsys, claim.Path)
		if err != nil {
			return nil, err
		}
		found := claim.Pattern.FindAllStringSubmatch(string(body), -1)
		if len(found) == 0 {
			// A claim that cannot be found is drift too: the file stopped stating
			// the version, or the pattern stopped matching it.
			problems = append(problems, fmt.Sprintf("%s: %s not found (pattern %s)", claim.Path, claim.What, claim.Pattern))
			continue
		}
		for _, match := range found {
			if match[1] != tag {
				problems = append(problems, fmt.Sprintf("%s: %s says %q, but the tag is %q", claim.Path, claim.What, match[1], tag))
			}
		}
	}
	return problems, nil
}

// newestRelease returns the first "## vX.Y.Z" heading in the changelog, which is
// the newest release by this file's convention.
func newestRelease(changelog string) string {
	for _, line := range strings.Split(changelog, "\n") {
		if version := heading(line); version != "" {
			return version
		}
	}
	return ""
}
