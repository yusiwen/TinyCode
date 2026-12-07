# TinyCode — AI coding agent in Go

## Language Policy

All code comments and documentation must be written in **English**, unless explicitly
asked to use Chinese.

## Before you scan

Read [CODEBASE.md](CODEBASE.md) first: it is the package and file map, the tool
registry, the provider list and the architecture, and it is more current than a copy
here would be. [docs/README.md](docs/README.md) indexes every reference page by topic.

## Commands

```bash
make build          # bin/tinycode
make test           # the suite
make lint           # go vet; `make staticcheck` for the strict linter
go test ./... -count=1 -race
```

Inside the agent sandbox the suite needs `HOME`, `GIT_CONFIG_GLOBAL` and the Go caches
redirected, or a few `skill` and `tool` tests fail for reasons that are not the code:
[docs/local-verification.md](docs/local-verification.md).

Every gated target — a real browser, a real language server, a real pseudo-terminal,
the scenario files — skips itself without its environment variable. The targets and
what each one needs are README's *Running the checks locally*
([README.md](README.md#running-the-checks-locally)). A skip is not a pass: read the
reason before reporting green.

## Rules

- **An assertion must come from the flow it drives.** A scenario step or a test string
  that does not fit is deleted, not adjusted until it passes; four assertions in this
  repository were wrong that way, each caught by the check failing rather than by
  review.
- **A test that drives an external process** bounds and names every stage, returns
  errors instead of panicking inside one, kills before it waits, takes a fresh
  deadline per operation, and keeps timing knobs injectable. A generic missing
  capability belongs in `tuiprobe/` — cut a release, bump the pin in `go.mod` — not in
  a local helper beside the test.
- **A terminal-UI change is not done until its picture has been looked at.** The
  golden proves the text did not change; only the image shows it is right. Procedure:
  [docs/tui-verification.md](docs/tui-verification.md).
- **CI gates on no *new* annotations**, not on zero. Measured 2026-12-07 at
  `77264ed` (12 check-runs): ten jobs carry none; `browser` and `tui-visual`
  carry one each: `setup-chrome@v1`'s Node 20 warning (issue #427). The
  `ubuntu-latest` migration notice this rule used to count is no longer
  emitted after the Ubuntu 26.04 rollout; a future label migration will add a
  new one, so re-measure the baseline instead of restoring an old number.
- **Go conventions**: imports grouped stdlib → third-party → internal; errors wrapped
  as `fmt.Errorf("context: %w", err)` with a lowercase message; config struct tags
  `json:"field_name,omitempty"`; a `_test.go` beside its source; no external code
  generators.

## Where to read

| Topic | Page |
| --- | --- |
| Package map, tool registry, architecture | [CODEBASE.md](CODEBASE.md) |
| Every reference page, by topic | [docs/README.md](docs/README.md) |
| Running the suite here, the sandbox, gated targets | [docs/local-verification.md](docs/local-verification.md) |
| TUI verification, adding a scenario | [docs/tui-verification.md](docs/tui-verification.md) · [tuiprobe/README.md](tuiprobe/README.md) |
| Cutting a release | [docs/releasing.md](docs/releasing.md) |
| CI jobs | [.github/workflows/main.yml](.github/workflows/main.yml) |
