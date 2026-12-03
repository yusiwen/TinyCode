# Local verification

What "run the checks" means on this machine, and how to make the suite pass inside an
agent sandbox. The gated targets — a real browser, a real language server, a real
pseudo-terminal, the scenario files — and what each one needs are the table in
[README.md](../README.md#running-the-checks-locally); this page is the environment
they run in.

## Inside the agent sandbox

Three things differ there, and each one fails tests for a reason that is not the code:

- **`HOME`** — two `skill` tests write under `~/.tinycode`, which is not writable in
  the sandbox.
- **`GIT_CONFIG_GLOBAL`** — the host sets `commit.gpgsign=true`, so the `tool`
  package's git tests try to sign a throwaway commit and fail. Point the variable at
  an empty file.
- **The Go caches** — `~/go/pkg/mod` is not writable, so the module cache and the
  build cache have to move with the redirect.

```bash
export GOPATH=/tmp/dsh-go GOMODCACHE=/tmp/dsh-go/pkg/mod GOCACHE=/tmp/dsh-go/build
export HOME=/tmp/dsh-home GIT_CONFIG_GLOBAL=/tmp/dsh-empty-gitconfig
go test ./... -count=1
go test ./... -count=1 -race
```

A redirected `HOME` also hides the Playwright browser cache: `tool.FindBrowser`
discovers Chromium through `CHROME_PATH`, `CHROME`, `PATH` or the cache under `$HOME`,
so set `CHROME_PATH` explicitly or the visual harness skips with "no Chromium/Chrome
installed".

## Gated targets

Every gated target skips itself without its environment variable, so a plain
`make test` never launches a browser, a language server or a terminal device. Run one
deliberately:

```bash
make test-lsp             # LSP_TEST=1:     needs gopls on PATH
make test-browser         # BROWSER_TEST=1: needs a Chromium
make test-tui-visual      # TUI_SHOT=1:     needs a PTY and a fresh bin/tinycode
make test-tui-scenarios   # TUI_SHOT=1:     the black-box scenario files
make test-tui-lsp         # LSP_TEST=1:     the lsp-* scenario files
make test-tui-confine     # SANDBOX_TEST=1: the confine-* files, needs a kernel mechanism
make test-tui-live        # TINYCODE_LIVE=1: a real provider call; costs money, never in CI
```

The `make` targets run verbosely on purpose: which gated check ran and which skipped,
with the reason, is the point of the job. **A skip is not a pass.** Read the reason
before reporting green — a silent skip is how a gate stops being a gate (issue #10).

The image renderer is pure Go by default; Chromium is optional and only used when the
visual target is pointed at that path.
