# A local service mode: exposure, permissions and the event contract

**Proposed 2026-11-30** on issue [#385](https://github.com/yusiwen/TinyCode/issues/385), for roadmap
entry E2 ([roadmap.md](roadmap.md)). This is the design, not the change: implementation starts with S1
once the decisions in §9 are confirmed. E1 (TinyCode as an MCP server) is deliberately out of scope, and
H4's S4 (a session directory more than one machine can use) depends on this entry without being part of
it.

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

- Binds `127.0.0.1` and `::1` only. `--listen` takes an address but exits non-zero for anything that is
  not loopback, naming the deferred S4 decision; there is no flag that overrides it.
- `--port` defaults to `7707`; `--port 0` picks an ephemeral port and prints it, which is what tests
  use.
- A request carrying an `Origin` header is refused with 403: this is not a browser API, and a page on
  some other site must not be able to spend a local token it never had.
- No TLS in v1. Loopback is the boundary; a certificate on a loopback socket buys nothing.

## 2. The token

- 32 random bytes, hex-encoded, generated at startup. Written to `<session-dir>/../serve.token`
  (mode `0600`) through the same temporary-file-and-rename rule the session files use; the **path** is
  printed, the token never is.
- `--token-file <path>` supplies one instead (a provisioning script, a container secret); the file is
  read, not rewritten.
- Every `/v1` request needs `Authorization: Bearer <token>`, including `/v1/health`: a half-open
  service answers nothing useful to an unauthenticated caller. A missing or wrong token is 401 with
  `WWW-Authenticate: Bearer` and creates nothing; the comparison is constant-time.
- The server refuses to start if it cannot write the token file. Starting without a token because the
  disk was read-only is the one failure that turns a local service into an open one.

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
- **One root per run.** `project_root` comes from the request (default: the server's working directory)
  and the boundary is installed for that run; a request cannot widen it, and a second run may not
  change it under an active one.
- Command checks are the structural ones H2 delivered, applied identically; nothing about the service
  weakens them.

## 4. The HTTP surface

All paths are `/v1`; JSON in and out; an unknown path is 404, a wrong method 405, a wrong content type
415.

| Method and path | Body | Success | Refusals |
| :--- | :--- | :--- | :--- |
| `GET /v1/health` | — | 200 `{"ok":true,"version":"…"}` | 401 |
| `POST /v1/runs` | `{"session_id"?, "prompt", "mode"?, "project_root"?}` | 201 `{"run_id","session_id"}` | 400 empty prompt, 401, 409 a run is active, 415 |
| `GET /v1/runs/{id}/events` | — | 200 `text/event-stream` | 401, 404 |
| `POST /v1/runs/{id}/cancel` | — | 202 `{"cancelled":true}` | 401, 404, 409 already finished |
| `GET /v1/sessions` | — | 200 `[{id,title,message_count,parent_session,fork_at,updated_at}]` | 401 |
| `GET /v1/sessions/{id}` | — | 200 `{"summary":{…},"messages":[…]}` | 401, 404 |

A run without `session_id` creates one named `API-<YYYYMMDD-HHMMSS>-<4 hex>` in the configured session
directory (the random suffix keeps two runs in one second apart, which the TUI's timestamp ids do not
need to). With `session_id` it resumes that session, exactly as `--resume` does: the transcript and the
model history are rebuilt from the file, and the run appends to it.

The session endpoints return JSON, not the tree text: `--list-sessions` is a rendering, and a client
that wants the forest can rebuild it from `parent_session`, which is the authoritative link (H3).

## 5. The event contract

One SSE event per stream callback, with a stable envelope:

```text
event: text.delta
id: 7
data: {"v":1,"run_id":"run-3f2a9c11","seq":7,"ts":"2026-11-30T10:00:00Z","type":"text.delta","text":"the "}
```

| Event | Payload besides the envelope |
| :--- | :--- |
| `run.start` | `session_id`, `model`, `provider`, `mode`, `project_root` |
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
  (`final`, `budget`, `blocked`, `step_limit`, `cancelled`, `error`) — one vocabulary for a run,
  whether it is read from the stream or from the trajectory.
- A comment line `: ping` every 15 s keeps an idle stream alive through a buffering proxy.
- **No replay.** `Last-Event-ID` is ignored; a client that reconnects sees only events emitted after it
  reconnected, and a run that finished while nobody was listening is read from its session file. Event
  replay needs a durable per-run event log, which is a different entry.
- Argument and result *content* is not on the wire in v1, only identity and outcome: the transcript is
  in the session file, and streaming file contents into an event log would make the stream a second
  record to keep consistent.

The envelope exists so E1 can map it: `seq`/`run_id` become MCP progress tokens, `run.end` the tool
result, cancellation the `notifications/cancelled` handler. No MCP shape is implemented here.

## 6. Concurrency and lifecycle

- One active run per session, and one globally in v1 (a local, single-user service; a second
  concurrent run buys nothing and doubles the provider spend nobody is watching). A conflicting submit
  is 409 with `{"active_run":"run-…"}`.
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
UI, no image prompts in v1 (a base64 body is a later slice, not a wire-format change to the envelope).

## 8. Slices

- **S1 — the seam.** A headless run session: create or resume, submit, emit the callbacks of §5,
  cancel, persist the session and the trajectory at the end. No transport. In-process tests with a
  scripted provider.
- **S2 — `serve`, SSE and the token.** `tinycode serve --port …`, the endpoints of §4 (health, runs,
  events, cancel), the token file, the loopback refusal, and the 401/403/404/405/409/415 paths. Tests
  against a real listener; one end-to-end run through the provider stub.
- **S3 — sessions and documentation.** The two session endpoints, the usage section of this page,
  README and CODEBASE.
- **S4 — remote, deferred by name.** The conditions for leaving loopback: TLS, per-client tokens, an
  audit log, and an answer for tool permissions when the caller is not the person at the machine.
  Recorded here so a later `--listen` is a decision, not a config flag.

## 9. Decisions waiting on confirmation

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

## 10. Failure modes the tests must cover

- Token file unreadable or unwritable → the server refuses to start (never starts open).
- No token, wrong token, `Origin` header → 401/403, and no run, session or file created.
- Port in use, or a non-loopback `--listen` → exit non-zero with the reason on stderr.
- Second run in one session, cancel after the run ended → 409, no side effects.
- Disconnecting the event stream cancels the run; the session file still holds the transcript.
- An out-of-root write from a service run → `tool.result{status:"denied"}` and the file absent.
- A run that ends in `error` or `budget` carries that `stop_reason` in `run.end` and in the trajectory.
