# Reference pages

Every durable reference page in this repository, by topic. The repository-level
documents sit outside this directory: [CODEBASE.md](../CODEBASE.md) is the package and
file map, [README.md](../README.md) the user-facing tour, and [AGENTS.md](../AGENTS.md)
the rules an agent working here has to follow.

## Verification and environment

| Page | What it answers |
| --- | --- |
| [local-verification.md](local-verification.md) | How to run the suite on this machine, the agent sandbox's redirects, and every gated target |
| [tests.md](tests.md) | How the agent runs a project's own test command and reads the result back |
| [tui-verification.md](tui-verification.md) | How the terminal UI is verified, layer by layer, and how to add a scenario |
| [windows.md](windows.md) | What building and running on Windows means, and where the boundary is |

## Working with the agent

| Page | What it answers |
| --- | --- |
| [sessions.md](sessions.md) | The session file, branches, fork, export and search |
| [goals.md](goals.md) | One objective continued across turns: rounds, budget, blocker |
| [images.md](images.md) | Attaching a picture to a message, and how each backend serialises it |
| [checkpoints.md](checkpoints.md) | Undo of a tool call's file effects, and what it does not cover |
| [hooks.md](hooks.md) | Commands declared in your own config, run at a tool or run boundary |
| [i18n.md](i18n.md) | Interface languages and the message catalogue |
| [git-loop.md](git-loop.md) | Turning a run's changes into a commit, a branch, a pull request |
| [trajectories.md](trajectories.md) | The per-run JSONL record: fields, retention, how to read it |

## Confinement and isolation

| Page | What it answers |
| --- | --- |
| [sandbox.md](sandbox.md) | What tool confinement restricts, and what it does not promise |
| [tiers.md](tiers.md) | Isolation tiers: a mode versus a container, and how one is chosen |
| [parallel.md](parallel.md) | Parallel sub-agents: worktree isolation and merge |

## Decisions and measurements

Each of these records why something is the way it is, or the number it was decided on.

| Page | What it answers |
| --- | --- |
| [memory-decision.md](memory-decision.md) | Why recall is wired but writes are explicit (2026-10-25) |
| [memory-bench.md](memory-bench.md) | The recall benchmark: corpus, queries, four numbers per group |
| [pricing-decision.md](pricing-decision.md) | What model pricing ships, and what it will not (2026-10-14) |
| [eval.md](eval.md) | The evaluation spike: what it measures, why it is gated |
| [repo-index-spike.md](repo-index-spike.md) | Whether a repository index is needed: the measurement (2026-10-28) |
| [service-mode.md](service-mode.md) | The local service mode E2 will build: exposure, the token, permissions without a terminal, the HTTP surface and the event contract — §9 awaits confirmation (2026-11-30) |

## Process

| Page | What it answers |
| --- | --- |
| [releasing.md](releasing.md) | Cutting a release from a tag: the checklist before pushing it |
| [roadmap.md](roadmap.md) | Missing capabilities, recorded as a record rather than a commitment |
