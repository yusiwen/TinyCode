# Releasing

A release is a tag, and the tag is the only input: `.github/workflows/release.yml`
cross-compiles five platforms, extracts the release page from this changelog, and
uploads the archives with a checksum file. Everything here is about making that one
tag safe to push.

## Versioning

`vX.Y.Z` tags are the program; `tuiprobe/vX.Y.Z` tags are the nested terminal
harness, released separately (`release-tuiprobe.yml`). The binary reports
`git describe --tags --match 'v[0-9]*'`, so a tag is also the version string.

## The version gate

A tag must agree with every document that states a version. v0.0.8 was tagged while
the README badge still said v0.0.7, so the release job now fails before compiling if:

- the changelog's newest `## v…` section is not the tag,
- a file in the claim list (`internal/release/version.go`) states another version, or
- a claim cannot be found at all — a badge that stopped matching is also drift.

The claim list is explicit on purpose: a claim is a place that names the *current*
version, and historical mentions are not claims. Adding a file that states the
current version means adding it there.

Run it locally before tagging; the release job runs the same check with the tag it
was given:

```bash
make release-check VERSION=vX.Y.Z
```

## Cutting the release commit

1. Bump every claim — today that is the README badge — and cut the `## Unreleased`
   section into `## vX.Y.Z — YYYY-MM-DD`, leaving an empty `## Unreleased` behind for
   the next round.
2. Write the release page **inside the new section**, between
   `<!-- release-notes:start -->` and `<!-- release-notes:end -->`. That block is
   what GitHub shows, so it has to stand alone: a reader who never opens the file
   must understand the release. The entries below it are the full record and stay in
   the file; a section without the markers is published whole, which is what every
   release before v0.0.8 did.
3. Refresh the counts the repository states about itself (`README.md`, `CODEBASE.md`)
   and run the gate that checks them:
   `go test . -run TestTheDocumentedCountsMatchTheTree`.
4. Verify the archives the release job will build, on the machine preparing it:

   ```bash
   make releases
   (cd bin && shasum -a 256 -c SHA256SUMS)   # sha256sum -c on Linux
   ```

   Five archives are produced: `.tar.gz` for linux/amd64, linux/arm64 and
   darwin/arm64, `.zip` for windows/amd64 and windows/arm64, plus `SHA256SUMS`. The
   release job uploads `bin/*`, so the checksums travel with the files they describe.

## Tagging

```bash
git tag -a vX.Y.Z -m "vX.Y.Z"
git tag -v vX.Y.Z          # tag.gpgsign=true signs it; verify before pushing
git push origin vX.Y.Z
```

The workflow then:

1. runs `go run ./internal/release -check -version "$GITHUB_REF_NAME"` — a tag that
   disagrees with the changelog or the README fails before anything is compiled;
2. runs `go run ./internal/release -version "$GITHUB_REF_NAME" -out RELEASE_NOTES.md`
   — a tag with no changelog section fails here instead of publishing an empty page;
3. runs `make releases` (all five platforms, cross-compiled with `CGO_ENABLED=0`);
4. creates the GitHub release with that body and uploads `bin/*`.

Check the result rather than the job's green tick: `gh release view vX.Y.Z` must show
the summary text, and the asset list must be the five archives plus `SHA256SUMS`.

## Milestones

A release tag says what shipped. A milestone says what the next one is for: issues
assigned to `vX.Y.Z+1` name the work that release is waiting on, and the milestone
description states the theme. A milestone with no theme is a list of issues, not a
plan.
