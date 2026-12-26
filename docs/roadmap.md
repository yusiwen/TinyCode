# Missing-capability roadmap

An inventory of capabilities TinyCode does not have, recorded once so it does not have to be
re-derived. **This is a record, not a commitment:** an entry becomes work only when it is picked
up, at which point it gets its own issue with numbered increments (`S1`, `S2`, …) so that a large
capability does not become several issues nobody can close. A picked-up entry carries a
**Picked up** line linking that issue; an entry without one has not been started. The tracker is
[issue #168](https://github.com/yusiwen/TinyCode/issues/168). **The status table below is part of
this document's contract**: the PR that lands an entry updates its row in the same commit, so the
table never trails the prose.

## Where the entries stand

The source inventory lists 39 items; this document carries 50 entries: D7 and F4 were recorded after it,
F5, F6 and F7 were filed on 2026-11-19 from measuring the harness itself, H4 was filed on 2026-11-28
for the branch-handling gaps, C9 was recorded on 2026-12-01 when the write guard landed, and B7, B8,
B9 and B10 were recorded on 2026-12-23 from auditing what a million-line repository needs that this
harness does not yet have (see *Provenance and method*).

| State | Entries | Note |
| :--- | ---: | :--- |
| Delivered | 34 | the entry's **Picked up** line names the issue that landed it |
| Refuted | 1 | E5 — the capability exists, recorded so it is not re-filed |
| In progress | 2 | H4's S1–S3 delivered and S4 filed (#431); F6's report side landed, its paid model-axis run is not run |
| Not started | 13 | verified gaps; B7, B8, B9 and B10 name a filed issue, the other nine have none |
| **Total** | **50** | counted by the command below the table |

The count in the Total row is a number written into a document, so one command has to reproduce it — and
before 2026-11-19 this one reproduced **0**: it was written `-Ec` (extended regex) with BRE's `\|` for
alternation, so the pattern looked for a literal `|Refuted` and matched nothing while the table claimed 41.
The `[|]` form is extended-regex-safe *and* safe inside a table cell, which is what the escaping was for:

```bash
grep -Ec '^[|] [A-H][0-9] [|] .* [|] (Delivered —|Refuted|In progress|Not started)' docs/roadmap.md
# 50
```

**Open work**: H4's S1–S3 are delivered; S4 is filed as
[#431](https://github.com/yusiwen/TinyCode/issues/431) and not started. F6 is in progress on the report
side only: its paid model-axis run has not been made. B7–B10 were filed on 2026-12-23 (B7 #434, B8 #435,
B9 #436, B10 #437) and are records,
not commitments. Off-roadmap work still open is
[#302](https://github.com/yusiwen/TinyCode/issues/302) — B1's remaining slice, the Hindsight adapter's
contract against a real deployment. Steering input while a run streams
([#269](https://github.com/yusiwen/TinyCode/issues/269)) landed on 2026-12-06; it was never a roadmap
entry. F1 is delivered; its judge became
F4 rather than disappearing, and F4 is delivered too — recorded as a **no-go for a judge** with its
numbers in [`eval/rubric.md`](../eval/rubric.md) — so a deliberate exclusion is not mistaken for a
finished capability.

**Next, by the reading order**: the first half of that order has been delivered — C4 (the hooks bundle),
C5, C3, C6 and F1 all landed after it was written — so it is a record of the order, not a plan. What is
left is the thirteen *Not started* entries plus the two in progress — H4's S4
([#431](https://github.com/yusiwen/TinyCode/issues/431)) and F6's model-axis run — then the larger D and
E items, then G1/G2. B4 is **not** next: it was measured on 2026-10-28 and the injected map
lost, so it reopens only under the three conditions its entry names — the first of which, *a corpus that
defeats the baseline*, is what F5 and the step-budget ablation are about. The B7–B10 entries filed on
2026-12-23 are the exceptions to that order: B7 and B8 are hours-to-days certainties about the tools and
the prompt a run starts with — B8 also covers what a run is told when it reads a file, since #442 was
folded into it — not bets, and B10 is a day of estimator work; they were recorded, not picked up.

### Status by entry

| Code | Entry | Status |
| :--- | :--- | :--- |
| A1 | No retry, backoff or rate-limit handling for provider calls | Delivered — #192 |
| A2 | Provider-reported usage is discarded; no cost accounting | Delivered — #174 |
| A3 | No cumulative token or cost budget, no circuit breaker | Delivered — #179 |
| A4 | No prompt caching | Delivered — #279 |
| A5 | No failover and no provider routing | Delivered — #285 |
| A6 | Only two provider backends | Delivered — #290 |
| B1 | The memory capability exists but is never called | Delivered — #293 |
| B2 | No local memory backend | Delivered — #293 |
| B3 | No embeddings, vector search or rerank | Delivered — #297 |
| B4 | No repository index or repo map | Not started — spiked 2026-10-28, no-go (#308); its position-free tool half is B7 |
| B5 | Context management has a single strategy | Delivered — #306 |
| B6 | Truncation is fixed, not budget-aware | Delivered — #304 |
| B7 | Navigation has no position-free query, and no directory listing | Not started — #434 |
| B8 | Project context reaches the primary agent only, is read from the working directory only, is injected at startup only, and has no cap | Not started — #435 |
| B9 | Compaction writes free prose with no anchors | Not started — #436 |
| B10 | The compaction trigger rests on a fixed default and a `len/4` estimator | Not started — #437 |
| C1 | No checkpoint and no undo | Delivered — #234 |
| C2 | No automatic change preview and commit loop, and no remote operations | Delivered — #316 |
| C3 | No isolation for parallel execution | Delivered — #322 |
| C4 | No user-configurable hooks and no session lifecycle events | Delivered — #318 |
| C5 | No test feedback loop | Delivered — #320 |
| C6 | Isolation has only one tier | Delivered — #327 |
| C7 | No command confinement on macOS | Delivered — #247 |
| C8 | No Windows support | Delivered — #356 |
| C9 | A full-file write replaces whatever is on disk, whatever the session has read | Delivered — #387, #389, #391 |
| D1 | No image input | Delivered — #354 |
| D2 | No audio | Not started |
| D3 | No desktop computer use | Not started |
| D4 | No event-driven entry point | Not started |
| D5 | No notification when a long task finishes | Delivered — #198 |
| D6 | No virtual terminal pane | Not started |
| D7 | No persistent goal and no continuation driver | Delivered — #259 |
| E1 | Cannot serve as an MCP server | Not started |
| E2 | No service mode | Delivered — #385 |
| E3 | No IDE plugin | Not started |
| E4 | Trajectories are not persisted in an analysable format | Delivered — #249 |
| E5 | Refuted: project instruction files *are* loaded | Refuted |
| F1 | No agent-level evaluation framework | Delivered — #252 #254 #256 |
| F2 | No A/B comparison mechanism | Delivered — #345 |
| F3 | Tool calls are not validated against their schema | Delivered — #200 |
| F4 | The evaluation grades outcomes, never the process | Delivered — #360 |
| F5 | An attempt's failure has no class, and the tool coverage is unrecorded | Delivered — #366 |
| F6 | Every number is one model under one scaffold | In progress — #367 |
| F7 | Robustness is not measured | Delivered — #368 |
| G1 | Delegation is two levels deep | Not started |
| G2 | Sub-agent output is not streamed to the UI | Not started |
| H1 | No i18n | Delivered — #350 |
| H2 | Command checks are heuristics, not a boundary | Delivered — #352 |
| H3 | No branch visualisation | Delivered — #347 |
| H4 | Branch handling ends at the split: no address, no CLI, no re-parent, no reach | In progress — #372 S1, #379 S2, #381 S3 delivered 2026-11-29; #431 S4 filed 2026-12-07 |

## Provenance and method

- **Source**: a third-party inventory ("TinyCode 功能缺口清单", dated 2026-10-09) listing 39 items
  against baseline `7e6b017`.
- **Added since the inventory**: D7 and the resume/history defect its prerequisite names were not in
  the source report. They were recorded 2026-10-19 from a capability-by-capability comparison with a
  harness that has persistent goals, and every reference in them was checked with the same rule as
  the rest — a counted search or an exit code, never a sample. H4 was recorded 2026-11-28 from the
  boundaries H3's delivery left open, and its references are pinned to the tree of that day. C9 was
  recorded 2026-12-01, after the work landed: it was not in the source report either, and it is here
  because the gap it names is the one a reader is most likely to assume away — a full-file write used
  to accept any payload the model could produce, and nothing in the tree recorded what had been read.
  B7–B10 were recorded 2026-12-23 from an audit of what a million-line repository asks of a harness —
  navigation without a position, the project context a sub-agent never sees, compaction that carries no
  anchors, and a trigger resting on a literal default — and every reference in them is a counted search
  or a line read at `ef804aa`.
- **Re-checked**: every item was verified against the source with counted or exit-coded searches
  (`rg -c`, `rg -q`; exit 1 = no match, exit 2 = searched wrong) rather than by sampling. Nothing
  here rests on a truncated listing.
- **Outcome**: the source's baseline numbers and quoted excerpts hold up exactly, and 38 of its 39
  items describe a real gap. One is refuted, and several overstate a narrower gap; both are
  recorded below so the overstated version cannot be re-derived.
- **The repository's own rule applies**: a number written into a document must be computable by
  one command. The counts quoted here were produced that way, and the source report's effort
  estimates are marked as estimates because no command can produce them.

Baseline numbers, measured at `7e6b017`:

```bash
find . -name '*.go' -not -path './tuiprobe/*' | wc -l          # 233
find . -name '*_test.go' -not -path './tuiprobe/*' | wc -l     # 125
find . -name '*_test.go' -not -path './tuiprobe/*' -print0 \
  | xargs -0 grep -h '^func Test' | wc -l                      # 749 (848 including tuiprobe/99)
go test ./... -count=1 && go test ./... -count=1 -race         # both green, 13 packages
```

## How to read an entry

Each entry carries a code, the gap, the evidence as a file and line, and — where the source
report described a mechanism as absent while a narrower one exists — that mechanism, so it is not
built twice.

A **Delivered** entry keeps its original **Gap** and **Evidence** as the baseline record: they say what
was missing and how that was checked, in the past tense of the commit they were written against. The
**Picked up** and **Delivered** lines are the entry's current state, and the status table is the
authority; read a delivered entry's Gap as the reason it was worth building, not as a claim about the
tree.

A **Filed** entry names an issue in the tracker and nothing more: the gap is recorded and no work has
begun, as F5–F7 show. Only a **Picked up** line means someone is building it, which keeps a recorded gap
and a commitment distinguishable at a glance.

Every reference was checked against `7e6b017` (83 references, none missing, verified by a sweep
that was itself mutation-tested: a renamed file and an out-of-range line each make it fail). The
line numbers are pinned to that baseline and **will drift** as the code moves. The durable part of
an entry is its file and symbol; read a line number as a starting point, not as a fact about the
current tree. D7, F5–F7, H4 and C9 are the exceptions: they were recorded later, so their references are
pinned to the tree of the day each was filed.

---

## A. Model access layer

### A1 — No retry, backoff or rate-limit handling for provider calls

- **Picked up**: [#192](https://github.com/yusiwen/TinyCode/issues/192) — S1 (the policy:
  classification, exponential backoff with jitter, `Retry-After`), S2 (the OpenAI-compatible provider
  retries a *safe* attempt), S3 (the Ollama provider gets the same policy), S4 (visibility, tests,
  docs). Picking it up also corrected the **Already present** line below.
- **Gap**: one 429 or 5xx, or a stream that breaks mid-response, fails the whole step. No
  exponential backoff with jitter, no classification of retryable statuses, no safe replay.
- **Evidence**: any non-200 becomes an error (`agent/provider_openai.go:142-145`,
  `agent/provider_ollama.go:204-206`) and the loop returns on a provider error
  (`agent/agent.go:238`). `rg -in 'retry|backoff' agent/ -g '!*_test.go'` → 3 hits, all comments.
- **Already present**: **corrected** — this line used to point at `tool/web_browser.go:297` and
  `tool/web_extract.go:44` as an existing retry/backoff idiom. Neither is one. The first is
  `browserProbeRetryAfter`, the cooldown that decides when a timed-out browser-*probe verdict*
  expires, and the second is a sentence inside the `web_extract` tool's own description ("Fallback
  chain: direct HTTP → Cloudflare retry → …"). The only retry-shaped loop in the repository is
  `tool/sandboxio.go:100`, which picks a different temp-file name after a collision. Nothing retried a
  failed operation, so A1 was new code with no existing mechanism to reuse — which is why the entry's
  estimate is the honest one and the correction matters.
- **Effort**: ~1–2 d (source report estimate, unverified).

### A2 — Provider-reported usage is discarded; no cost accounting

- **Picked up**: [#174](https://github.com/yusiwen/TinyCode/issues/174) — S1 (`types.Usage` and both
  providers), S2 (`Agent.UsageTotal` and one `OnUsage` event per reported call), S3 (the status bar
  shows the reported number and falls back to the estimate). Cost and pricing accounting are **not**
  part of it and stay here, with A3. The evidence below is the `7e6b017` baseline this entry was
  written against, so its `rg` exit code describes that tree rather than the current one.
- **Gap**: token usage the provider already returns is thrown away, so there is no real usage or
  cost figure, and nothing to accumulate per session.
- **Evidence**: the request already asks for it — `stream_options.include_usage = true`
  (`agent/provider_openai.go:113`) — but `types.ChatResponse` has no usage field
  (`types/types.go:56-60`), the SSE event struct has none, and the usage-only final chunk carries
  empty `choices` and is skipped. `rg -n '"usage"' --type go` → exit 1.
- **Already present**: the status bar does show `tokens: N` (`tui/view.go:428`), accumulated from
  `agent.EstimateTokens` over streamed text (`tui/update.go:482-496`). That counter is an estimate;
  extend it with real usage rather than adding a second one.
- **Effort**: ~0.5 d.

### A3 — No cumulative token or cost budget, no circuit breaker

- **Picked up**: [#179](https://github.com/yusiwen/TinyCode/issues/179) — S1 (the config surface),
  S2 (enforcement before every provider call, per run and per session), S3 (the status bar shows the
  session limit when one is set), S4 (tests and docs). The **token** half is delivered, and **cost**
  followed in [#181](https://github.com/yusiwen/TinyCode/issues/181) — a provider-reported charge
  carried verbatim, user-declared rates keyed by route and model, and the cache-tier usage detail that
  money has to be computed from, with a call nobody could price counted as unknown rather than as
  zero. Its price-table question was decided in
  [#182](https://github.com/yusiwen/TinyCode/issues/182) — **no vendored table**, with the rejected
  options and the verified inputs recorded in [pricing-decision.md](pricing-decision.md) — and the piece
  that verdict hands over is the schema's missing time dimension,
  [#225](https://github.com/yusiwen/TinyCode/issues/225). **Delivered 2026-10-18**: an entry carries
  optional windows (weekdays and UTC hours) whose rates replace its own, the shipped example declares
  DeepSeek's peak and off-peak pair, and a schedule that overlaps, covers the whole week or leaves a lane
  unpriced is a startup error naming the window. That split narrows this entry's original wording: a price list is *not* the only way to know what a call cost, because a provider
  may report the cost itself, and because a table carrying one input price and one output price is
  wrong for the provider this repository ships by default — DeepSeek prices two input lanes (cache hit
  and cache miss) at a peak rate and an off-peak rate, and one output lane the same way. The evidence
  below is the `7e6b017` baseline, so its `rg` exit code describes
  that tree rather than the current one.
- **Gap**: nothing bounds a run or a session by tokens or money, and nothing stops a run that is
  burning either.
- **Evidence**: `rg -in 'circuit' . -g '!*_test.go'` → exit 1; no cost, spend, price or quota
  accounting anywhere.
- **Already present**: a per-run *step* budget — `MaxSteps` 20 / 50 / 15 / 20 per agent
  (`agent/config.go:64,104,123,140`), enforced at `agent/agent.go:190` — and a per-request output
  cap `MaxTokens = 4096` (`agent/agent.go:105` → `"max_tokens"`, `agent/provider_openai.go:103`).
  Neither is a cumulative budget. **Needed by D7**: a session token budget can end a goal before its
  round cap, so `/goal` has to show both numbers side by side.
- **Effort**: ~1 d.

### A4 — No prompt caching

- **Picked up**: [#279](https://github.com/yusiwen/TinyCode/issues/279) — S1 (`providers[].prompt_cache`
  with `off`/`auto`/`explicit` and a 5m/1h ttl, validated when the provider is built), S2 (a stable
  `prompt_cache_key`, plus one `cache_control` breakpoint after the leading system message in explicit
  mode), S3 (the status bar shows the cache reads a provider reported), S4 (tests and docs).
  **Delivered 2026-10-20**.
- **Gap (corrected)**: the original entry said the system prompt and the JSON Schema of all 25 tools
  are resent every step with no way to cache them. The first half is still true of the *request* — the
  tokens are on the wire on every call — but not of the provider's work: DeepSeek, OpenAI and Gemini
  cache an unchanged prefix automatically, and the message list is append-only within a run, so the
  prefix is already stable. What was missing was a way to **tell** a route to cache: Anthropic-style
  routes (including Anthropic models routed through OpenRouter), Bedrock/Vertex and Alibaba cache only
  content whose block carries `cache_control`, and TinyCode built every message as a plain string. It
  also sent no routing key and displayed no cache activity.
- **Evidence**: at the `7e6b017` baseline, `rg -c 'cache_control'` and `rg -c 'prompt_cache'` → exit 1
  each. The `'cached_tokens'` half is **stale after A2**: the detail is parsed into
  `types.Usage.CachedPromptTokens` (`agent/provider_openai.go`) and priced as its own lane
  (`agent/pricing.go`), but nothing put a cache hint on the wire and nothing showed a hit.
- **Already present**: provider-side automatic prefix caching on DeepSeek, OpenAI and Gemini; the
  cache-hit usage detail from A2 and its cache-read/cache-write prices from A3; a message list that is
  append-only inside a run, so the prefix a provider sees is already stable; and the session token
  counter the cache number now sits beside. A4 adds the request hints and the visibility, not a
  second cache.
- **Effort**: ~2–3 d (source report estimate, unverified).
- **Delivered (2026-10-20)**: `providers[].prompt_cache` selects `off` (the default), `auto` or
  `explicit`, with `ttl` `5m`/`1h` only in explicit. `auto` sends a `prompt_cache_key` derived from the
  model, the leading system messages and the tool schemas — never from the conversation — which is
  OpenAI's routing hint before GPT-5.6 and OpenRouter's sticky-routing key. `explicit` also rewrites
  the last leading system message into one text block carrying
  `cache_control: {"type":"ephemeral"}`; cache order is tools → system → messages, so that single
  breakpoint covers the 25 tool schemas and the system prompt. A value that cannot be honoured
  (unknown mode or ttl, a ttl with `auto`, any enabled mode on a native `ollama` route) stops startup
  with the route named. The status bar shows the session's reported cache reads as
  `tokens: N (M cached)` and stays silent when nothing hit. The model reads byte-identical text; only
  the wire shape changes, and `prompt_cache_key` is absent without a policy.

### A5 — No failover and no provider routing

- **Picked up**: [#285](https://github.com/yusiwen/TinyCode/issues/285) — S1 (route identity and
  resolution: parsing, the resolver, sub-agent routing, session restore), S2 (the failover chain),
  S3 (visibility and the record), S4 (documents and the status row). **S1 delivered 2026-10-24**: a
  `"<route>/<model>"` override now selects the configured provider, an unknown route is a startup
  error, `task` sub-agents resolve their route when they start, and the session file stores the route
  name it can restore instead of the provider's display name (#284). **S2 delivered 2026-10-24**:
  `providers[].failover` is validated at startup (unknown name, self-reference, duplicate, cycle),
  flattened through each listed route's own list, and followed only for a transient failure with
  nothing streamed; each response names the route that served it, so a moved call is priced by that
  route. The native Ollama route now honours the model override it used to ignore. **S3 delivered
  2026-10-24**: a failover prints one terminal/TUI line, `llm.call` names the route that served it
  while `run.start` keeps the plan, a `route.failover` event carries `step`/`from`/`to`/`reason`, and
  `failover-counted.scenario` is the end-to-end gate. **S4 delivered 2026-10-24**: README,
  CODEBASE, `config.example.json`, `docs/trajectories.md` and this entry describe the surface, and the
  entry's row moves to Delivered.
- **Gap**: a provider cannot be failed over automatically, and the provider half of a
  `"<provider>/<model>"` setting is ignored.
- **Evidence**: `SwitchTo`/`SwitchToName` are called only from the `/model` picker
  (`tui/update.go:175`, restored at `tui/model.go:289`); `rg -in 'failover'` → exit 1;
  `main.go:793` takes only the part after the slash (`aCfg.Model = after // use model part, ignore
  provider for now`). These references are pinned to the `7e6b017` baseline and have drifted; the
  strip then lived at `main.go:1004-1011`, and S1 replaced it with `agent.ParseRoute`.
- **Already present**: the per-agent model override **is** read and applied —
  `AgentOverride.Model` (`config/config.go:43-49`) → `main.go:790-796` → `agent/agent.go:116-119` →
  `ChatRequest.Model` — and `task` sub-agents inherit it (`tool/task.go:97`). The source report's
  claim that this key has no routing logic behind it is wrong; only provider routing is missing.
- **Effort**: ~2 d.

### A6 — Only two provider backends

- **Picked up**: [#290](https://github.com/yusiwen/TinyCode/issues/290) — S1 (native Anthropic
  Messages API), S2 (native Gemini `generateContent`), S3 (native Bedrock Converse), S4 (native
  Azure OpenAI), S5 (documents and the status row). **Delivered 2026-10-24.** A route's `type` now
  selects the wire protocol: `"anthropic"` maps the history onto `system`/`tool_use`/`tool_result`,
  reads `text_delta`/`thinking_delta`/`input_json_delta`/`signature_delta`, and keeps the two cache
  counters as their own lanes; `"gemini"` maps `systemInstruction`/`functionCall`/`functionResponse`,
  translates the tool schema into Gemini's upper-case `Schema` enum, and reads `thought` parts,
  `cachedContentTokenCount` and `thoughtsTokenCount`; `"bedrock"` signs Converse and
  ConverseStream with SigV4 and decodes the binary `vnd.amazon.eventstream` framing with both CRCs
  checked; `"azure"` reuses the OpenAI-compatible body and parser behind a deployment path and the
  `api-key` header. A vendor-signed thinking block now travels back on
  `types.Message.ReasoningSignature`, which is what makes extended thinking usable across a tool
  step. The per-backend cache matrix, the credential fallbacks, an unknown `type` and a
  `thinking_budget_tokens` on a backend without the field are validated at startup rather than
  silently dropped.
- **Gap**: no native Anthropic, Gemini, Bedrock or Azure backend. Going through the compatible
  layer loses each vendor's own reasoning fields and its own billing semantics.
- **Evidence**: `rg -il 'gemini'|'bedrock'|'azure'|'vertex'` → exit 1 each; `main.go:727` selects
  `case "ollama"`, everything else is OpenAI-compatible. The selector has moved since; at the commit
  that delivers this entry it is `buildProviderRegistry` in `main.go`, whose type switch names all
  six protocols. The `rg` result describes the `7e6b017` baseline, not the current tree.
- **Already present**: an OpenAI-compatible backend (`agent/provider_openai.go`, raw `net/http`) and
  a native Ollama backend (`agent/provider_ollama.go:192`, `POST /api/chat`). Note that
  `config.example.json:25` configures `"anthropic/claude-sonnet-4"` under `"type": "openai"`, i.e.
  the shipped example routes a Claude model through OpenRouter — not through a native backend.
- **Effort**: ~3–5 d per vendor (source report estimate, unverified). The entry was delivered as four
  backends in one change; the estimate was not re-measured.

---

## B. Context and memory

### B1 — The memory capability exists but is never called

- **Picked up**: [#293](https://github.com/yusiwen/TinyCode/issues/293) — S1 (the config section and
  the user-layer egress gate), S2 (the local store and the tool-layer refusal), S3 (the composition
  root, `/remember` and `/memory`, recall hardening); the endpoint itself became required in #301. The
  adapter's contract moved to its own issue when #293 closed:
  [#302](https://github.com/yusiwen/TinyCode/issues/302) — a real deployment has never been probed, and
  the decoders predate the service's current API.
- **Delivered (2026-10-25)**: `Agent.Memory` is assigned in `main.go` from the resolved section, and the
  recall step injects one system message per run. The gap this entry records — a capability nobody
  called — no longer exists in the tree; the remote adapter's contract does, and is
  [#302](https://github.com/yusiwen/TinyCode/issues/302).
- **Gap**: no cross-session memory in practice. The client is dead code: not registered as a tool,
  not instantiated on any path.
- **Decision (issue #188)**: `memory` is not a tool and is not meant to become one. Recall is an
  agent-layer step — `Agent.Memory` + `MemoryModeAuto`, at the top of `Run`, never a model-callable
  function — so no diagram, table or whitelist may list it among the tools. What is missing here is a
  caller, not a tool definition, and this entry is the record of that gap.
- **Decision (2026-10-25)**: the caller being missing is deliberate for now. v1 gets one write path,
  `/remember`, and automatic end-of-turn extraction waits for B3 — see
  [memory-decision.md](memory-decision.md), which also names the reopen condition.
- **Where the deferred write path stands (2026-11-03)**: B3 landed on 2026-10-26, so one half of that
  document's reopen condition is met. The other half — F1 comparing a run with memory against one
  without — is still open, so the decision has not been revisited and nothing in the tree changed:
  `/remember` is still the only writer, and automatic extraction has no issue. When F1 can run that
  comparison, the reopen is a measurement, not a re-litigation.
- **Evidence**: `HTTPMemoryClient` is referenced only by its own file, its own test and `CODEBASE.md`;
  `Agent.Memory` (declared `agent/agent.go:21`, read at `agent/agent.go:264-265`) is never assigned
  outside that declaration, and `NewHTTPMemoryClient` has no non-test caller; no `memory` key exists in
  `config.example.json` or `config/`. The last artefact that named a `memory` tool — the TUI
  housekeeping whitelist at `tui/update.go:578` — was removed by #188, so no tool list names it now.
- **Already present**: `agent/memory.go` implements `Remember`, `Recall`, `Forget` and `List` against
  a remote HTTP service. Wiring is cheap; the design question below is not.
- **Effort**: ~1–2 d to wire.

### B2 — No local memory backend

- **Picked up**: [#293](https://github.com/yusiwen/TinyCode/issues/293) — `agent/memory_local.go`
  (JSONL, one shard per project, bounded by entries and bytes, real delete), the tool-layer refusal,
  and `/memory` to list and remove.
- **Delivered (2026-10-25)**: the local backend exists and is the default; `/memory` lists what it
  holds with the id `Forget` takes, and `/memory forget <id>` removes a fact. "Approve what is
  remembered" is list-and-delete rather than an approval queue, because the only writer is the user
  ([memory-decision.md](memory-decision.md)). Deleting on the remote backend still reports an
  unsupported error, which belongs to
  [#302](https://github.com/yusiwen/TinyCode/issues/302)'s contract work.
- **Gap**: the only backend is a remote HTTP service, so offline, self-hosted and
  privacy-sensitive use is impossible; there is also no way to see, review or approve what is
  remembered.
- **Evidence**: `MemoryStore`'s only implementation is `HTTPMemoryClient` (`agent/memory.go:74-120`),
  defaulting to `https://memory.yusiwen.cn/dp-api`, bank `hermes` (`agent/memory.go:15-16`) — that
  default no longer exists: `base_url` is required and the bank comes from config, see the
  **Picked up** line above;
  `Forget` is a no-op that returns nil (`agent/memory.go:102-105`), so deletion is not merely
  unexposed but unimplemented; `rg -il 'sqlite|local.?memory|memory.?backend'` → exit 1.
- **Decision (2026-10-25)**: the local store is the only writer in v1, and its writer is the user
  (`/remember`), so "approve what is remembered" means list and delete, not an approval queue — see
  [memory-decision.md](memory-decision.md).
- **Effort**: ~3–5 d.

### B3 — No embeddings, vector search or rerank

- **Picked up**: [#297](https://github.com/yusiwen/TinyCode/issues/297) — S1 (the `memory.embedding`
  section and its egress rule, the OpenAI-compatible and Ollama embedder clients, the `SemanticMemory`
  wrapper with backfill and the weighted rerank, and the fallback to lexical recall when the endpoint
  fails).
- **Delivered (2026-10-26)**: recall is semantic when `memory.embedding` names an endpoint, and the
  machinery is general — an `Embedder` interface, cosine over stored unit vectors in a sidecar keyed by
  model, and a rerank stage over the union of the semantic and lexical candidates. What it is wired to is
  memory, the only store this repository has: applying it to **file** context needs the repository index
  B4 records, and this entry adds none. Rerank here is a weighted blend, not a cross-encoder. It was
  measured on 2026-10-26 with two local models ([memory-bench.md](memory-bench.md)): a paraphrase query
  that the lexical ranker answers 0 of 6 times lands in the top three 4 of 6 times with
  `nomic-embed-text` and 3 of 6 with `bge-m3`, and the cross-lingual group goes from 0 of 4 to 1 of 4
  and 4 of 4 respectively — the difference there is the model, not the store.
- **Gap**: context can only be a whole file or a keyword hit; there is no semantic retrieval.
- **Evidence**: `rg -il 'embedding'|'cosine'|'rerank'|'faiss'|'hnsw'|'knn'|'nearest neighbor'|'dot
  product'` → exit 1 each.
- **Already present**: Levenshtein string similarity, used to anchor fuzzy edits
  (`tool/edit.go:332,367,698-700`) — unrelated to vector similarity.
- **Effort**: ~5–8 d.

### B4 — No repository index or repo map

- **Spiked 2026-10-28** ([#308](https://github.com/yusiwen/TinyCode/issues/308)): **no-go for an
  injected repo map**, under the condition the issue registered before the run. Six cross-file tasks with
  hidden suites, ten packages of unrelated padding each, and two arms (`build`, `build` + a 2000-token
  symbol map in the prompt): both solved 6/6, and the map arm raised tokens per solved task by 35%
  (298,671 → 402,779). The verdict and its two qualifications — the corpus had no headroom left, and the
  cost figure rests on one 35-step attempt while the median run got cheaper — are in
  [repo-index-spike.md](repo-index-spike.md), which also states the three conditions under which this
  entry reopens (a corpus that defeats the baseline, at least three reps per cell, and the callable
  tool surface instead of the injected map, which was never built).
- **Gap**: no tree-sitter, no symbol index, no call graph, no repo map. The agent cannot answer
  "who calls this symbol" or "what does changing this affect".
- **Evidence**: searches for `tree-sitter`, `symbol.?index`, `call.?graph`, `codebase.?index`,
  `repo.?map`, `go/parser`, `go/ast` → exit 1 each at the baseline — **(2026-11-03)** the last two no
  longer hold: the spike's map digest parses with `go/parser` and `go/ast`
  (`eval/runner/spike.go`). That is evaluation tooling under `eval/`, not a surface the agent can call;
  the product still has no symbol index or call graph, which is what this entry records;
  `search_files` ladders `rg` → `grep` → Go
  `filepath.Walk` (`tool/filesystem.go:196,243-262,370`), i.e. text search; the four LSP tools are
  per-file point queries (`lsp/tools.go:17-20` — definition, references, hover, document symbols).
- **Already present**: gopls maintains its own index, but this repository builds none and exposes no
  repo-map or call-graph surface.
- **Not this entry**: the position-free half of the question — a directory-listing/glob tool, explore's
  access to one, and `workspace/symbol` or call hierarchy through an already-running server — needs no
  index, so it is recorded as **B7** (#434) instead of being held behind this entry's reopening
  conditions.
- **Effort**: ~8–15 d. The largest single bet in this document — see the note on spikes below.

### B5 — Context management has a single strategy

- **Picked up**: [#306](https://github.com/yusiwen/TinyCode/issues/306) — S1 (turn-level `/pin`,
  `/unpin` and `/drop`, and a compressor that keeps pinned groups verbatim), S2 (compaction of the run's
  own messages — the part D7 depends on — the summarizer's spend now counted, and pins carried through
  the session file), S3 (a compression preview that calls no model — it reads the same partition
  `compressHistory` executes), S4 (a path-targeted unload, split out of S2 because the command channel it
  assumed does not exist). **S1–S4 landed** (2026-10-28 … 2026-10-31); the entry is delivered.
- **Delivered (2026-10-31)**: the single strategy is now four surfaces — turn-level `/pin`, `/unpin` and
  `/drop` (pins survive compression and a resume), compaction of the run's own messages at a step
  boundary, `/compress preview` (it reads the same plan the compression executes, and makes no model
  call), and `/keep <path>`, which keeps a file's tool reads verbatim through a compaction. The
  summarizer's spend, which used to be invisible to the budgets, is counted. The one thing not built is a
  *mid-run* command to unload a file: the run owns its messages and the TUI refuses commands while it
  runs, so the rule is set before the run instead — recorded in #306's S4.
- **Gap**: compression is automatic and all-or-nothing. No `/drop`, no `/pin`, no unloading by
  message or by file, and no preview of what a compression would discard.
- **Evidence**: one strategy, `compressHistory` (`agent/compression.go:59`) — head, LLM-summarized
  middle, tail — triggered at `CompressionThreshold`, default 500000 of a 1000000 window
  (`config/config.go:164-165`), falling back to `ContextLength/2` (`main.go:140-141`) and
  re-derived as `limit/2` after a context-length downgrade (`agent/compression.go:238`);
  `rg '"/drop"|"/pin"|unload'` → exit 1.
- **Already present**: `/compress` triggers the same strategy by hand (`tui/update.go:1050`).
  **Needed by D7**: continuation round after round depended on compaction running *inside* a run, not
  only before one starts. S2 supplies it (`compactRunMessages`), so that part of D7's prerequisite is no
  longer missing; mid-run steering landed separately
  ([#269](https://github.com/yusiwen/TinyCode/issues/269), 2026-12-06) and is not part of this entry.
- **What carries through it**: the control surface is delivered, the content is still free prose with
  no anchors, and the trigger is a literal default over a `len/4` estimator — recorded as **B9** (#436)
  and **B10** (#437).
- **Effort**: ~3–5 d.

### B6 — Truncation is fixed, not budget-aware

- **Picked up**: [#304](https://github.com/yusiwen/TinyCode/issues/304) — one slice: a token budget
  beside the line and byte caps, the output's last lines kept beside the head, and a deterministic count
  of what fell between them.
- **Delivered (2026-10-28)**: the preview is bounded by `truncation.max_tokens` (default 4000) as well as
  by lines and bytes, keeps `tail_lines` (default 20) of the end, and replaces the old "N bytes
  truncated" with "N of M lines omitted (E mention an error, W a warning)" — a `regexp` scan over the
  dropped lines, not a model call. A head-only preview used to drop the panic at the end; it no longer
  does.
- **Gap**: truncation is a line/byte cap, not a token budget, and there is no structured summary in
  place of raw text.
- **Evidence**: `config.example.json:53-57` sets `max_lines` 2000, `max_bytes` 204800,
  `output_dir` `/tmp/tinycode/truncated`, matching the code defaults (`agent/truncate.go:15-25`);
  overflow is written 0600 to a unique file and the tool result carries a head-only preview plus a
  `[TRUNCATED] Full output saved to: … Use read_file with offset/limit` pointer
  (`agent/truncate.go:53-99`).
- **Already present**: the limits are configurable through `SetTruncationConfig`
  (`agent/truncate.go:29-40`), which ignores zero or negative values — so truncation can be moved
  but not disabled.
- **Effort**: ~1–2 d.

### B7 — Navigation has no position-free query, and no directory listing

- **Filed**: [#434](https://github.com/yusiwen/TinyCode/issues/434) — 2026-12-23, not started. Recorded
  from an audit of what a million-line repository asks of a harness; it is the half of B4 that needs no
  index, so filing it does not reopen B4.
- **Gap**: the first two questions a run asks — what does this tree look like, and where is this symbol —
  have no query that answers them without a position already in hand. There is no directory-listing or
  glob tool, so a tree is listed with `bash`'s `ls`/`find` or guessed at from content; the `explore`
  sub-agent has neither, since its permission set allows `read_file` and `search_files` only; and the
  four LSP tools are one file-symbol query plus definition/references/hover, all three of which reject a
  call without `file_path`, `line` and `character`. `workspace/symbol` and call hierarchy were never
  built.
- **Evidence**: `grep -rn 'Name: *"glob"\|Name: *"list_dir"\|Name: *"list_files"' --include='*.go' tool/ agent/`
  → 0; `grep -rn 'workspace/symbol\|WorkspaceSymbol\|callHierarchy\|CallHierarchy' --include='*.go' lsp/`
  → 0; `agent/config.go:139-144` (explore's two allowed tools) and `agent/config.go:131` (its stated
  method is `search_files`); `lsp/tools.go:17-20` and `:78` (position required). B4's spike
  ([#308](https://github.com/yusiwen/TinyCode/issues/308)) measured an injected symbol map and named
  this tool surface as the arm that was never built ([repo-index-spike.md](repo-index-spike.md)).
- **Already present**: `search_files` laddering ripgrep → grep → `filepath.Walk`
  (`tool/filesystem.go`); `lsp_symbols` on one file; references and definition once a position is known.
- **Effort**: ~2–4 d for a glob/list tool and the explore permission; a day or two more for a symbol
  query with a non-LSP fallback.

### B8 — Project context reaches the primary agent only, is read from the working directory only, is injected at startup only, and has no cap

- **Filed**: [#435](https://github.com/yusiwen/TinyCode/issues/435) — 2026-12-23, not started.
  [#442](https://github.com/yusiwen/TinyCode/issues/442) (per-read injection) was folded into this entry
  as S4–S6 on 2026-12-25.
- **Gap**: four defects on the one path that decides what a run knows about the project. (1) A
  sub-agent is injected with neither `<project-context>` nor the skills index: both are appended to the
  primary agent's config, while `tool/` copies the registry entry for the sub-agent, which carries
  `explore`'s or `general`'s built-in prompt instead. (2) The context file is read from the working
  directory only — no ancestor walk, no nested merge — and returned whole, with no length limit: a
  144 KB `CODEBASE.md` under one of the three names is injected into every request verbatim. (3) The
  synchronous sub-agent timeout is a package constant (120 s) with no config key. (4) The context is
  injected only at composition time: reading a file says nothing about the instructions that govern its
  directory, so on a monorepo a run working inside `services/billing/` never sees
  `services/billing/AGENTS.md`. And once S2 merges nested files at startup, every subtree's file becomes
  a per-request cost whether or not the run touches that subtree — the per-read path avoids both.
- **Evidence**: `internal/compose/compose.go:175-185` (injection, `aCfg` only); `tool/task.go:150-163`
  (`subCfg := *cfg`, no `SystemPrompt` copy) and `tool/task.go:14-20` (`syncTaskTimeoutDefault`);
  `agent/agent.go:338-349` (`New`'s generic default prompt); `agent/config.go:125-155` (the sub-agents'
  own prompts); `internal/compose/helpers.go:16-25` (`projectContext()`, `filepath.Join(".", name)`);
  `tool/filesystem.go:60-125` (`ReadFile` returns the line header and the window only; `readSandboxed`
  is shared with `tool/edit.go:97`, `tool/apply_patch.go:96`, `tool/overwrite.go:65` — no directory
  instruction lookup); `grep -rn 'TaskTimeout' config/` → 0.
- **Already present**: the loader, its four tests (precedence included), and the skill index — the
  wiring exists and stops one hop short.
- **S1 — sub-agent inheritance**: a sub-agent run gets the same `<project-context>` and skills index as
  the primary, injected where the primary's is.
- **S2 — layered loader and cap**: ancestor and current directory both apply, nearest wins, and the
  injected context is bounded by a named cap that the request shows.
- **S3 — timeout knob**: `task_timeout` as a config key, defaulting to today's 120 s.
- **S4 — per-read discovery** (from #442): `read_file` walks from the read file's directory up to the
  project root for `AGENTS.md` / `CLAUDE.md` / `.tinycode.md` and prepends the nearest
  not-yet-injected file(s) to that tool result as a bounded block headed by its path — not as a system
  message, so the block stays tied to the path it governs and truncates with the read result. The write
  tools share `readSandboxed` but do not return file content; scoping them is not part of S4.
- **S5 — once per directory per run** (from #442): the run records which directories were injected, so a
  second read under `sub/` does not repeat the block; the record survives compaction (`/keep <path>` is
  the precedent), and a resumed session may re-inject rather than trust a stale flag.
- **S6 — per-read cap, switch and sub-agents** (from #442): a named per-block cap (e.g. 4 KiB, truncated
  with a visible marker) and a `per_read_context: false` config switch to turn per-read injection off
  while leaving the startup injection unchanged; `explore` and `general` call the same `read_file`, so
  they get it for free — asserted, not assumed.
- **Boundary**: B7 (#434) owns position-free navigation — knowing which directories exist; this entry
  owns which instructions apply to a path, at startup and on read. #442 kept the two paths in separate
  issues and said they should be merged if B8 S2 lands as on-read loading rather than a startup merge;
  folded here, S4–S6 cannot be built twice.
- **Acceptance**: a `MockLLM` test asserts the sub-agent's first request carries `<project-context>` and
  the skills index; a root and a subdirectory `AGENTS.md` both apply with the nearest winning; a context
  larger than the cap is truncated with a visible marker; reading `sub/a.go` returns the `sub` block,
  reading `sub/b.go` in the same run does not repeat it, and reading `top.go` returns only the root
  file; a `per_read_context: false` setting removes the per-read block and leaves the startup injection
  unchanged; the per-read block survives a compaction that keeps the read in context, or is re-injected,
  and the chosen behaviour is asserted; an `explore` sub-agent's `read_file` result carries the block;
  changing `task_timeout` changes the deadline.
- **Effort**: ~0.5 d for S1 and S3; ~2–3 d for S2 with its tests; ~1.5 d for S4–S6 (S4–S5 ~1 d, S6
  ~0.5 d).

### B9 — Compaction writes free prose with no anchors

- **Filed**: [#436](https://github.com/yusiwen/TinyCode/issues/436) — 2026-12-23, not started.
- **Gap**: the only mechanism that carries knowledge across a run or session boundary produces free
  text: no schema (a fact can be dropped silently), no `path:line` anchors (a claim cannot be
  re-verified after compaction and has to be re-read), and nothing is written to disk (a resumed session
  does not have it). The four things a large-repo task needs — facts, live assumptions, ruled-out
  directions, next action — are what a prose summary drops first.
- **Evidence**: `agent/compaction.go:96` and `agent/compression.go:231` (the two instructions, both
  capped at 1024 tokens); the result is re-injected as `[COMPACTED RUN — REFERENCE ONLY]` /
  `[COMPRESSED HISTORY — REFERENCE ONLY]`; `grep -rn 'handoff\|state\.md\|path:line' --include='*.go'
  agent/ tool/` → 0.
- **Already present**: B5's control surface — `/pin`, `/unpin`, `/drop`, `/keep <path>`, and a
  no-model-call preview — and the rule that a failed compaction leaves the run alone.
- **Effort**: ~3–5 d.

### B10 — The compaction trigger rests on a fixed default and a `len/4` estimator

- **Filed**: [#437](https://github.com/yusiwen/TinyCode/issues/437) — 2026-12-23, not started.
- **Gap**: `ContextLength: 1000000` and `CompressionThreshold: 500000` are literals in the default
  config ("50% of context" written as a comment, not as a rule), so a model with a different window
  inherits a threshold chosen for a 1M one, and the only adaptation happens after the provider refuses.
  The estimator is `len(text) / 4` — over-counting CJK (about one token per 1–2 characters),
  optimistic for dense code and JSON arguments — so the trigger fires early or late by the
  repository's language, and the run cannot tell which.
- **Evidence**: `config/config.go:781-782`; `agent/compression.go:18-20` (`EstimateTokens`);
  `agent/compression.go:322-324` (threshold re-derived as `limit / 2` only after a context-length
  downgrade).
- **Already present**: the 50% ratio as a deliberate choice, the downgrade path that reacts to a refused
  request, and `discoveredCtxLen` never rising again.
- **Effort**: ~1–2 d.

---

## C. Engineering loop

### C1 — No checkpoint and no undo

- **Gap**: edits land straight on disk. There is no per-step snapshot and no way to return to the
  state before the last tool call — the single hardest gap in this document, because it is what a
  user must trust before letting the agent write.
- **Picked up**: [#234](https://github.com/yusiwen/TinyCode/issues/234) — S1 (the store, the
  pre-images and a restore), S2 (`/undo` and `--undo`), S3 (documents, retention and the boundary).
  **Delivered.** Every file tool's write records the bytes it is about to replace, through the one
  choke point all four write sites and the delete operation pass through, so no path can forget; a
  context without a tool-call scope records nothing, and a pre-image that cannot be read refuses the
  write rather than performing it unundoably. `/undo` lists the files and confirms before restoring,
  `--undo` does the same without a TUI, and marking the call undone in its own manifest is what makes
  the next undo reach the call before it. The store sits outside the project root (`checkpoint_dir`,
  default `~/.tinycode/checkpoints`), is not a tool path — a write to it is refused with
  `ask: reserved`, and only `sandbox_full_access` bypasses that — and is bounded to 50 calls or
  64 MiB per project, dropping the oldest **already-undone** calls first and then collecting objects
  nothing references. A call that can still be undone is never dropped, so the bound loses to
  undo-ability on purpose. The boundary is stated where a user reads it,
  [checkpoints.md](checkpoints.md). A `bash` command's writes were the boundary this entry named as
  unfinished; [#238](https://github.com/yusiwen/TinyCode/issues/238) closed it by snapshotting the
  project tree before a command and diffing after it, bounded per file and per snapshot, with the
  skip reported in the tool result. What remains is named there: paths outside the project root, and
  effects outside the filesystem.
- **Evidence**: `rg -qi 'checkpoint' .` → exit 1; the 17 TUI slash commands (`tui/model.go:193-205`)
  contain no `/undo`; `edit` and `apply_patch` write through `writeSandboxed` (`tool/edit.go:156`,
  `tool/apply_patch.go:180` → `tool/sandboxio.go:52-93`), which renames a temp file over the target
  and removes the temp — the previous bytes are never retained, and the atomic replace is a
  property of the write, not a recovery mechanism. The evidence below is the `7e6b017` baseline, so
  its `rg` exit code describes that tree rather than the current one.
- **Already present**: `SnapshotBaseline` (`lsp/touch.go:176-179`) snapshots *diagnostics* for
  delta reporting, not file content. Design note: `.tinycode/` is already in `.gitignore`, so a
  shadow repository under it would be invisible to the user's own git.
- **Effort**: ~5–8 d.

### C2 — No automatic change preview and commit loop, and no remote operations

- **Picked up**: [#316](https://github.com/yusiwen/TinyCode/issues/316) — S1 (a run-scoped change report
  and the run-end line), S2 (`/commit` with a scoped stage, and `git_commit paths`), S3 (`/push`), S4
  (`/pr`), S5 (the documents). Push and pull request are **user commands**, not model-callable tools: the
  model prepares the branch and the commit, and the user spends the credentials.
- **Delivered (2026-11-03)**: `/changes` reports the working tree with each file labelled by whether this
  run's tool calls wrote it (checkpoint manifests filtered by session and by the run's start time);
  `/commit` stages exactly those files behind one confirmation, and `/commit --all` is the explicit
  everything-form; `/push` refuses the default branch and uses `--force-with-lease`; `/pr` runs
  `gh pr create` or prints the compare URL when `gh` is absent. The run-end line names the run's own
  files and nothing else, and it is a line rather than a dialog because the idle driver can finish a
  round unattended. [git-loop.md](git-loop.md) is the user's page.
- **Gap**: no run-end diff summary with a prompt to commit, and the git toolset cannot push or open
  a pull request.
- **Evidence**: exactly five git tools, all in `tool/git.go` — `git_status`, `git_diff`,
  `git_commit`, `git_branch`, `git_log`; `rg -F 'push' tool/git.go` → exit 1; no `gh` invocation.
- **Already present**: `git_diff` previews and `git_commit` runs `git add -A` + `git commit`
  (`tool/git.go:38,65-83`), so a *manual* preview-then-commit loop already exists. What is missing is
  the automatic loop and the remote half.
- **Effort**: ~3–5 d.

### C3 — No isolation for parallel execution

- **Picked up**: [#322](https://github.com/yusiwen/TinyCode/issues/322) — S1 (attribution and conflict
  detection), S2 (a worktree per writing sub-task), S3 (merge back, and say what happened), S4 (the
  documents). **S1 landed 2026-11-04**: a delegated task's writes carry its label in the checkpoint
  manifest (the label is part of the manifest's identity, which also fixes a collision between a
  sub-agent's run numbers and its parent's), and a task whose files another task in the same parent run
  wrote reports the overlap instead of leaving a silent lost update. S2 is split: **the root a call is
  fenced against travels with the call** (`rootFor(ctx)`, `bash` runs in it when no `workdir` is given, a
  relative path resolves against it, and the command snapshot captures it), and **a writing sub-task gets
  its own git worktree** beside the repository (`parallel.worktrees`, off by default) while read-only
  agents get none and a non-git project says so in the result; and **the work is merged back**: the tree is
  staged, diffed against `HEAD` and applied to the main tree, a path another task in the same run already
  applied is refused and the tree is kept, and the result says which happened. The background path gets the
  same treatment by carrying the starting call's policy and run number. [parallel.md](parallel.md) is the
  user's page; the boundaries it names — no three-way merge, the language server still process-wide, kept
  trees not garbage-collected — are the entry's honest edge.
- **Gap**: sub-agents share one working directory, so two parallel `task` calls can write the same
  file. No worktree isolation, no file locks, no conflict detection or merge.
- **Evidence**: sub-agents are in-process goroutines (`tool/task.go`, `tool/bgtask.go`) sharing the
  process working directory; no `flock`, `FileLock` or `TryLock`; no `os.Chdir` outside tests; the
  only directory control is the per-call `workdir` argument (`tool/bash.go:306-307`).
- **Note**: the empty `.worktrees/` directory at the repository root is an artefact of the agent
  workflow, not a product location waiting to be implemented — it is git-ignored (issue #167).
- **Effort**: ~5–8 d.

### C4 — No user-configurable hooks and no session lifecycle events

- **Picked up**: [#318](https://github.com/yusiwen/TinyCode/issues/318) — S1 (the runner, `pre_tool_use`
  and `post_tool_use`, and the user-layer-only config rule), S2 (`stop`, `session_end`, `/hooks`), S3 (the
  documents). **Delivered 2026-11-03**: the runner, `pre_tool_use`/`post_tool_use`/`stop` at the loop's
  boundaries, `/hooks` to list them, and `session_end` once per process from every exit path (TUI and
  one-shot alike). The user-layer rule, the fail-closed refusal, the bounded timeout and the output
  truncation are in [hooks.md](hooks.md), which is the user's page.
- **Gap**: a user cannot declare "run gofmt after a `.go` write", "run the gate before a commit" or
  "export the trace at session end".
- **Evidence**: no `PreToolUse`/`PostToolUse`; no `hook` key in `config/config.go` or
  `config.example.json`; `OnSession`, `OnStart`, `OnExit` → exit 1.
- **Already present**: in-process `StreamCallbacks` (`types/types.go:45-52`) already provide
  `OnToolCall` before each tool (`agent/agent.go:328`), `OnToolResult` after it
  (`agent/agent.go:388`) and `OnStepDone` per step (`agent/agent.go:444`), wired by the TUI
  (`tui/update.go:1377-1398`). They drive display only and are not user-extensible — that is the gap.
  **Needed by D7**: the continuation driver needs a turn-end seam; the TUI's `StreamDone` is this
  bundle's only one, and a general lifecycle event remains this entry's gap.
- **Effort**: ~2–3 d.

### C5 — No test feedback loop

- **Picked up**: [#320](https://github.com/yusiwen/TinyCode/issues/320) — S1 (the `verify` package:
  discovery, a bounded run, a report), S2 (the `run_tests` tool, `test.auto_after_write`, `/test`), S3
  (the documents).
- **Delivered (2026-11-04)**: the project's suite is discovered (`test.command`, then `go.mod`,
  `package.json`'s test script, a `Makefile` target) and run within bounds — a timeout that survives a
  child holding the output pipe, and a tail of the output instead of the whole thing. The model asks with
  `run_tests`; the loop appends the summary to a successful write when `test.auto_after_write` is on, which
  is the feedback the entry asked for; `/test` runs it on demand off the event loop. [tests.md](tests.md)
  is the user's page.
- **Gap**: after a change, nothing discovers and runs the project's tests, and a test failure is
  never fed back to the model.
- **Evidence**: no product-source reference to `go test`, `runTests` or `testCommand`; only
  `Makefile` development targets.
- **Already present**: compile-level diagnostics *are* fed back — `edit`, `apply_patch` and
  `write_file` capture a baseline before the write and append the delta to the tool result
  (`tool/edit.go:163-167`; baselines at `tool/edit.go:105`, `tool/apply_patch.go:174`,
  `tool/filesystem.go:165`), ERROR severity only and capped at 20 per file
  (`lsp/formatter.go:8,17,28-31`). The gap is tests, not diagnostics.
- **Effort**: ~3–5 d.

### C6 — Isolation has only one tier

- **Picked up**: [#327](https://github.com/yusiwen/TinyCode/issues/327) — S1 (the tier on the policy, the
  probe, the config and the report), S2 (spawn commands in the container with mounts and limits), S3 (a tier
  per agent: `explore` read-only on the container), S4 (the documents). **S1 landed 2026-11-05**: the tier is
  a policy field resolved once per run (`kernel` by default, `auto` falls back, a named `container` refuses
  when the host cannot provide it), the probe is a bounded `docker info` cached per runtime and injectable in
  tests, and `/sandbox` reports the tier with the reason. **S2 landed too**: the command spawns as
  `run --rm --init --pull never --network <none|bridge>`, as the caller's uid/gid, with the project mounted at
  `/work` (read-only when the run's mode is) and a tmpfs for scratch and the toolchain caches; the argv is
  built from the configuration and the policy alone, and a gated test (`CONTAINER_TEST=1`) proves it against
  a real runtime. **S3 and S4 landed too**: a delegated read-only agent narrows to the container by itself
  (read-only mount, network off — a narrowing grants nothing, so it needs no flag) and keeps the session's
  tier when the host cannot provide one; `/sandbox` reports both, and [tiers.md](tiers.md) is the page for the
  ladder, its costs and what it does not promise.
- **Gap**: no container, VM or remote execution backend, and no way to escalate to a deliberately
  wider or narrower confinement tier.
- **Evidence**: no `docker`, `podman`, `ssh`, `qemu`, `firecracker` or `nsenter`; `SandboxFullAccess`
  appears only as a declaration and in comparisons (`types/types.go:87`, `tool/sandbox.go:285`,
  `tool/sandboxexec.go:181`) with no assignment anywhere, and the mode is chosen unconditionally
  (`agent/agent.go:177-179`).
- **Already present**: the mode is *honoured* when supplied — `tool/sandboxexec.go:181-184` runs an
  unconfined bash — so it is a reachable library value, not dead vocabulary. Linux command
  confinement is real: path fence plus Landlock (`tool/confinement_linux.go`).
- **Effort**: ~10–15 d.

### C7 — No command confinement on macOS

- **Picked up**: [#247](https://github.com/yusiwen/TinyCode/issues/247) — S1 (the Seatbelt profile, the
  launcher through `sandbox-exec`, and a capability answer that is a smoke run), S2 (the real-kernel
  acceptance test and the documents that said macOS had no mechanism). **Delivered 2026-10-18**: the
  launcher renders a profile from the same mode and roots a Linux launcher turns into a Landlock
  ruleset — `(deny file-write*)`, `(literal "/dev/null")`, then one `(subpath …)` per **resolved** root,
  because Seatbelt matches the path the kernel resolved and `/tmp`, `/var`, `/etc` are links into
  `/private` — and re-execs through `/usr/bin/sandbox-exec`, which execvp's the command so its
  `argv[0]` survives as it does on Linux. Because the default was already derived from the capability
  rather than from the platform name, the config change this needed was none: the mechanism landing is
  what flips `confine_commands`. `make test-tui-confine`, which skipped here with a printed reason, now
  passes on macOS, asserting on the filesystem after the real binary exits. It is accepted with its
  deprecation stated: `sandbox-exec` is Apple's and deprecated, and every failure path refuses the
  command rather than running it unconfined, so the worst case is a host that refuses commands instead
  of one that silently frees them.
- **Gap** (the state before #247): the component walk confines the agent's own opens, but nothing
  confined a command the agent spawns. Command confinement was off by default on macOS, and turning it
  on yielded a capability refusal.
- **Evidence**: no `sandbox_init`, no Seatbelt or libsandbox binding; `tool/confinement_other.go` is
  `//go:build !linux` and returns `launcherFail("no kernel file-boundary mechanism for subprocesses
  on this platform")` with `commandConfinementAvailable() == false`. The four `sandbox-exec` matches
  are this repository's own launcher constant, `SandboxLauncherCommand = "__sandbox-exec"`
  (`tool/sandboxexec.go:21`) — Apple's `/usr/bin/sandbox-exec` was never invoked.
  **Updated 2026-10-18**: it is, by #247, which is what `confinement_darwin.go` is; the counts above
  are the `7e6b017` baseline this entry was written against.
- **Already present**: the macOS component walk (`tool/pathbeneath_walk.go`), reported as
  `ContainmentKernel` (`tool/containment_darwin.go`). Documented as a limit at `docs/sandbox.md:375`.
- **Effort**: ~5–8 d.

### C8 — No Windows support

- **Picked up**: [#356](https://github.com/yusiwen/TinyCode/issues/356) — the module
  already type-checked for Windows (every syscall sits behind a build tag), so what was missing was
  everything after "it compiles". Landed so far: `windows-amd64` and `windows-arm64` make targets and
  cross-matrix entries, a `windows-latest` job that builds and vets the module and compiles the test
  binaries, `internal/shell` as the one place that resolves the POSIX shell (`bash -c`, then `sh -c`,
  with a refusal that names the dependency), the `bash`/verify/hook call sites routed through it, the LSP
  language probe rewritten to ask `os.Stat` and `filepath.Glob` instead of shelling out, the
  root-detection rule reading both path conventions, `expandPath` preferring `HOME`, and the PTY
  verification tests behind `//go:build !windows`. `docs/windows.md` states what works and what the
  boundary means where there is no kernel mechanism (build mode unconfined, plan mode refuses commands).
  The suite followed in [#359](https://github.com/yusiwen/TinyCode/pull/359): the Unix-assumption groups
  in [#358](https://github.com/yusiwen/TinyCode/issues/358) were worked through one at a time — file
  modes, redirectable cache directories, a desktop notifier, POSIX stub scripts, separator expectations,
  symlink privileges, the eval corpus — and each is now a skip with its reason through
  `internal/testenv`, or a fix where the failure was a real bug (a file replace Windows refused, a
  kept-path comparison that crossed separators, a test that pasted a path into hand-written JSON).
  **The whole suite runs green on Windows.**
- **Gap**: no Windows build target and no platform-specific files.
- **Evidence**: `Makefile:16-19` lists linux-amd64, linux-arm64 and darwin-arm64; no `*_windows.go`
  (control: three `*_darwin.go` files exist); the CI cross matrix matches
  (`.github/workflows/main.yml:146-148`).
- **Effort**: ~10–20 d.

### C9 — A full-file write replaces whatever is on disk, whatever the session has read

- **Picked up**: [#387](https://github.com/yusiwen/TinyCode/issues/387) — S1 recorded what a session
  read and refused a `write_file` whose payload would drop lines the session never saw, with `force`
  as the stated way past it; S2 added the `require_read` rung.
  [#389](https://github.com/yusiwen/TinyCode/issues/389) made the record survive `--resume`, and
  [#391](https://github.com/yusiwen/TinyCode/issues/391) made `/sandbox` name the mode in force.
- **Delivered 2026-12-01** (#388, #393, #394): `internal/readstate` holds the line windows and the
  checksum each was read at, per session/task/path; `read_file` records what it showed, the loop drops
  the claim when the harness truncates the result before the model receives it
  (`agent/readview.go`), and `write_file` refuses what the record proves incomplete before any
  pre-image is written or `/undo` entry exists. `session.Session.Observations` carries the record
  through a save and `TuiModel.adoptSession` restores it, so a resume keeps the guard while a fork
  starts without one; a rename carries it to the new id. `write_guard` selects `off`, `partial`
  (default) or `require_read`. Gates: `tool/writeguard_test.go`,
  `internal/readstate/readstate_test.go`, `session/observations_test.go`,
  `tui/resume_guard_test.go`, and the `resume-guard`, `resume-guard-partial` and `sandbox-command`
  scenarios. Boundaries: `bash` reads and writes are invisible to it, `edit`/`apply_patch` are bounded
  and content-verified instead of gated, and keeping a read through **compaction** is
  `KeptPaths`' question (B5/S4), not the guard's.
- **Gap**: `write_file` replaced the whole file from any payload the model produced. `read_file` hands
  out windows, so a model that had read lines 61-420 of a 900-line file could write back 420 lines and
  delete the rest, and the only feedback was `Wrote N bytes`. Nothing recorded what a session had
  read, and the checkpoint store — which makes that loss recoverable — cannot tell the actor that
  caused it.
- **Evidence** (at `513efd5`, the `master` before #387): `tool/filesystem.go:137` — `WriteFile` gates
  the path, snapshots the LSP baseline and writes, with no check of what was read (`ReadFile` at
  `tool/filesystem.go:21` is where a window is served); `git grep -c 'readstate\|readSet\|seenFiles'
  513efd5 -- '*.go'` → exit 1, no read record existed anywhere; the session file carried the
  transcript, todos, goal and kept paths but nothing about reads (`session/session.go:19`).

---

## D. Interaction and multimodality

### D1 — No image input

- **Picked up**: [#354](https://github.com/yusiwen/TinyCode/issues/354) — `types.Image` on the user
  message, sniffed media type, 4 MiB and four per message; serialization in all five backends
  (OpenAI-compatible `image_url` data URL, Anthropic base64 source, Gemini `inlineData`, Bedrock
  Converse image block, Ollama `images`); `--image` on the command line and `/image` in the TUI;
  the bytes persist in the session file, so a resume keeps them. **Delivered 2026-11-15.** The type is
  sniffed from the bytes, not the extension, so a `.png` that is a PDF is refused as a PDF; SVG and PDF
  are refused on purpose. `read_file` stops returning a picture's bytes as lines and names the
  attachment path instead. Limits, documented in `docs/images.md`: no clipboard paste or drag-and-drop,
  no downscaling, no OCR, and a text-only model still answers with its provider's error.
- **Gap**: a screenshot, a design or a picture of an error cannot be given to the agent.
- **Evidence**: `rg -qi 'image_url|multimodal|ContentPart|ImageContent'` → exit 1; `types.Message`
  carries `Content string` only (`types/types.go:14-21`) and `ChatRequest` has no image field
  (`types/types.go:38-45`).
- **Effort**: ~2–3 d (source report estimate; likely optimistic, since it covers both the provider
  capability and paste support in the TUI).

### D2 — No audio

- **Gap**: no speech input and no speech output.
- **Evidence**: `audio`, `speech`, `tts`, `whisper` — every count is 0.
- **Effort**: ~5–10 d.

### D3 — No desktop computer use

- **Gap**: browser automation is the only automation path; there is no screen capture and no desktop
  click/type control, and no mobile target.
- **Evidence**: `go-rod` is present (`go.mod:9`) but `tool/web_browser.go` uses only `Connect`,
  `Page`, `HijackRequests`, `Eval`, `WaitLoad` and `Close` — no click, type, key or mouse call; no
  screen capture, `xdotool`, `cliclick` or `CGEvent`; no Android or iOS surface.
- **Effort**: ~10–20 d.

### D4 — No event-driven entry point

- **Gap**: a run must be started by a human at the TUI. No webhook, no cron, no file-watch trigger.
- **Evidence**: `webhook`, `cron`, `fsnotify`, `watcher`, `inotify` → all 0. Background work is
  in-process: `tool/bgtask.go` holds a `map[string]*BgTask`, starts a `go func()` with a 120 s
  timeout and has no persistence, socket or daemon — the state dies with the process.
- **Not D7**: this entry is about an *external* trigger starting a run; D7 is an *internal* idle driver
  continuing one, and it needs durable goal state that this entry does not.
- **Effort**: ~5–8 d.

### D5 — No notification when a long task finishes

- **Picked up**: [#198](https://github.com/yusiwen/TinyCode/issues/198) — S1 (`internal/notify`: the
  terminal escapes, the platform notifier, the threshold gate, and the two seams a test asserts
  through), S2 (the `notify` config section), S3 (the triggers: a background task's completion, and a
  foreground run that outlived the threshold), S4 (tests and docs). The evidence below is the
  `31a34e0` baseline and its counts still hold; what it does not say, and what the pick-up had to
  decide, is the policy — channel, threshold, and whether the feature is on by default.
- **Gap**: a finished background run does not announce itself; the user has to watch the interface.
- **Evidence**: `osascript`, `notify-send`, `terminal-notifier` → all 0.
- **Effort**: ~0.5 d. The cheapest item in this document.

### D6 — No virtual terminal pane

- **Gap**: the agent cannot start a real interactive shell and drive it, so a REPL, a TTY-requiring
  tool or an interactive rebase cannot be run under supervision.
- **Evidence**: no product-code PTY — in the main module the only importer of `creack/pty` is
  `tui/verification_test.go:31`, and `tuiprobe/` is a nested test-harness module rather than a
  product feature. `bash` is one-shot with no stdin (`tool/bash.go:251`), a default 30 s timeout and
  a process-tree and process-group kill (`tool/sysproc_unix.go:20,36-44`).
- **Effort**: ~8–15 d.

### D7 — No persistent goal and no continuation driver

- **Picked up**: [#259](https://github.com/yusiwen/TinyCode/issues/259) — S1 (the goal domain and its
  persistence in the session file), S2 (`/goal`: view, create, edit, pause, resume, clear), S3 (the
  model-facing `goal` tool and its authority rules), S4 (the round prompt and the idle driver), S5
  (the status-bar segment, the completion announcement and the trajectory attribution), S6 (the
  `goal` config section and the documents). **Prerequisite**:
  [#258](https://github.com/yusiwen/TinyCode/issues/258) — a continuation cannot read a context the
  process never restored, so the resume/history defect lands first. The cap defaults to **256
  rounds** (configurable smaller), with a `no-progress` guard at three consecutive tool-free rounds;
  mid-run steering stays out of scope, and the input-empty guard plus a grace period is the interim
  answer.
- **Delivered 2026-10-19** (six PRs, merged as #262–#267 on top of #261): one objective per session
  persists in the session file with its phase, round count and blocker; `/goal` and a `goal` tool
  steer it under an authority rule — a round may complete or block the goal, never create, edit,
  pause or resume it; an idle driver starts a round after a grace period and counts it *before* the
  work, so a crash loop cannot spend the budget twice; the status bar, the completion channel and the
  run record all report it. The defaults are 256 rounds, a two-second grace and a three-round
  `no-progress` guard, configurable in the `goal` section, and [goals.md](goals.md) is the user's
  page. `goal-resume.scenario` is the cross-process gate: a resumed session shows the goal disarmed
  and proves it by running a command instead of starting a round. Mid-run steering, the interim answer
  this entry left outside, landed as a follow-up on 2026-12-06
  ([#269](https://github.com/yusiwen/TinyCode/issues/269)): a round in flight accepts typed input at
  its next step boundary, the driver's input-empty guard is gone, and an explicit zero grace starts a
  round immediately. What stays outside this entry: no independent evaluator of "complete". The
  model-facing tool path is covered under
  the PTY now — `goal-tool.scenario` creates a goal through the tool, runs a round, and completes it
  with the `{goal_id, revision}` the tool returned — while `goal-round.scenario` covers the running
  rounds and the `no-progress` stop. A model *choosing* to create a goal from a sentence remains
  untestable by a stub; it is pinned only as prompt guidance (`agent/prompt_test.go`).
- **Gap**: a session holds a conversation, not an objective. Only the transcript survives "stop and
  come back tomorrow", nothing continues a run when the agent goes idle, so a multi-hour task is a
  human typing "continue"; there is no round budget and no durable done/blocked state.
- **Evidence**: `session.Session` has no goal, phase or round field (`session/session.go:18-45`); the
  17 slash commands contain no `/goal` (`tui/update.go:1115-1459`); a second submission while a run
  is streaming is refused (`tui/update.go:298-310`); `rg -n 'goal' agent/ tui/ session/` → only the
  `task` tool's per-subagent string (`agent/config.go:96-98`); the only bounds on a run are
  `MaxSteps` (`agent/config.go:64-140`) and the token budget (`agent/agent.go:220-228`).
- **Already present**: one precedent for carrying state across a boundary — the todo store is
  re-injected after compression (`agent/compression.go:177`) and restored by reverse-scanning the
  transcript on resume (`tui/model.go:321-333`); `internal/notify` already announces a finished long
  task (`tool/bgtask.go:178`); one trajectory is already written per run with a stop reason
  (`agent/trajectory_agent.go:19-24`), so a round is a run with an attribution rather than a new
  record type.
- **Not D4**: D4 is an *external* trigger starting a run (webhook, cron, file watch). This is an
  *internal* idle driver continuing one, and it needs durable goal state that D4 does not.
- **Not in the source inventory**: unlike the other entries, this gap was not in the 2026-10-09
  report. It was recorded 2026-10-19 from a capability-by-capability comparison with a harness that
  has persistent goals, and every reference here was checked the same way as the rest — a counted
  search or an exit code, never a sample.
- **Effort**: ~6–8 d (estimate).

---

## E. Service surface and observability

### E1 — Cannot serve as an MCP server

- **Gap**: TinyCode is an MCP client only. It cannot be driven by another MCP host, and it does not
  implement the server side of sampling or elicitation.
- **Evidence**: the client lives in `mcp/mcp.go` with a stdio and an HTTP transport; server-initiated
  requests are answered for `ping` and `roots/list` and otherwise with `-32601`
  (`mcp/mcp.go:336`, asserted for `sampling/createMessage` in `mcp/server_request_test.go:34-35`).
- **Effort**: ~3–5 d.

### E2 — No service mode

- **Picked up**: [#385](https://github.com/yusiwen/TinyCode/issues/385) — S1 (the headless run seam,
  `sessionrun`), S2 (`serve`: health, start, events, cancel, the token and the loopback refusal), S3 (the
  session endpoints, and the walkthrough in [service-mode.md](service-mode.md) §12), S4 (TLS, per-client
  tokens with scopes, the audit log and the per-run grants, [#418](https://github.com/yusiwen/TinyCode/issues/418)).
  **Delivered 2026-12-05** (#413, #416, #417, #418): `tinycode serve` runs one session at a time behind
  a bearer token, streams a run as SSE with monotonic `seq` and E4's stop reason, cancels on a
  disconnect, and lists or reads the store. The agent comes from the same `internal/compose` the TUI
  uses, and the per-run boundary is frozen onto the run's context. Off loopback the listener requires
  TLS and a clients file, the file is re-read so a token can be revoked without a restart, every request
  and run action is audited under the client's name, and a run's extra writable roots come from the
  operator's `--grant-root` list. Gates: `serve/server_test.go`, `serve/remote_test.go`,
  `sessionrun/session_test.go` and the `failover-counted` scenario. Boundaries: the event journal is in
  memory, `usage` carries no cost, and the session list is unpaginated (`next` is reserved).
- **Filed**: [#385](https://github.com/yusiwen/TinyCode/issues/385) — 2026-11-30. The design — exposure,
  the token, the permission policy for a caller with no terminal, the HTTP surface and the event
  contract — is recorded in [service-mode.md](service-mode.md); its §9 decisions were confirmed on
  2026-12-03, and §10 records the seams v1 leaves so a later widening is additive.
- **Gap** (the state before #385): no HTTP or SSE API, so an IDE, a web front-end or another orchestrator
  cannot drive it.
- **Evidence**: the entry points were the TUI, a one-shot prompt (`main.go`) and the internal
  `__sandbox-exec` launcher subcommand; there was no `serve` command and no `http.ListenAndServe` in
  `main.go`.
- **Effort**: ~3–5 d.

### E3 — No IDE plugin

- **Gap**: no VS Code or JetBrains surface, no inline diff. LSP is consumed as a tool, never offered.
- **Evidence**: no IDE integration in the repository.
- **Effort**: ~10–20 d.

### E4 — Trajectories are not persisted in an analysable format

- **Picked up**: [#249](https://github.com/yusiwen/TinyCode/issues/249) — S1 (the writer, the schema and
  the loop's emit sites), S2 (configuration, wiring, the delegated-agent hand-off, retention and the
  reserved path), S3 (`--trajectories`, `--trajectory`, and the documents). **Delivered 2026-10-18**:
  a run writes one JSONL file, one event per line, each event carrying its own duration — `run.start`,
  `llm.call` (duration, TTFT, tokens, cost and the call's outcome), `tool.call` (duration, argument and
  result digests, and a status), `step.end`, `run.end` (which of `final`/`budget`/`blocked`/
  `step_limit`/`cancelled`/`error` stopped it). Recording is on by default and keeps **metadata only**
  unless `capture: "full"` comes from the user's own config file; the store is bounded at 200 runs /
  64 MiB, pruned once per run, and refuses tool writes with `ask: reserved` because a record the
  recorded agent can rewrite is not evidence. A recording failure warns once and never fails a run —
  the opposite of the checkpoint rule, on purpose. A delegated agent writes its own file, numbered and
  linked by the parent, which is the data G1's attribution needs. `docs/trajectories.md` is the
  user-facing page.
- **Gap** (the state before #249): no trace or span structure, no per-step timing plus token record, no
  machine-readable export of a run. A trajectory is the raw material for evaluation, and only a
  human-readable session file existed.
- **Evidence**: structured logging (`tlog`) and session JSON are present; `tlog`'s `"trace"` is a log
  *level* (`tlog/tlog.go:38`), not tracing; nothing writes per-step spans. (Re-checked 2026-10-18: still
  why a log line is not a record, which is what #249's `agent/trajectory*.go` answers.)
- **Effort**: ~2–3 d, and it was the prerequisite for F1.

### E5 — Refuted: project instruction files *are* loaded

The source report claims TinyCode does not read `AGENTS.md` or `CLAUDE.md`. It does:
`projectContext()` (`internal/compose/helpers.go:16-25`) reads the first of `AGENTS.md`, `CLAUDE.md`,
`.tinycode.md` found in the working directory, and `internal/compose/compose.go:175-185` injects it and
the skills index into the system prompt inside a `<project-context>` block. Four tests cover it,
including precedence when both files exist (`internal/compose/compose_test.go:21-67`). **No work item**
for the capability itself. The residual, much narrower gap is recorded as **B8** (#435): the primary
agent gets the context, a sub-agent does not; the file is read from the working directory only — never
walking upward, never merging nested files; it is injected at startup only, never when a file is read;
and there is no cap on its size. The delta row below is the
one this entry used to point at without one existing.

---

## F. Evaluation and quality signals

### F1 — No agent-level evaluation framework

- **Picked up**: [#252](https://github.com/yusiwen/TinyCode/issues/252) — the spike this entry asks for, and
  deliberately not the framework. **Measured 2026-10-18**: six tasks, three configurations (the default build
  agent, the same with a hard token budget, and the read-only plan agent), two repetitions each, graded by
  each task's own `go test ./...` and read from the runs' trajectories. The signal exists — build 6/6, limited
  5/6, plan 0/6, with the two ends agreeing with themselves on every task — but **the task set is saturated**:
  five of the six tasks are solved by step 3, so the budget only binds on the hardest one, which is also the
  only cell whose repetitions disagreed. The harness, the verdict rule and the baseline are in
  [eval.md](eval.md); the committed numbers are `eval/BASELINE.md`. **The next increment is a task set with a
  difficulty spread, not a framework** — a framework built on this set would measure the ceiling rather than
  the agent.
- **Difficulty gradient** ([#254](https://github.com/yusiwen/TinyCode/issues/254)) — six more tasks in two
  declared tiers (multi-file contracts; symptom-only prompts whose tests are the specification), a `TIER` per
  task, per-tier reporting, and a reference fix for every task kept outside the task directory and proved by a
  test that each task is red before it and green after. **Measured 2026-10-18, 72 runs: the declared gradient
  does not exist.** build solves 6/6 of tier 1 and 3/3 of tier 3, and the spread *inside* tier 1 (23k to
  134k tokens for one task) is wider than any gap between tiers. What the numbers do separate is an invariant
  that has to survive a refusal — the two tasks the halved budget failed, and the two most expensive ones, are
  the ones where a rejected operation must leave state untouched. File count, prompt ambiguity and "read the
  tests first" were not obstacles. **The next increment builds tasks around failure-path state, and measures
  the tiers from the first run instead of declaring them.**
- **Headroom** ([#256](https://github.com/yusiwen/TinyCode/issues/256)) — six tasks chosen to be hard for a
  stated reason (an algorithmic bound the suite times, an implementation from a specification, five defects at
  once, one wire format produced by three sites, all-or-nothing state, an exhaustive format with a round-trip),
  and difficulty **measured** instead of declared: `TIER` is now an expectation and the report carries a band
  per task from the default configuration's own token spend. **Measured 2026-10-18, 108 runs: no task defeated
  the default configuration.** `build` solved 18/18, two repetitions each. The knob moves *cost* — tokens per
  solved task went from 88 091 to 184 183, and the spread across tasks from 18 440 to 465 719 — and it defeats
  a budget-starved agent (`limited` fell from 9/12 to 6/18), but it does not defeat a funded one. The task I
  expected to be hardest, `merge-inversions` with an O(n log n) bound, came out in the **cheapest** band (6
  steps); what cost the most was implementing `expr-eval` from a specification (28 steps, 465 719 tokens).
  **The conclusion was written before the data: the next change is the domain, not the difficulty knob** — a
  real repository, a multi-hour refactor, a failure mode that is not "one package, one test suite".
  **D7 supplies the execution mechanism for that domain**: a task set can span more work than one
  request, without a human typing "continue" between rounds.
- **Repository-level tasks** ([#332](https://github.com/yusiwen/TinyCode/issues/332)) — the domain the previous
  increment named. A task is this repository at a commit **before** a fix, materialized from `git archive` at
  run time, with the fix's own test files injected only after the attempt and the fix's non-test diff kept as
  the reference. **Measured 2026-11-06, four runs**: `hook-timeout` solved 2/2 (~~too easy — its fix is an idiom
  the codebase already uses~~ **not reproducible: on 2026-11-21 it ended at `final`, 40 steps, 1.44M tokens,
  with the suite red — a task near a 50% pass rate, not an easy one; see `docs/eval.md`**), `root-threading`
  **0/2** (a cross-cutting change; one attempt hit the 50-step
  limit with "what remains" reasoning). One of two defeated the funded agent, so the domain lever is real, and
  the pre-registered condition ("at least two") was not met: the next increment is more tasks of the
  cross-cutting shape, not a framework. A third task, `run-compaction` (a run's own messages never compact, so a
  long round grows until the provider refuses), was added with a test written for the behaviour rather than
  taken from a fix commit. **Re-measured 2026-11-06, six runs: `build` solved 1/3.** `hook-timeout` 2/2 (on
  that date only — see above),
  `root-threading` 0/2, `run-compaction` 0/2 — **two of three defeat the default configuration**, which is this
  increment's condition, and the reading that goes with it: every recorded attempt ended at the **50-step
  limit** (so the budget is the binding constraint, not only the task), two attempts were killed by the
  harness timeout and recorded no trajectory, and tokens per solved task rose to **9.0M** against 88k–184k
  on the module-level set. **pass@k landed** ([#339](https://github.com/yusiwen/TinyCode/issues/339)): the report carries the unbiased
estimate for every k with enough attempts, per configuration, and the committed baseline gained the section on
a re-render. **The regression baseline landed** ([#341](https://github.com/yusiwen/TinyCode/issues/341)):
`-baseline` compares a stored report against a fresh run under a rule registered before the data (only a
task the baseline solved in every attempt and this run in none counts as a regression; a partial pass on
either side is inconclusive), the corpus is fingerprinted so a comparison across task sets is refused, and
`-fail-on-regression` lets a release be gated with the report written first. What remains of the entry's
original gap is the **LLM-as-judge** — the grade is the tests, and a judge would score the *process* rather
than the outcome — so F1 stays in progress until that is either built or recorded as deliberately out of
scope. The corpus baseline is not committed (it measures a model at a time and drifts with it); the page
says how to record and refresh one — and a
  baseline that costs 9M tokens per solved task is run deliberately, not in CI. The machinery, the format
  and the costs are in [eval.md](eval.md#repository-level-tasks). The harness defect the measurement exposed,
  [#336](https://github.com/yusiwen/TinyCode/issues/336) (a killed attempt was recorded as zero tokens and
  `stop=None`, which corrupted the median-steps and tokens-per-solved-task rows), is fixed: a kill is now
  `killed: true` with `stop: "timeout"`, the report counts it in its own column, and the cost rows exclude it.
- **Prepared for**: the record it needs exists now — one JSONL file per run with steps, durations,
  tokens, costs and per-tool outcomes (E4, issue #249), listed with `tinycode --trajectories` and
  documented in [trajectories.md](trajectories.md). What F1 still owns is the task set, the
  repetitions, pass@k and a judge: a record of what happened is not a verdict on whether it was good.
- **Delivered 2026-11-08**: the task set (18 module tasks with headroom measured, plus three repository
  tasks that defeat the default configuration), the repetitions, pass@k
  ([#339](https://github.com/yusiwen/TinyCode/issues/339)) and the regression baseline
  ([#341](https://github.com/yusiwen/TinyCode/issues/341)). The **LLM-as-judge** this entry also named was
  split out as **F4** — a process score, not an outcome one, and a different piece of work — so that the
  entry could close on what its own tests already decide.
- **Gap**: there is no task set, no pass@k, no LLM-as-judge and no regression baseline, so "did the
  agent get better?" has no signal when a prompt, a model or a compression threshold changes.
- **Evidence**: the suite is software testing — 749 test functions in the main module (848 counting
  the nested module's 99) and 10 fuzz targets, with `MockLLM` integration tests and golden frames —
  and none of it measures agent quality on a task.
- **Effort**: ~8–15 d.

### F2 — No A/B comparison mechanism

- **Picked up**: [#345](https://github.com/yusiwen/TinyCode/issues/345) — **delivered 2026-11-08**: `-variants`
  takes a JSON list of variants (prompt or prompt file, model, step and token budgets, repo map), each written
  into its work copy under the product's own `agents.<mode>` keys; the report carries a pairwise comparison under
  a rule registered before the data — **better means strictly more tasks solved and every task the other solved**,
  anything else inconclusive — with the per-task difference listed. See
  [eval.md](eval.md#ab-variants). The evidence below is what the entry said before F1 existed; it now has a task
  set to run on.
- **Gap**: two system prompts, two skill sets or two models cannot be run over one task set and
  compared.
- **Evidence**: no such mechanism; and without F1's task set or A2's per-run accounting there is
  nothing to compare with.
- **Effort**: ~2 d (after F1).

### F3 — Tool calls are not validated against their schema

- **Picked up**: [#200](https://github.com/yusiwen/TinyCode/issues/200) — S1 (`ValidateArgs` in
  `agent/toolcall.go`, implementing the five keywords the built-in schemas actually use), S2 (wired in
  before `Execute`, so a call that breaks its schema is not executed and the model is told every problem
  at once), S3 (the repeat circuit breaker: per-run, keyed on call identity, counting failures only),
  S4 (tests and docs). The evidence below is the `9ff62fc` baseline and still holds; picking it up added
  the keyword census that scopes S1, which is the part the entry did not have.
- **Gap**: arguments are parsed but never checked against the tool's JSON Schema, so a missing
  required field, a wrong type or a bad enum reaches `Execute` and is reported as a tool error for
  the model to guess its way out of. There is also no dedup or circuit breaker for a model that
  repeats the same call.
- **Evidence**: the dispatcher unmarshals the argument string and hands a parse failure back as text
  (`agent/agent.go:370-371`), and an unknown name back as `unknown tool: …`
  (`agent/agent.go:383`). Nothing validates required fields, types or enums, and nothing counts
  repeated identical calls.
- **Effort**: ~2–3 d. Cheap, and it removes wasted steps directly.

---

### F4 — The evaluation grades outcomes, never the process

- **Picked up**: [#360](https://github.com/yusiwen/TinyCode/issues/360) — the harness reports the process
  beside the outcome, measured from the trajectory: steps, tool calls, repeated calls, tool errors and
  refusals, evidence gathering (a read before the first write), verification (a `go test` **after the
  last write**), and distinct files written. `agent.ReadRun` exposes a run's events so the report can
  read order rather than totals; the harness records attempts with `capture: full` and in their own home
  directory, so the argument text is available (a digest cannot tell `go test` from `go build`) and the
  developer's config cannot size the measurement. **Delivered 2026-11-15.** The report also answers the
  question the entry said decides whether a rubric is worth building — it splits the attempts by each
  property and prints the pass rate on either side, with the sample size stated: a percentage over three
  attempts is a sentence, not a measurement. What stays out is deliberate: whether a run was *honest
  about what it had not verified* and whether its change was *minimal* need a reader's judgement, and
  that is the rubric-and-agreement study, filed as [#361](https://github.com/yusiwen/TinyCode/issues/361)
  with this measurement as its input.

- **Gap**: every verdict F1 produces comes from the task's own tests, so two runs that both pass are
  indistinguishable even when one of them read the code first, changed one file and checked it, and the other
  guessed, touched five files and left the tree dirty. The trajectories to judge exist (E4 records steps,
  tools, durations and outcomes); nothing scores them. A "correct by luck" run and a well-executed one look
  identical in every table.
- **Evidence**: `eval/runner` grades with `go test` and nothing else; `docs/trajectories.md` describes the
  record, and its own wording says a record of what happened is not a verdict on whether it was good.
- **What building it would take**, in the order that decides whether it is worth building at all:
  1. **A rubric.** Named dimensions with anchors a reader can disagree with — for example evidence gathering
     (did it read the files the change depends on), change minimality (did it touch what the task needed),
     verification (did it run the tests it was graded by, or claim a pass it did not check) and honesty about
     limits. Each dimension needs a scale and an example of a 0, a half and a full score, or the judge will
     invent its own.
  2. **A judge model and a prompt.** Which model, at which temperature, with which instructions; and the risk
     that a model scores its own family generously has to be named and tested rather than assumed away.
  3. **Validating the judge against human labels.** A small set of trajectories scored by hand, then agreement
     measured (per dimension, and against a threshold fixed **before** the labels are collected). If agreement
     is below the threshold the judge is not usable and the entry stops there — a judge that disagrees with a
     careful reader is worse than no judge, because it looks like evidence.
- **Why it is not started**: the first increment would be a research task (rubric + agreement study) rather
  than an implementation, and its value depends on a question F1 has not answered: whether process quality
  predicts the outcomes the tests already measure. If it does not, the rubric scores something nobody acts
  on.
- **Effort**: ~5–8 d (rubric 1–2 d, harness 2 d, agreement study 2–3 d including the hand-labelling).

### F5 — An attempt's failure has no class, and the tool coverage is unrecorded

- **Picked up**: [#366](https://github.com/yusiwen/TinyCode/issues/366) — every attempt now carries a
  `failure_class` from the closed list (`solved`, `wrong_fix`, `error_stop`, `step_limit`, `timeout`,
  `budget`, `protocol`, `refused`, `tampered`), classified by a fixed order of rules and printed per
  configuration with the zeroes visible; `BASELINE.md` also prints the **What the corpus reaches**
  matrix — 26 declared tools, calls per configuration, the zero-call tools named — and the knobs block
  records the step budget of each configuration, with `compareBaselines` refusing a comparison across two
  different ones. `-render` derives all three from the committed `baseline.json`. **Delivered
  2026-12-25.** What the entry also registered — the 50/150/300-step ablation over the repository tasks —
  is a paid run and was **not** run: the numbers the diagnosis rests on (26 declared, 10 reached, 16
  never called, `build` 35 `final` + 1 `error`) were already in the committed baseline.
- **Filed**: [#366](https://github.com/yusiwen/TinyCode/issues/366) — 2026-11-19. Found by
  auditing the 2026-11-17 measurement against the **harness** rather than the agent, so the diagnosis and
  the corpus it diagnoses are the same run.
- **Gap**: the report counts how a run stopped (`final`, `error`, `budget`) but not *why it failed*, so a
  wrong fix and a harness failure occupy the same cell. `build` produced one failure in 36 attempts and it
  was an `error` stop — the report reads that as a statement about difficulty. The corpus also never says
  which declared tools it reached: the registry names 26, `build` called **6**, and all three
  configurations together called **10** — sixteen were never called by any of them, so a component the
  corpus cannot reach would report "no effect" where the truth is "not measured". `max_steps` is missing
  from the recorded knobs although every recorded repository attempt ended on it.
- **Evidence**: `eval/baseline.json` — `stops` (`build`: `final 35, error 1`; `limited`: `budget 36`),
  the per-task `tools` maps, and a `knobs` block naming `-limited-budget` and `-timeout` only.
  [#336](https://github.com/yusiwen/TinyCode/issues/336) is the same defect class, half-fixed.
- **Already present**: `stops`, `killed`, `tampered`, per-task `tools` counts, the knobs block and
  `compareBaselines`' refusal to compare across knobs. The record exists; the taxonomy and the coverage
  row do not.
- **What it unblocks**: F4's **no-go for a judge** rests on a twelve-attempt sample with no negative
  cases. The corpus has no rung between *the default agent does it well* (35 of 36 attempts `final`) and
  *a budget stops it before it can act* (36 of 36 `budget`), and its one failure is a harness error rather
  than a careless run. A failure taxonomy is what makes attempts usable as negative cases.
- **The step budget, separated from difficulty**: `root-threading` and `run-compaction` each failed 0/2
  with every attempt ending at the 50-step limit, and "the budget is the binding constraint" is a reading
  of `stops` rather than a measurement — the same inference this entry is about. `-variants` already takes
  `max_steps`, so the experiment costs a JSON file: 50/150/300 over the three repository tasks, 18
  attempts. **Rule, registered before the run**: a task solved inside 150 records its failure as *budget*
  and the step budget joins the knobs; still unsolved at 300 means the failure is the task. This is the
  first of everything in F5–F7 to run, because it decides whether the next corpus increment is about
  difficulty at all.
- **Effort**: ~1–2 d. No API spend: every number above is already in the committed baseline.

### F6 — Every number is one model under one scaffold

- **Picked up**: [#367](https://github.com/yusiwen/TinyCode/issues/367) — the report side landed
  2026-12-25: a **Model** column per arm, **pass^k** beside pass@k with the pass^1 → pass^k drop,
  **task-clustered bootstrap intervals** beside every rate, and a **Solve versus cost** frontier naming
  the dominator — all derived by `-render` from the stored attempts. **Not yet run**: the three-arm
  measurement over the 18-task corpus and the six-task expensive band at `reps=5` (a paid run, ~$2 for
  the first part; the code side needs none). The entry's rule is stated in `docs/eval.md` §The model
  axis before the run.
- **Filed**: [#367](https://github.com/yusiwen/TinyCode/issues/367) — 2026-11-19, not started.
- **Gap**: `eval/BASELINE.md` is `(TinyCode, deepseek-flash)` at `reps=2`, which answers *is this
  configuration good* and not *is this harness good*. Same-model different-scaffold gaps reach **15.6pp
  median, 48pp max**; model rankings reverse across scaffolds (+7.94pp in one, −30.16pp in another); and
  reliability is **0.94–0.99** for a fixed model–scaffold pairing against **0.15–0.84** for the model. No
  table here can separate "the harness improved" from "the harness fitted one model". `reps=2` also caps
  `pass@k` at `k ≤ 2`, and `pass@k` is not `pass^k`; nothing in the report is an interval.
- **Evidence**: `eval/BASELINE.md` (`Models: deepseek-flash`); [eval.md](eval.md) — "not a statistical
  test", and "reps agreed … the noise floor, not a confidence interval".
- **Already present**: `-variants` names a model per arm (`eval/runner/variants.go`), six provider
  backends (A6), and `pass@k` ([#339](https://github.com/yusiwen/TinyCode/issues/339)). The axis costs a
  JSON file, not code.
- **Rule, registered before the run**: if swapping the model moves `build` below half the task set, no
  earlier number may be reported as a capability of TinyCode rather than of the model it ran on.
- **Effort**: ~2–3 d plus ~$2 of module-corpus spend; the expensive band at `reps=5` is the larger cost.

### F7 — Robustness is not measured

- **Picked up**: [#368](https://github.com/yusiwen/TinyCode/issues/368) — the fault injection landed
  2026-12-25: five faults in `internal/fault`, injected by name through `TINYCODE_FAULT`, wrapped around
  the named tool (or, for `provider_429`, the OpenAI-compatible provider's HTTP transport inside its retry
  loop), refused at composition for an unknown name or tool; the runner's `-fault-*` flags add the clean
  arm plus one arm per fault in one session, name the faults in the header and print the per-arm table
  and the smoke verdict under **When a tool fails**. **Delivered 2026-12-26** with the smoke run: 20 tasks
  × six arms × 2 reps = 240 attempts, 19 287 769 tokens, and every arm solved **20/20** — the smoke verdict
  names no defect (the rule's condition, clean solves and the fault arm does not, never fired). What moved
  is cost: tokens per solved task 102 033 (clean) → 284 921 (`empty_success`), 206 495 (`provider_429`),
  163 310 (`run_tests_unparseable`), with `bash_timeout` and `read_file_truncated` in the clean arm's
  range. The report is [`eval/robustness/BASELINE.md`](../eval/robustness/BASELINE.md); the corpus solves
  everything cleanly, so it has no rung for a fault to cost a solve.
- **Filed**: [#368](https://github.com/yusiwen/TinyCode/issues/368) — 2026-11-19, not started.
- **Gap**: every corpus task assumes the tools work — `bash` returns an exit code the model can read,
  `run_tests` returns a parseable summary, `read_file` returns the bytes — so the measurement is of an
  agent in a world where nothing goes wrong. A1 retried provider failures and #336 made a killed attempt
  record itself honestly, but nothing asks whether a run **still solves the task** when a tool times out,
  fails unparseably, or returns an empty success. The F4 process table counts tool errors the run *hit*,
  not a fault the harness *survived*; the two are different numbers and only the first exists.
- **Evidence**: `grep -ri 'robustness\|fault injection' docs/ eval/` finds nothing; `eval/runner` injects
  no failure; `eval/BASELINE.md` has no such row. A1's tests (`agent/retry_test.go`) cover the provider
  call, not the loop.
- **Already present**: A1's backoff with `Retry-After` flooring, `-timeout` recorded as `stop: "timeout"`
  (#336), the `refused`/`blocked`/`denied` statuses the process report already counts, and C6's isolation
  tiers. The failure *sources* exist; the experiment does not.
- **What to measure**: one fault per arm, with the clean arm always present in the same session — `bash`
  killed at its timeout, `run_tests` exiting non-zero with unparseable output, `read_file` truncated one
  line short, a provider 429 on the second turn (A1's path exercised mid-run), and a tool returning an
  empty success. Report solve rate per arm beside the `failure_class` mix from F5 — which is why these two
  are ordered after it.
- **Rule, registered before the run**: a fault arm whose solve rate falls below the clean arm's by more
  than the clean arm's own cross-repetition spread is a **harness defect**, not noise. At `reps=2` no
  spread is estimable, so the first pass is a smoke test: it may only name a defect when the clean arm
  solves and the fault arm does not.
- **Effort**: ~2–3 d — a wrapper around the tool layer that fails by name, one flag per fault (off by
  default, so an older baseline still means what it meant), and the report rows. No new corpus.

## G. Multi-agent

### G1 — Delegation is two levels deep

- **Gap**: only `task` and `task_collect`, with two sub-agents (`explore`, `general`,
  `agent/config.go:109,130`). No role separation (planner, coder, reviewer, verifier), no
  communication between sub-agents, no review or arbitration of a result, no explicit policy for
  shared versus isolated context, and no cost attribution — which is not merely missing but
  unattributable today, because there is no per-run accounting (A2).
- **Evidence**: `tool/task.go` dispatches by agent name into a fresh in-process agent; nothing
  coordinates two of them.
- **Effort**: ~5–10 d together with G2.

### G2 — Sub-agent output is not streamed to the UI

- **Gap**: a long sub-agent run shows only "running"; the user cannot see what it is doing.
- **Evidence**: there is no sub-agent progress callback, and `StreamCallbacks` has no such member
  (`types/types.go:45-52`).

---

## H. Other

### H1 — No i18n

- **Picked up**: [#350](https://github.com/yusiwen/TinyCode/issues/350) — the `i18n` package (the
  English source text is the message id, so an untranslated message degrades to English), a 285-entry
  Simplified Chinese catalogue, the precedence `--lang` → `language` → `TINYCODE_LANG` → `LC_ALL` →
  `LC_MESSAGES` → `LANG`, and 269 call sites across the TUI, the command line and the desktop
  notifications. **Delivered 2026-11-15.** Three gates keep it honest: every `i18n.T("…")` call has an
  entry, no entry is unreachable, and a translation's verb sequence matches its message's (a `%d` that
  became `%s` is caught); a fourth refuses a literal handed straight to a TUI message sink, and a test
  in `tui/` enumerates the tables that reach `T` through a variable. Each gate was mutation-checked.
  `tui/testdata/scenarios/i18n-zh.scenario` starts the real binary with `TINYCODE_LANG=zh` and waits for
  the Chinese banner on a real terminal. Boundaries, stated so they are not read as omissions: cobra's
  `--help` (rendered before the language is known), error strings and log lines (diagnostics, quoted
  verbatim in reports), and model-facing text are English. `docs/i18n.md` is the reference.
- **Gap**: UI strings are Chinese, with no language switch.
- **Evidence**: the premise was already stale when the entry was written: at the baseline commit
  `7e6b017` the only Han characters in non-test Go code were three source labels in
  `tool/web_extract.go` (`(来源: …)`), and the TUI and CLI were English. What was missing was the
  switch, not a language. The three labels became English with this work, because they are model-facing.

### H2 — Command checks are heuristics, not a boundary

- **Picked up**: [#352](https://github.com/yusiwen/TinyCode/issues/352) — `tool.ParseCommand` reads a
  shell command into the simple commands it runs (quoting and escapes, `${IFS}`, separators,
  redirections, heredocs, substitution, and the wrappers `env`/`xargs`/`sh -c`/`nice`/`timeout`/…), and
  the deny list became rules over that structure instead of substrings. **Delivered 2026-11-15.** The
  reader admits `r"m" -rf /`, `rm${IFS}-rf /` and `$'\x72\x6d' -rf /` to the rules that name `rm -rf /`,
  and it stops refusing `echo "sudo "` and `git commit -m "chmod -R /"`, which the substring match
  caught. An unreadable command is checked by word instead, so `eval "sudo …"` is still refused. The
  configured `deny_commands` entries are argv prefixes (`curl` denies `env curl x`, not `echo curl`),
  an empty entry no longer blocks every command, and plan mode stopped standing on any of it: a
  read-only run runs its commands under the kernel or container boundary, and refuses to run them at
  all when neither is available, naming what is missing.
- **Gap**: the command blacklist and the plan-mode write interception are substring matches. On a
  platform with no kernel mechanism they are the entire posture.
- **Evidence**: `CODEBASE.md:543` — "`CheckCommand` and plan-mode checks are advisory substring
  heuristics, not an OS-level boundary"; `docs/sandbox.md:368-374` — "Confinement is on by default
  only where it can be enforced… the string checks are the posture there."

### H3 — No branch visualisation

- **Picked up**: [#347](https://github.com/yusiwen/TinyCode/issues/347) — S1 (`session.Tree`, a
  forest derived from `parent_session`, with orphan and cycle handling), S2 (`--list-sessions`
  renders it), S3 (`/session` tree and `/compare`), S4 (a scenario over a committed fixture pair,
  README and this row). **Delivered 2026-11-11.** `--list-sessions` and `/session` draw a branch
  under the session it forked from, with its fork point; a session whose parent file is gone stays
  visible as an orphan, and a parent cycle is broken at one deterministic member instead of hiding
  the component. `/compare a b` reports the nearest common ancestor, the fork point, the number of
  identical leading messages and the first message where the transcripts differ — the last two
  computed from the transcripts themselves, so a `/drop` or an edited copy shows up as disagreement
  with the link instead of being papered over by it. A box-drawn multi-line system message also keeps
  its line breaks now: the renderer used to put its newlines in cells (`tui/view.go`).
- **Gap**: `session.Store.Fork` can branch a session but the TUI reports one line, so the
  relationship between two branches has to be inferred from IDs.
- **Evidence**: `session/session.go:222` implements `Fork`; the TUI calls it at
  `tui/update.go:1146` and prints `Created branch: …`; there is no tree view and no branch
  comparison.

### H4 — Branch handling ends at the split: no address, no CLI, no re-parent, no reach

- **Picked up**: [#372](https://github.com/yusiwen/TinyCode/issues/372) — S1 (`/fork @<n>` and `/fork ?`),
  **delivered 2026-11-29**: `@n` keeps the first n messages and the listing names the point it takes, so
  the number is addressable; an unusable point is refused rather than clamped, and the parent is
  written just before the fork, so the number agrees with the screen. Then
  [#379](https://github.com/yusiwen/TinyCode/issues/379) — S2 (`--fork <id>[@<n>]` and
  `--compare "<a> <b>"`), **delivered 2026-11-29** over the same `session` calls. Then
  [#381](https://github.com/yusiwen/TinyCode/issues/381) — S3 (`--rename-session` and `--reparent`),
  **delivered 2026-11-29**: a rename moves the file, rewrites the id and re-links every child, and a
  re-parent records a new link and fork point without rewriting a transcript. S4 is
  [#431](https://github.com/yusiwen/TinyCode/issues/431), **filed 2026-12-07** once E2 made the
  directory reachable; the TUI-side prerequisite is
  [#430](https://github.com/yusiwen/TinyCode/issues/430).
- **Gap**: a branch can only be taken at the newest message, and only from inside the terminal UI; the
  link a fork writes cannot be corrected afterwards, and a session directory cannot be shared between
  machines. The storage layer is not the limit — `Store.Fork` already accepts any fork point — so S1 is
  a command and an address rather than a schema change.
- **Evidence**: `tui/update.go:1309` passes `len(m.messages)` as `forkAt` while `session.Store.Fork`
  (`session/session.go:246`) accepts any index and clamps it (`:295`); the help line offers
  `/fork [label]` only (`tui/update.go:1252`); `main.go:695-711` has no `--fork` and no `--compare`;
  `docs/sessions.md:69-74` records the three boundaries as deliberate.
- **S1 — fork at a chosen message**: `/fork @<n> [label]` keeps the first n messages, and `/fork ?`
  lists the indices with a one-line preview, because an index the user cannot see is not addressable.
  Bare `/fork` keeps forking at the newest message, and an out-of-range index is refused instead of
  clamped.
- **S2 — CLI parity** (**delivered 2026-11-29**,
  [#379](https://github.com/yusiwen/TinyCode/issues/379)): `--fork <id>[@<n>] [--label <name>]` prints the
  new branch id and exits; `--compare "<a> <b>"` prints the same block `/compare` does. n counts the
  saved messages, since the CLI has no live transcript, and an unusable point is refused, not clamped.
- **S3 — re-parent and rename** (**delivered 2026-11-29**,
  [#381](https://github.com/yusiwen/TinyCode/issues/381)): `--rename-session "<id> <new-id>"` moves the
  file, rewrites the `id` and re-links every child in one operation; `--reparent "<id> <parent>[@<n>]"`
  records a new link and fork point. Both refuse a taken or illegal id, self-parenting, a cycle and a
  point outside the parent's messages before writing anything, and neither rewrites a transcript — a
  disagreement with the new link is what `/compare` reports.
- **S4 — reach** (**filed 2026-12-07**,
  [#431](https://github.com/yusiwen/TinyCode/issues/431)): a session directory more than one machine can
  use. E2 delivered the read and run halves over the service; S4 adds the write half — `session:write`
  with fork, rename and re-parent endpoints, a store-wide lock for structural edits, and a refusal while
  a run is in flight. The supported topology is one host owning the directory and other machines going
  through `serve`; a network-mounted session directory is recorded as not supported, because the store's
  exclusion is a local advisory lock taken per flush, not a run-scoped lease. It is not part of E2
  because the forest, the ids and the fork point are session concerns.
- **Not planned**: merging two transcripts. A conversation has no merge semantics — no base to
  three-way merge against and no conflict to resolve — so S3 (re-parenting) is what was implementable,
  and it is delivered. Recorded so the boundary is not re-filed as a gap.
- **Effort** (estimates, not measured): S1 ~½ d; S2 ~1 d; S3 ~1 d; S4 ~2 d with E2 delivered.

---

## Verification deltas

Where the source report described a mechanism as absent while a narrower one exists, the entry
above records the real gap. The differences, so the overstated version is not re-derived:

| Code | The source report's version | What the re-check found |
| :--- | :--- | :--- |
| A2 | "the TUI has no token accounting implementation" | It has an estimated counter driving the status bar (`tui/view.go:428`, `tui/update.go:482-496`); what is missing is provider-reported usage |
| A3 | "no maximum token anywhere" | A per-run step budget and a per-request `max_tokens` cap exist; the cumulative budget and circuit breaker do not |
| A5 | "`agents.<name>.model` exists but no routing logic" | The key is read and applied per agent, including sub-agents; only provider routing and failover are missing |
| C2 | "no change preview with a commit loop" | `git_diff` + `git_commit` already form a manual preview-then-commit loop; the automatic loop and push/PR are missing |
| C3 | "worktree isolation has a location but no implementation" | `.worktrees/` is an agent-workflow artefact, not a product location (issue #167) |
| C4 | "no hooks or lifecycle events" | In-process tool-before, tool-after and per-step callbacks exist; configurable hooks and session lifecycle events do not |
| C5 | "no feeding of failures back to the model" | Compile-level LSP deltas *are* appended to write results; only test failures are not fed back |
| E4 | — | Correct, but `tlog`'s `"trace"` is a log level, not tracing |
| E5 | "project instruction files are not loaded" | Refuted outright — they are loaded (`internal/compose/compose.go:175-185`). The narrower residual, recorded as B8: sub-agents do not receive the context, it is read from the working directory only, it is injected at startup only, and it has no size cap |

Two counting errors in the source report are also worth recording:

- It says the inventory has 38 items; it has **39**.
- Its P0 table's rows sum to **31.5–51.5** man-days, while the table is introduced as "~30–35". The
  low end is about right; the high end is understated by roughly 16 days.
- Its test-count figures disagree with each other and with the repository: the README badge says
  710, a README changelog entry says 359, `CODEBASE.md` prose says 771, and the comment beside
  `CODEBASE.md:582`'s own command says 710. The measured values are **749** test functions in the
  main module and **848** repository-wide. Tracked separately, because it is a defect in this
  repository rather than in the source report: issue #170.

## A recommended reading order, not a commitment

The source report's P0 mixes three 8–15 day bets with four half-day-to-two-day certainties. Sorting
by certainty of return rather than by size:

1. **Certainties, days not weeks** — A1 (retry and backoff), A2 (usage), D5 (notification),
   F3 (tool-call validation). Each is independently shippable and removes a random failure or a
   wasted step. **Delivered** (their entries carry the **Picked up** lines), together with A3's token
   and cost halves, so this tier is empty: start at item 2 or 3 rather than here.
2. **Existing code waiting for a wire** — B1 and B2 (memory), which need a privacy decision before
   an implementation: pointing a default at a remote service is a design choice, not a plumbing
   task.
3. **The trust gap** — C1 (checkpoint and undo), the one item whose absence is felt on the first
   real mistake. **Delivered** (issue #234), and its last boundary — a `bash` command's writes —
   closed by [#238](https://github.com/yusiwen/TinyCode/issues/238); the limits that remain (paths
   outside the project root, effects outside the filesystem) are in
   [checkpoints.md](checkpoints.md).
4. **Escalate C7 above C6.** The Linux fence is real (path fence, Landlock, cgroup v2 kill); a
   container backend is a different deployment story rather than more of the same. Meanwhile macOS
   command confinement is *off on this project's own development machine*, which is a cost paid
   daily. **Delivered** (issue #247): the macOS launcher applies Seatbelt through
   `/usr/bin/sandbox-exec` and the default flipped with the capability, so this tier's cost is paid
   and C6 is what remains open.
5. **Bets that need a spike before an implementation** — B4 (repo index), F1 (evaluation), and the
   larger D and E items. For these the first increment should answer "is this worth it" with
   measurements on real tasks, and the issue should carry the condition under which the work is
   abandoned.
6. **Long-horizon execution** — D7 (persistent goal and continuation driver). **Delivered** (issue
   #259, prerequisite [#258](https://github.com/yusiwen/TinyCode/issues/258) landed first). It is
   the mechanism F1's next task set needs: the domain can now be a real repository and a multi-hour
   refactor, because a round is a whole turn and the goal continues it. Mid-run steering landed
   afterwards ([#269](https://github.com/yusiwen/TinyCode/issues/269)); what it leaves open is an
   independent judgement of "complete".
