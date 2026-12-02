// The release-notes command prints one version's release page from CHANGELOG.md.
//
//	release-notes -version v0.0.8              # to stdout
//	release-notes -version v0.0.8 -out page.md # to a file
//
// The workflow runs it with the tag it is releasing (GITHUB_REF_NAME default), so
// the release page is the changelog's own text and not a second copy.
package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	version := flag.String("version", os.Getenv("GITHUB_REF_NAME"), "version to extract, e.g. v0.0.8 (default: $GITHUB_REF_NAME)")
	path := flag.String("changelog", "CHANGELOG.md", "path to the changelog")
	out := flag.String("out", "", "write the notes here instead of stdout")
	check := flag.Bool("check", false, "verify that every version claim in the tree matches -version, and exit non-zero otherwise")
	root := flag.String("root", ".", "repository root for -check")
	flag.Parse()

	if *check {
		problems, err := CheckVersion(os.DirFS(*root), *version)
		if err != nil {
			fmt.Fprintf(os.Stderr, "release-check: %v\n", err)
			os.Exit(1)
		}
		if len(problems) > 0 {
			for _, problem := range problems {
				fmt.Fprintf(os.Stderr, "release-check: %s\n", problem)
			}
			os.Exit(1)
		}
		fmt.Printf("release-check: %s is consistent with the changelog and the README\n", NormalizeVersion(*version))
		return
	}

	data, err := os.ReadFile(*path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "release-notes: %v\n", err)
		os.Exit(1)
	}
	notes, err := Notes(data, *version)
	if err != nil {
		fmt.Fprintf(os.Stderr, "release-notes: %v\n", err)
		os.Exit(1)
	}
	notes += "\n"
	if *out == "" {
		fmt.Print(notes)
		return
	}
	if err := os.WriteFile(*out, []byte(notes), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "release-notes: %v\n", err)
		os.Exit(1)
	}
}
