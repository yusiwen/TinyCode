# A local service mode: exposure, permissions and the event contract

**Proposed 2026-11-30** on issue [#385](https://github.com/yusiwen/TinyCode/issues/385), for roadmap
entry E2 ([roadmap.md](roadmap.md)); the eight decisions in §9 were confirmed on 2026-12-03. This is the
design, not the change: implementation starts with S1. E1 (TinyCode as an MCP server) is deliberately
out of scope, and H4's S4 (a session directory more than one machine can use) depends on this entry
without being part of it. §10 records the seams v1 has to leave, so that a later widening is an
addition rather than a rewrite.

## The verdict

A loopback-only HTTP/SSE service that runs one conversation at a time and reports through an event
stream whose envelope is shaped for MCP, so that E1 can later be a second adapter over the same seam
instead of a second run driver. It ships with a bearer token, a permission policy for a caller with no
terminal to approve anything, and a refusal to bind anywhere but loopback.

E2 comes before E1 because E1 is a protocol front-end for this seam and unblocks nothing else on the
roadmap, while E2 is the prerequisite of S4 and the natural substrate for an IDE surface (E3). The
run seam — create or resume a session, submit a prompt, stream events, cancel, persist — is the real
work; the HTTP transport is the part that can wait a slice longer.

## 1. Exposure

- Binds `127.0.0.1` by default; `--port` defaults to `7707` and `--port 0` picks an ephemeral port and
  prints it.
- **Leaving loopback is a decision, not a flag** (issue #418). `--listen` accepts another address only
  with `--tls-cert`/`--tls-key` and `--clients-file`; the refusal names whichever is missing. TLS is not
  optional off loopback, and neither are named clients: the two facts the audit log needs (an encrypted
  transport, a client identity) are present before the service is useful.
- A request carrying an `Origin` header is refused with 403: this is not a browser API, and a page on
  some other site must not be able to spend a token it never had. The allowlist is empty in v1; a later
  browser surface adds entries rather than removing the check (§10).

## 2. Tokens and clients

- The **loopback default** is one client named `local` holding every scope. Its token is 32 random
  bytes, hex-encoded, written to `<session-dir>/../serve.token` (mode `0600`) through the same
  temporary-file-and-rename rule the session files use; the **path** is printed, the token never is.
  `--token-file` supplies one instead (a provisioning script, a container secret).
- **Off loopback** the clients come from `--clients-file`:

  ```json
  {"clients": [
    {"name": "ide", "token": "…", "scopes": ["run:start", "run:read", "run:cancel", "session:read"]}
  ]}
  ```

  The scopes are `run:start`, `run:read`, `run:cancel` and `session:read`; `"*"` is all of them. A
  client without the scope a route needs is refused with 403 `insufficient_scope`.
- The file is **re-read when it changes**, so a token is revoked — or a client added — without a
  restart. A file that does not parse keeps the previous set: a half-written file must not become an
  empty allow-list.
- Every `/v1` request needs `Authorization: Bearer <token>`, including `/v1/health`: a half-open
  service answers nothing useful to an unauthenticated caller. A missing or unknown token is 401 with
  `WWW-Authenticate: Bearer` and creates nothing; every configured token is compared in constant time.
- The server refuses to start if it cannot write the token file or read the clients file. Starting
  without one is the one failure that turns a local service into an open one.

## 3. Permissions: a caller with no terminal

The TUI answers a write outside the project root with a dialog. There is nobody to answer one here, so
the policy is chosen in advance and reported:

- **Build by default, plan on request.** `mode: "plan"` allows the read-only run the TUI's plan mode
  allows (no approvals needed either way). There is no interactive approval of any kind.
- **Deny and report.** An out-of-root write, a denied command, or a sandbox refusal is reported as a
  `tool.result` event with `status: "denied"`; the run continues, because the model can adapt exactly
  as it does after a refused tool call in the TUI.
- **Persistent grants are not consulted.** `sandbox_allow` decisions live in the user's own file and
  were approved at a terminal; a service caller does not inherit them.
- **A grant is the operator's decision.** A request may ask for directories in `grants` for that one
  run; the service refuses any that the operator's `--grant-root` list does not contain (403
  `grant_refused`), records the accepted grant with the run id, and the run's frozen policy carries it.
  A caller cannot widen its own boundary.
- **One root per run.** `project_root` comes from the request (default: the server's working directory)
  and the boundary is installed for that run; the grants are the only addition, and a second run may not
  change either under an active one.
- Command checks are the structural ones H2 delivered, applied identically; nothing about the service
  weakens them.

## 4. The HTTP surface

All paths are `/v1`; JSON in and out; an unknown path is 404, a wrong method 405, a wrong content type
415.

| Method and path | Body | Success | Refusals |
| :--- | :--- | :--- | :--- |
| `GET /v1/health` | — | 200 `{"ok":true,"version":"…"}` | 401 |
| `POST /v1/runs` | `{"session_id"?, "prompt", "mode"?, "project_root"?, "grants"?, "parts"?}` | 201 `{"run_id","session_id"}` | 400 empty prompt, 401, 403 a grant outside the operator roots, 409 a run is active, 415 a non-text part |
| `GET /v1/runs/{id}/events` | — | 200 `text/event-stream` | 401, 404 |
| `POST /v1/runs/{id}/cancel` | — | 202 `{"cancelled":true}` | 401, 404, 409 already finished |
| `GET /v1/sessions` | — | 200 `{"sessions":[{id,title,message_count,parent_session,fork_at,updated_at}],"next":null}` | 401 |
| `GET /v1/sessions/{id}` | — | 200 `{"summary":{…},"messages":[…]}` | 401, 404 |

A run without `session_id` creates one named `API-<YYYYMMDD-HHMMSS>-<4 hex>` in the configured session
directory (the random suffix keeps two runs in one second apart, which the TUI's timestamp ids do not
need to). With `session_id` it resumes that session, exactly as `--resume` does: the transcript and the
model history are rebuilt from the file, and the run appends to it.

The session endpoints return JSON, not the tree text: `--list-sessions` is a rendering, and a client
that wants the forest can rebuild it from `parent_session`, which is the authoritative link (H3).
The list is wrapped in `{"sessions":…,"next":null}` and the run body reserves `parts` (§10), so
pagination and image prompts add fields instead of changing the shape of a request or a response a v1
client already sends.

## 5. The event contract

One SSE event per stream callback, with a stable envelope:

```text
event: text.delta
id: 7
data: {"v":1,"run_id":"run-3f2a9c11","seq":7,"ts":"2026-11-30T10:00:00Z","type":"text.delta","text":"the "}
```

| Event | Payload besides the envelope |
| :--- | :--- |
| `run.start` | `session_id`, `model`, `provider`, `mode`, `project_root`, `grants` |
| `reasoning.delta` | `text` |
| `text.delta` | `text` |
| `tool.call` | `call_id`, `name` |
| `tool.result` | `call_id`, `status` (`ok`/`error`/`denied`), `bytes` |
| `step.done` | `step` |
| `usage` | `prompt_tokens`, `completion_tokens`, `cached_tokens`, `cost`? |
| `error` | `kind`, `message`; a run-ending error is followed by `run.end` |
| `run.end` | `stop_reason`, `steps`, `tokens`, `cost`? |

- `seq` starts at 1 per run and is monotonic; it is also the SSE `id`, so a client can tell a gap from
  a quiet run. `run.end` is always the last event, and its `stop_reason` is one of E4's
  (`final`, `budget`, `blocked`, `step_limit`, `cancelled`, `error`, `empty_response`) — one vocabulary for a run,
  whether it is read from the stream or from the trajectory.
- `call_id` is unique within a run: the agent's tool event carries the provider's own id, which two
  backends repeat (Gemini and Ollama name a call by its function), so the adapter builds the wire id
  from the step and the call's position in it. `step` is the run's 0-based counter, the same one the
  trajectory records; `bytes` on `tool.result` is the size of the text the model received, after
  truncation, because that is what the run consumed.
- The envelope is versioned (`"v":1`): a field may be added, never repurposed, and a client must ignore
  fields it does not know. That rule is what lets every seam in §10 stay additive.
- A comment line `: ping` every 15 s keeps an idle stream alive through a buffering proxy.
- **No replay.** A run's *first* stream starts at the beginning of its in-memory journal — that is what
  makes `POST` → `GET` reliable even for a run that finished immediately — and a later stream of the
  same run starts at the current end, so a client that reconnects sees only events emitted after it
  reconnected. A run the server no longer holds (after a restart) is read from its session file. `Last-Event-ID`
  is parsed and ignored rather than rejected — the request is reserved, so a replaying server later
  accepts exactly what a v1 client sends (§10). Event replay needs a durable per-run event log, which is
  a different entry.
- Argument and result *content* is not on the wire in v1, only identity and outcome: the transcript is
  in the session file, and streaming file contents into an event log would make the stream a second
  record to keep consistent.

The envelope exists so E1 can map it: `seq`/`run_id` become MCP progress tokens, `run.end` the tool
result, cancellation the `notifications/cancelled` handler. No MCP shape is implemented here.

## 6. Concurrency and lifecycle

- One active run per session, and one globally in v1 (a local, single-user service; a second
  concurrent run buys nothing and doubles the provider spend nobody is watching). The limit is a gate
  over a registry keyed by `run_id`, not a `*Run` field on the server (§10), so raising it is a policy
  change. A conflicting submit is 409 with `{"active_run":"run-…"}`.
- One process writes a session at a time. A flush takes an exclusive lock on the session file, and a
  session that was *loaded* refuses to replace a file another process wrote after it was read, with the
  named `session changed on disk` error; the first writer's transcript stays. The rule is about the
  file, not the run: it holds for the TUI and `serve` alike, because they share one session store
  (issue #408).
- The stream is the run's lifeline: closing it cancels the run. Work nobody can observe is worse than
  work that stops, and a finished run is still readable from its session file. (The rejected
  alternative — a run outliving its stream — needs a durable event log to be useful, and that is
  deliberately not in v1.)
- Cancellation goes through the run's `context`, the same one the TUI's Ctrl+C uses; the stream ends
  with `run.end{stop_reason:"cancelled"}` unless it had already ended, which is 409.
- Shutdown cancels every active run, lets each persist its session and trajectory, then closes the
  streams. It does not wait for the model to finish.

## 7. What this is not

Not E1: no MCP server, no server-initiated sampling or elicitation. Not remote: anything that is not
loopback is refused by name until S4. Not multi-user, no TLS, no event replay, no WebSocket, no browser
UI, no image prompts in v1 (the run body reserves `parts` for them, so an image is a later slice and not
a new body shape — §10).

## 8. Slices

- **S1 — the seam.** A headless run session: create or resume, submit, emit the callbacks of §5,
  cancel, persist the session and the trajectory at the end. No transport. In-process tests with a
  scripted provider. The seams of §10 that live below the transport are part of this slice: the run
  registry with its admission gate, and the `PermissionPolicy` the run asks.
- **S2 — `serve`, SSE and the token.** `tinycode serve --port …`, the endpoints of §4 (health, runs,
  events, cancel), the token file, the loopback refusal, and the 401/403/404/405/409/415 paths. Tests
  against a real listener; one end-to-end run through the provider stub. The shapes §10 settles land
  here: `parts` reserved and rejected for non-text, the wrapped session list, the error body, the
  ignored `Last-Event-ID`, and the `Authenticator` that yields a `Caller`.
- **S3 — sessions and documentation.** The two session endpoints, the usage section of this page,
  README and CODEBASE.
- **S4 — remote, deferred by name.** The conditions for leaving loopback: TLS, per-client tokens, an
  audit log, and an answer for tool permissions when the caller is not the person at the machine.
  Recorded here so a later `--listen` is a decision, not a config flag.

## 9. Decisions (v1 defaults, confirmed 2026-12-03)

| # | Decision | Alternative rejected |
| :--- | :--- | :--- |
| 1 | Loopback only; `--listen` refuses anything else | A `--allow-remote` flag now, with the security work later |
| 2 | Bearer token required for every request, including health | Trust the loopback interface |
| 3 | No dialogs: deny and report, build by default, plan on request | A permission queue the client could answer |
| 4 | Persistent grants not inherited | Reuse the user's `sandbox_allow` file |
| 5 | One run per session, one globally | Concurrent runs in v1 |
| 6 | The stream is the lifeline; disconnect cancels | Runs outlive their stream, with no event log |
| 7 | No event replay in v1 | A durable per-run event log now |
| 8 | Text prompts only in v1 | Images (base64) on the run body |

Each row is the v1 default; §10 is the seam it sits on, so a later row can change without moving the
wire or the call sites.

## 10. Room to grow: the seams v1 must leave

v1 is the small set of §9, but every one of them has to be a *setting on a seam* rather than a
hard-coded behaviour: the later change must be an addition to both the wire and the code. The rule for
each seam is the same — **v1 already carries the identifier or the interface the v2 change needs**.

- **Exposure (decision 1).** One `ResolveListen` answers with the address to bind or the reason not to;
  its policy admits loopback freely and off loopback only with TLS and named clients, so the remote
  slice added a rule rather than a second code path. The `Origin` check is an allowlist that is empty in
  v1, so a browser surface later adds entries instead of replacing the check. A second instance passes
  `--token-file` or `--clients-file` rather than sharing `serve.token`, so no locking and no path
  derivation is invented later.
- **Authentication (decision 2).** An `Authenticator` returns a `Caller`; the implementation compares
  every configured client's token in constant time and the handlers read the `Caller` from the request
  context, never the `Authorization` header. That is why S4's per-client tokens, scopes, the audit log
  and reload-without-restart were an addition to the client set plus the middleware — not a pass over
  every handler. The scheme stays `Bearer`.
- **Audit (decision 2, S4).** One `record` seam writes the append-only JSONL log; the command always
  gives it a path. Every refusal (auth, origin, scope, grant) is an entry, and so is every accepted
  request and run action, so a later audit surface reads the same file rather than a second record.
- **Permissions (decisions 3 and 4).** The run asks a `PermissionPolicy`, the same seam the TUI's
  dialog sits on, and v1's implementation never asks: it denies, reports and continues. `tool.result`
  carries `status` (`ok`/`error`/`denied`) plus a stable `reason_code`, so an approval queue adds a
  `pending` status and a resolution endpoint without touching the existing fields. Grants are read
  through a store whose v1 implementation is empty; a service-scoped store is a second implementation,
  not a change to the run request.
- **Concurrency (decision 5).** The server holds a registry keyed by `run_id` behind an admission gate
  whose v1 limit is one run globally and one per session — not a `*Run` field and not a mutex around
  the handler. Raising the limit, or queueing instead of refusing, is then a gate policy, and every
  endpoint already addresses a run by `run_id`.
- **Lifetime (decision 6).** The run owns its lifecycle; the HTTP handler is a subscriber, and the
  disconnect cancels because one call in the handler's teardown says so. Removing that call is the
  whole change on this axis, and it needs the durable log of decision 7, not a different run object.
- **Events (decision 7).** `seq`/`id` are already monotonic per run and independent of wall-clock, and
  `Last-Event-ID` is parsed and ignored rather than rejected, so a replaying server accepts the same
  requests a v1 client sends. The run emits through a subscriber interface, so a journal is a second
  subscriber plus a reader, not a second emitter.
- **Prompts (decision 8).** The run body keeps `prompt` as the text shorthand and reserves
  `parts: [{"type":"text","text":…}]`; a non-text part is 415 with a code in v1. An image is a new part
  type, never a new body shape.

Two shapes would otherwise have to break, so they are settled now:

- `GET /v1/sessions` returns `{"sessions":[…],"next":null}`, not a bare array: pagination adds a cursor
  instead of turning an array into an object.
- Every refusal returns `{"error":{"code":"…","message":"…"}}` with a documented code set, and the
  run-ending vocabulary stays `stop_reason`. The code is for programs and the message for people;
  neither is prose a client has to parse.

What the service deliberately does **not** promise: that a run survives a server restart, or that an
event stream is complete (the journal is in memory, and a reconnect starts at the current end). A token
*can* be revoked without a restart (the clients file is re-read) and the service *can* be reached from
another machine with TLS and a clients file — those were S4's subjects and are now implemented, so
promising them is no longer a rewrite risk.

## 11. Failure modes the tests must cover

- Token file unreadable or unwritable → the server refuses to start (never starts open).
- No token, wrong token, `Origin` header → 401/403, and no run, session or file created.
- Port in use, or a non-loopback `--listen` → exit non-zero with the reason on stderr.
- Second run in one session, cancel after the run ended → 409, no side effects.
- Disconnecting the event stream cancels the run; the session file still holds the transcript.
- An out-of-root write from a service run → `tool.result{status:"denied"}` and the file absent.
- A run that ends in `error` or `budget` carries that `stop_reason` in `run.end` and in the trajectory.
- A second process flushing a loaded session → the named `session changed on disk` error, and the
  first process's transcript intact.
- A second stream of one run starts at the current end, not at `seq` 1; the first starts at `seq` 1.
- A non-loopback `--listen` without TLS, or without a clients file → exit non-zero naming what is
  missing.
- A plaintext request to the TLS listener → not served; a request with an unknown or revoked token →
  401, and the refusal is in the audit log.
- A client without the route's scope → 403 `insufficient_scope`; a grant outside the operator's
  `--grant-root` list → 403 `grant_refused`, recorded, and no run starts.
- A clients file that stops parsing → the previous client set stays in force.
- A body with a non-text `parts` element → 415, and no run or session is created.
- A request carrying `Last-Event-ID` → served normally, the header ignored (reserved for §10).

## 12. Using it

Start the service and read the token path it prints; the token itself is never printed (`--port 0` picks an
ephemeral port, `--token-file` uses a provisioned one instead):

```bash
tinycode serve --port 7707
# TinyCode service on http://127.0.0.1:7707 (token file: ~/.tinycode/serve.token)
TOKEN=$(cat ~/.tinycode/serve.token)
```

Every request carries the token, health included; an `Origin` header is refused.

```bash
curl -s -H "Authorization: Bearer $TOKEN" http://127.0.0.1:7707/v1/health
# {"ok":true,"version":"…"}

curl -s -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
     -d '{"prompt":"summarize the repository","mode":"plan","project_root":"/repo"}' \
     http://127.0.0.1:7707/v1/runs
# {"run_id":"run-…","session_id":"API-…"}
```

Then follow the run — the stream is its lifeline, so closing it cancels the run, and `run.end` is the last
event:

```bash
curl -N -H "Authorization: Bearer $TOKEN" http://127.0.0.1:7707/v1/runs/run-…/events
# event: run.start
# id: 1
# data: {"v":1,"run_id":"run-…","seq":1,"ts":"…","type":"run.start","session_id":"API-…",…}
```

Cancelling and reading the store:

```bash
curl -s -X POST -H "Authorization: Bearer $TOKEN" \
     http://127.0.0.1:7707/v1/runs/run-…/cancel
# {"cancelled":true}

curl -s -H "Authorization: Bearer $TOKEN" "http://127.0.0.1:7707/v1/sessions"
# {"sessions":[{"id":"API-…","message_count":4,…}],"next":null}

curl -s -H "Authorization: Bearer $TOKEN" "http://127.0.0.1:7707/v1/sessions/API-…"
# {"summary":{…},"messages":[…]}
```

One run at a time in v1: a second `POST /v1/runs` is `409` with the active `run_id`. A resumed session that
another process is writing is refused by the session store (`session changed on disk`, §6).

### Off loopback

A listener that is not loopback needs TLS and a clients file, and the operator names the directories a
request may ask to add for one run:

```bash
tinycode serve --listen 0.0.0.0 --port 7707 \
  --tls-cert /etc/tinycode/cert.pem --tls-key /etc/tinycode/key.pem \
  --clients-file /etc/tinycode/clients.json \
  --grant-root /srv/shared
# TinyCode service on https://0.0.0.0:7707 (clients file: …, audit: ~/.tinycode/serve.audit.jsonl)

curl --cacert /etc/tinycode/cert.pem -H "Authorization: Bearer $IDE_TOKEN" \
     https://host.example:7707/v1/health

curl --cacert /etc/tinycode/cert.pem -H "Authorization: Bearer $IDE_TOKEN" \
     -H 'Content-Type: application/json' \
     -d '{"prompt":"…","project_root":"/repo","grants":["/srv/shared/assets"]}' \
     https://host.example:7707/v1/runs
```

`clients.json` is the provisioned list of §2; rewriting it revokes or adds a client without a restart. Every
request and refusal, and every run start, cancel and end, is appended to the audit log under the name of the
client that asked — `/etc/tinycode` and the audit file are the operator’s to protect.
