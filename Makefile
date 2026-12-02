NAME=tinycode
BINDIR=bin
# The application's own tags only. Since the nested tuiprobe module ships in this
# repository, its tags (tuiprobe/v*) are often nearer to HEAD than an application tag,
# and an unfiltered `git describe` reported the tool's version as the product's
# (issue #81). The fallback is the short commit, which is more useful than "dev" and
# cannot be mistaken for a release.
VERSION=$(shell git --no-pager describe --tags --match 'v[0-9]*' 2>/dev/null || git --no-pager rev-parse --short HEAD 2>/dev/null || echo "dev")
COMMIT_SHA=$(shell git --no-pager rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILDTIME=$(shell date -u)
GOBUILD=CGO_ENABLED=0 go build -trimpath -ldflags '-X "main.Version=$(VERSION)" \
		-X "main.CommitSHA=$(COMMIT_SHA)" \
		-X "main.BuildTime=$(BUILDTIME)" \
		-w -s -buildid='

PLATFORM_LIST = \
	linux-amd64 \
	linux-arm64 \
	darwin-arm64 \
	windows-amd64 \
	windows-arm64

.PHONY: default build run test test-race test-repeat test-lsp test-browser test-tui-visual install-gopls install-tsls test-tuiprobe test-tuiprobe-race test-tuiprobe-examples lint-tuiprobe build-tuiprobe lint staticcheck fmt fmt-check fuzz clean all test-tui-confine release-check releases

default: build

build:
	@mkdir -p $(BINDIR)
	$(GOBUILD) -o $(BINDIR)/$(NAME) .

run: build
	./$(BINDIR)/$(NAME) $(PROMPT)

test:
	@go test ./... -count=1 2>&1; status=$$?; \
	if [ $$status -eq 0 ]; then \
		echo "=== ALL TESTS PASSED ==="; \
	else \
		echo "=== TESTS FAILED (exit $$status) ==="; \
	fi; \
	exit $$status

# Race detector run. Any data race fails the build.
test-race:
	go test -race ./... -count=1

# Repeat the suite in one process to catch leaked global state between runs.
test-repeat:
	go test ./... -count=3

# The memory recall benchmark (docs/memory-bench.md) measured against a real
# embedding endpoint — Ollama's /api/embed by default, or any OpenAI-compatible
# /embeddings with MEMORY_BENCH_PROVIDER=openai. Without a URL and a model the
# test skips with the reason, like every other gate, so an ordinary `make test`
# never needs a model.
#
#	make memory-bench MEMORY_BENCH_URL=http://127.0.0.1:11434 MEMORY_BENCH_MODEL=nomic-embed-text
#
# -v on purpose: the per-group numbers and the per-miss lines are the output.
memory-bench:
	TINYCODE_MEMORY_BENCH_URL=$(MEMORY_BENCH_URL) \
	TINYCODE_MEMORY_BENCH_MODEL=$(MEMORY_BENCH_MODEL) \
	TINYCODE_MEMORY_BENCH_PROVIDER=$(MEMORY_BENCH_PROVIDER) \
	TINYCODE_MEMORY_BENCH_API_KEY=$(MEMORY_BENCH_API_KEY) \
	go test -count=1 -v -run TestMemoryBenchRealEndpoint ./agent/

# Language server used by the gated LSP integration tests. Keep this in step
# with the flake's pkgs.gopls (0.23.0).
GOPLS_VERSION ?= v0.23.0

install-gopls:
	go install golang.org/x/tools/gopls@$(GOPLS_VERSION)

# The second language server the gated tests exercise (issue #10). TypeScript 5 is
# pinned on purpose: tsserver resolves `typescript` from the workspace, and
# versions 6+ restructured the package (no lib/tsserver.js), which
# typescript-language-server refuses with "Could not find a valid TypeScript
# installation". The test links the installation that sits next to the server into
# its fixture, which is where a global npm install puts it.
TSLS_VERSION ?= latest
install-tsls:
	npm install -g typescript@5 typescript-language-server@$(TSLS_VERSION)

# The LSP integration tests spawn a real language server, so gopls must be on
# PATH (the Nix devShell provides it) and LSP_TEST must be set to un-skip them.
test-lsp:
	# -v on purpose: which server was exercised, and which case skipped with which
	# reason, is the point of this target — a silent skip is how the second server
	# stayed unverified (issue #10).
	LSP_TEST=1 go test -count=1 -v ./lsp/...

# Real-browser smoke tests: renders a local JavaScript page through both browser
# paths and asserts the filtering proxy was used (TestBrowserSmokeThroughProxy),
# then serves a page with a scoped loopback exemption and asserts a subresource on
# a second, live loopback service is refused by the proxy
# (TestBrowserSmokeRefusesABlockedSubresource). Needs a Chromium/Chrome (system
# install or the Playwright cache); skipped without BROWSER_TEST=1 so an ordinary
# `make test` never launches a browser.
test-browser:
	BROWSER_TEST=1 go test -count=1 -timeout 5m -run TestBrowserSmoke ./tool/

# On-demand visual check for the TUI: renders the committed frame scenarios to
# PNGs (Chromium), runs the built binary on a real 80x24 PTY and again on a PTY
# whose window size was never set (the 0x0 report), replays the live terminal
# stream into a screen buffer and screenshots that too, then asserts the streams
# carried styling and the runs quit cleanly. Needs `bin/tinycode` (built here), a
# Chromium (system install or the Playwright cache) and a PTY; everything is
# skipped without TUI_SHOT=1, so an ordinary `make test` needs neither. PNGs
# land in TUI_SHOT_DIR (default /tmp) for a reviewer or an agent to open.
test-tui-visual: build
	# -v on purpose, for the same reason make test-lsp has it: which gated check ran
	# and which skipped, with the reason, is the point of this job. A silent skip is
	# how a gate stops being a gate.
	TUI_SHOT=1 go test -count=1 -v -timeout 10m -run 'TestFrameScreenshots|TestBinary' ./tui/

# The scenario files drive the real binary through tuiprobe, whose scenario runner is
# an internal package — so the command line is the only way to run them, and the
# version is whatever go.mod pins (no @version here on purpose: one place to bump).
# TUI_SHOT gates them exactly as it gates the Go tests.
test-tui-scenarios: build
	# A clean home per run. Scenarios share it, so a leftover from an earlier run — or
	# from an earlier scenario in this one — changes the world a later one sees:
	# theme-command passed standalone and in CI, yet failed after the permission pair had
	# written into the same directory. CI was green only because its /tmp starts empty
	# (issue #96). The fixture is seeded below, after the wipe.
	rm -rf /tmp/tinyscen-home
	mkdir -p /tmp/tinyscen-home/sessions /tmp/tinyscen-shots
	# Seed the committed session fixture so --resume asserts known content rather than
	# whatever earlier runs happened to leave behind.
	cp -n tui/testdata/fixtures/*.json /tmp/tinyscen-home/sessions/ 2>/dev/null || true
	@for f in tui/testdata/scenarios/*.scenario; do \
		case "$$f" in *live-*) echo "== $$f (skipped: run make test-tui-live)"; continue;; *lsp-*) echo "== $$f (skipped: run make test-tui-lsp)"; continue;; *confine-*) echo "== $$f (skipped: run make test-tui-confine)"; continue;; esac; \
		echo "== $$f"; \
		TINYCODE_LANG=en TUI_SHOT=1 go run github.com/yusiwen/TinyCode/tuiprobe/cmd/tuiprobe run --gate TUI_SHOT --dir . "$$f" || exit 1; \
	done

# The one target here that spends money: a real provider call, deliberately gated
# (TINYCODE_LIVE) and never run by CI. It needs a key the usual way — DEEPSEEK_API_KEY
# in the environment, or ~/.tinycode/.env, which the binary reads at startup.
# The LSP scenarios, gated the same way make test-lsp is: they need gopls on PATH, which CI's
# lsp job has and a plain `make test` does not. Nothing here spends money, so unlike
# test-tui-live it is safe to run whenever gopls is available.
test-tui-lsp: build
	mkdir -p /tmp/tinyscen-shots
	@for f in tui/testdata/scenarios/lsp-*.scenario; do \
		echo "== $$f"; \
		TINYCODE_LANG=en LSP_TEST=1 go run github.com/yusiwen/TinyCode/tuiprobe/cmd/tuiprobe run --gate LSP_TEST --dir . "$$f" || exit 1; \
	done

# The command-boundary scenarios, gated the way make test-lsp is: they need a kernel
# mechanism for subprocesses, which a plain `make test` host may not have. The gate is
# decided by asking the real launcher rather than by guessing from the platform name, and a
# host without the mechanism skips with the reason printed — a gated check that silently
# passed would look like evidence and be none.
# One shell for the probe and the loop: an `exit` in a recipe line only ends that line, so
# a skip written as its own line would still run the scenarios below it.
test-tui-confine: build
	mkdir -p /tmp/tinyscen-shots
	@if ! out=$$(./bin/tinycode __sandbox-exec --mode read-only -- true 2>&1); then \
		echo "skipped: this host cannot apply a kernel file boundary to a subprocess"; \
		echo "  launcher said: $$out"; \
		echo "  kernel LSMs: $$(cat /sys/kernel/security/lsm 2>/dev/null || echo '(not readable)')"; \
	else \
		probe=$$(mktemp -d); \
		pout=$$(./bin/tinycode __sandbox-exec --mode workspace-write --allow "$$probe" -- sh -c "echo ok > $$probe/inside.txt" 2>&1); prc=$$?; \
		if [ $$prc -ne 0 ] || [ ! -f "$$probe/inside.txt" ]; then \
			echo "FAILED: the launcher cannot write inside a root it was told to allow (rc=$$prc)"; \
			echo "  launcher said: $$pout"; \
			echo "  kernel LSMs: $$(cat /sys/kernel/security/lsm 2>/dev/null || echo '(not readable)')"; \
			rm -rf "$$probe"; \
			exit 1; \
		fi; \
		echo "mechanism check: a granted root is writable"; \
		rm -rf "$$probe"; \
		for f in tui/testdata/scenarios/confine-*.scenario; do \
			echo "== $$f"; \
			SANDBOX_TEST=1 go run github.com/yusiwen/TinyCode/tuiprobe/cmd/tuiprobe run --gate SANDBOX_TEST --dir . "$$f" || exit 1; \
		done; \
	fi

test-tui-live: build
	mkdir -p /tmp/tinyscen-live
	@TINYCODE_LIVE=1 go run github.com/yusiwen/TinyCode/tuiprobe/cmd/tuiprobe run --gate TINYCODE_LIVE --dir . tui/testdata/scenarios/live-answer.scenario

# Blocking lint: `go vet` failures fail the build.
lint:
	go vet ./...

# Stricter linter, pinned so local runs match CI. Deliberately separate from
# `lint` so a missing tool can never turn that target into a no-op.
STATICCHECK_VERSION ?= v0.8.2

staticcheck:
	go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...

# tuiprobe is a nested module: the root's ./... does NOT see it (measured: go
# list/build/vet ./... all skip it silently), so it needs its own targets and its
# own CI steps. gofmt -l . from the root does cover it.
TUIPROBE_DIR = tuiprobe

test-tuiprobe:
	cd $(TUIPROBE_DIR) && go vet ./... && go test ./... -count=1

test-tuiprobe-race:
	cd $(TUIPROBE_DIR) && go test ./... -count=1 -race

lint-tuiprobe:
	cd $(TUIPROBE_DIR) && go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...

build-tuiprobe:
	@mkdir -p $(BINDIR)
	cd $(TUIPROBE_DIR) && go build -o ../$(BINDIR)/tuiprobe ./cmd/tuiprobe

# The scenarios tuiprobe ships itself, under tuiprobe/testdata/scenarios/. They drive programs
# this repository does not contain (/bin/sh), which is what makes them the file a new consumer
# copies; the consumer's own suite is test-tui-scenarios. They need no browser, no network and no
# gate variable, so they run everywhere `go test` does and rot loudly rather than silently.
test-tuiprobe-examples: build-tuiprobe
	@cd $(TUIPROBE_DIR) && for f in testdata/scenarios/*.scenario; do \
		echo "== $$f"; \
		../$(BINDIR)/tuiprobe run --dir testdata/scenarios "$$f" || exit 1; \
	done

# Format the tracked Go sources in place.
fmt:
	gofmt -w $$(git ls-files '*.go')

# Fail when a tracked Go file is not gofmt-clean.
fmt-check:
	@files="$$(gofmt -l $$(git ls-files '*.go'))"; \
	if [ -n "$$files" ]; then \
		echo "=== gofmt required for: ==="; echo "$$files"; exit 1; \
	fi

clean:
	rm -rf $(BINDIR)

# ---- Cross-compilation ----

linux-amd64:
	@mkdir -p $(BINDIR)
	GOARCH=amd64 GOOS=linux $(GOBUILD) -o $(BINDIR)/$(NAME)-$@

linux-arm64:
	@mkdir -p $(BINDIR)
	GOARCH=arm64 GOOS=linux $(GOBUILD) -o $(BINDIR)/$(NAME)-$@

darwin-arm64:
	@mkdir -p $(BINDIR)
	GOARCH=arm64 GOOS=darwin $(GOBUILD) -o $(BINDIR)/$(NAME)-$@

# Windows binaries carry the .exe extension the platform needs. The build is the
# same one as everywhere else; what a Windows host can and cannot do at run time
# is a separate question, and docs/windows.md answers it.
windows-amd64:
	@mkdir -p $(BINDIR)
	GOARCH=amd64 GOOS=windows $(GOBUILD) -o $(BINDIR)/$(NAME)-$@.exe

windows-arm64:
	@mkdir -p $(BINDIR)
	GOARCH=arm64 GOOS=windows $(GOBUILD) -o $(BINDIR)/$(NAME)-$@.exe

all: $(PLATFORM_LIST)
	@echo "Built all platforms: $(PLATFORM_LIST)"

# Release builds: cross-compile all platforms and create one archive per platform.
# Unix gets a .tar.gz; Windows gets a .zip, because an archive with an .exe inside is
# what a Windows user expects to download. Both patterns name the binary they pack:
# the Windows one carries the .exe suffix, which the first template did not, so the
# Windows archives could never be built (found while preparing v0.0.8).
gz_releases = $(addsuffix .tar.gz, $(filter-out windows-%,$(PLATFORM_LIST)))
zip_releases = $(addsuffix .zip, $(filter windows-%,$(PLATFORM_LIST)))
RELEASES = $(gz_releases) $(zip_releases)
# The archives as they land in bin/: the make targets are bare platform names, the
# files a downloader sees carry the program's name.
RELEASE_FILES = $(addprefix $(NAME)-,$(notdir $(RELEASES)))

%.tar.gz: %
	tar czf $(BINDIR)/$(NAME)-$*.tar.gz -C $(BINDIR) $(NAME)-$*
	rm -f $(BINDIR)/$(NAME)-$*

%.zip: %
	@command -v zip >/dev/null 2>&1 || { echo "zip is required to pack a Windows release"; exit 1; }
	cd $(BINDIR) && zip -q $(NAME)-$*.zip $(NAME)-$*.exe
	rm -f $(BINDIR)/$(NAME)-$*.exe

# Run the release's version gate locally, before tagging:
#   make release-check VERSION=v0.1.0
# The release job runs the same check with the pushed tag.
release-check:
	@test -n "$(VERSION)" || { echo "usage: make release-check VERSION=v0.1.0"; exit 1; }
	@go run ./internal/release -check -version "$(VERSION)"

releases: $(RELEASES)
	@# A checksum file makes a download verifiable. sha256sum is GNU's tool and shasum
	@# is what macOS ships, and `make releases` has to work on both; the release job
	@# uploads bin/*, so SHA256SUMS travels with the archives it describes.
	@cd $(BINDIR) && rm -f SHA256SUMS && \
		if command -v sha256sum >/dev/null 2>&1; then \
			sha256sum $(notdir $(RELEASE_FILES)); \
		else \
			shasum -a 256 $(notdir $(RELEASE_FILES)); \
		fi > SHA256SUMS
	@echo "Release archives: $(RELEASE_FILES)"
	@echo "Checksums: $(BINDIR)/SHA256SUMS"

# Fuzz targets, as "<package>:<function>". `go test -fuzz` runs exactly one
# target per invocation, so this loops over the list. The seed corpus of every
# target already runs as part of `make test`; this explores further.
FUZZTIME ?= 30s
FUZZ_TARGETS = \
	./tool:FuzzFuzzyFindInvariants \
	./tool:FuzzCorrectIndentation \
	./tool:FuzzLevenshtein \
	./tool:FuzzRelBeneath \
	./tui:FuzzWordWrapPreservesWords \
	./tui:FuzzParseMarkdown \
	./mcp:FuzzReadMessageBounds \
	./internal/netsafe:FuzzIsBlockedIP \
	./internal/netsafe:FuzzNormalizeAuthority \
	./internal/browserproxy:FuzzProxyHandlesArbitraryTargets

fuzz:
	@for target in $(FUZZ_TARGETS); do \
		pkg=$${target%%:*}; fn=$${target##*:}; \
		echo "=== $$fn ($$pkg) for $(FUZZTIME)"; \
		go test -run=^$$ -fuzz=^$$fn$$ -fuzztime=$(FUZZTIME) $$pkg || exit 1; \
	done
