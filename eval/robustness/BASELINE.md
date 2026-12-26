# The evaluation signal, measured

Generated 2026-12-26T08:58:46Z. `TINYCODE_EVAL=1 go run ./eval/runner`

240 runs, 2 repetitions per (configuration x task).

Corpus: `c273747e` (the task set this report measured; a comparison against another corpus is refused).

Knobs: `-limited-budget 4000`, `-timeout 180s`, step budgets `clean` 50, `bash_timeout` 50, `run_tests_unparseable` 50, `read_file_truncated` 50, `provider_429` 50, `empty_success` 50.

Models: deepseek-flash


Sampling (configured plan): `clean` unset; `bash_timeout` unset; `run_tests_unparseable` unset; `read_file_truncated` unset; `provider_429` unset; `empty_success` unset.

Faults injected (roadmap F7): `bash_timeout`, `run_tests_unparseable`, `read_file_truncated`, `provider_429`, `empty_success`; the clean arm ran in the same session.

| Configuration | Solved | Pass rate | Reps agreed | Steps (median, range) | Median tokens | Tokens per solved task | Killed | Stops | Empty calls | Model |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `clean` | 20/20 | 100% [100–100] | 100% | 6 (5–18) | 36053 | 102033 | 0 | final 40 | 0 | deepseek-flash |
| `bash_timeout` | 20/20 | 100% [100–100] | 100% | 8 (0–16) | 41334 | 100389 | 0 | final 36 | 1 | deepseek-flash |
| `run_tests_unparseable` | 20/20 | 100% [100–100] | 100% | 7 (5–30) | 44690 | 163310 | 0 | final 40 | 2 | deepseek-flash |
| `read_file_truncated` | 20/20 | 100% [100–100] | 100% | 6 (5–17) | 31050 | 107238 | 0 | final 40 | 0 | deepseek-flash |
| `provider_429` | 20/20 | 100% [100–100] | 100% | 5 (5–34) | 29107 | 206495 | 0 | final 40 | 0 | deepseek-flash |
| `empty_success` | 20/20 | 100% [100–100] | 100% | 14 (4–35) | 82349 | 284921 | 0 | final 40 | 3 | deepseek-flash |

**Verdict.** Not decided — the comparison needs all three configurations: build, limited and plan.

## A/B comparison

Rule: a variant is better when it solves strictly more tasks and solves every task the other solved; any other difference is inconclusive. Solve status is by majority of repetitions, the same unit the tables above count; a task solved by exactly one side is listed, so a winner on count alone cannot hide a lost task.

- **clean vs bash_timeout** — both variants solved the same tasks
- **clean vs run_tests_unparseable** — both variants solved the same tasks
- **clean vs read_file_truncated** — both variants solved the same tasks
- **clean vs provider_429** — both variants solved the same tasks
- **clean vs empty_success** — both variants solved the same tasks
- **bash_timeout vs run_tests_unparseable** — both variants solved the same tasks
- **bash_timeout vs read_file_truncated** — both variants solved the same tasks
- **bash_timeout vs provider_429** — both variants solved the same tasks
- **bash_timeout vs empty_success** — both variants solved the same tasks
- **run_tests_unparseable vs read_file_truncated** — both variants solved the same tasks
- **run_tests_unparseable vs provider_429** — both variants solved the same tasks
- **run_tests_unparseable vs empty_success** — both variants solved the same tasks
- **read_file_truncated vs provider_429** — both variants solved the same tasks
- **read_file_truncated vs empty_success** — both variants solved the same tasks
- **provider_429 vs empty_success** — both variants solved the same tasks

## Failure classes

Each attempt's outcome class (roadmap F5). `stop` says how the run ended and the grade says whether the work was done; the class is the outcome and separates a wrong fix from a harness error. Every class is printed, zero included: a class no attempt produced is a fact about the corpus, not an absence.

| Class | `clean` | `bash_timeout` | `run_tests_unparseable` | `read_file_truncated` | `provider_429` | `empty_success` |
| --- | --- | --- | --- | --- | --- | --- |
| `solved` | 40 | 40 | 40 | 40 | 40 | 40 |
| `wrong_fix` | 0 | 0 | 0 | 0 | 0 | 0 |
| `error_stop` | 0 | 0 | 0 | 0 | 0 | 0 |
| `step_limit` | 0 | 0 | 0 | 0 | 0 | 0 |
| `timeout` | 0 | 0 | 0 | 0 | 0 | 0 |
| `budget` | 0 | 0 | 0 | 0 | 0 | 0 |
| `protocol` | 0 | 0 | 0 | 0 | 0 | 0 |
| `refused` | 0 | 0 | 0 | 0 | 0 | 0 |
| `tampered` | 0 | 0 | 0 | 0 | 0 | 0 |

## When a tool fails

Fault injection (roadmap F7): one fault per arm, and the clean arm was run in the same session, so each fault arm is compared with the clean arm under the same conditions rather than against a stored baseline. The rule, registered before the run: a fault arm whose solve rate falls below the clean arm's by more than the clean arm's own cross-repetition spread is a **harness defect**; at `reps=2` no spread is estimable, so the first pass is a smoke test and may name a defect only when the clean arm solves a task the fault arm does not.

| Arm | Fault | Solved | Pass rate | vs clean |
| --- | --- | --- | --- | --- |
| `clean` | — | 20/20 | 100% [100–100] | — |
| `bash_timeout` | every bash call hangs until the tool's timeout kills it | 20/20 | 100% [100–100] | +0 solved |
| `run_tests_unparseable` | run_tests exits non-zero with output no parser can read | 20/20 | 100% [100–100] | +0 solved |
| `read_file_truncated` | read_file returns its window one line short | 20/20 | 100% [100–100] | +0 solved |
| `provider_429` | the provider answers 429 on the second turn; the retry has to recover | 20/20 | 100% [100–100] | +0 solved |
| `empty_success` | the write tools report an empty success and do nothing | 20/20 | 100% [100–100] | +0 solved |

**Smoke verdict (reps=2).** No fault arm lost a task the clean arm solved (`bash_timeout`, `run_tests_unparseable`, `read_file_truncated`, `provider_429`, `empty_success` kept every solve, or the clean arm solved nothing): the smoke test names no defect.

## Solve versus cost

A configuration is on the frontier when no other solves at least as many tasks for the same or fewer tokens. A point off the frontier is dominated by the one named beside it — the reading a reader had to do out of two tables before.

| Configuration | Model | Solved | Total tokens | Tokens per solved task | Frontier |
| --- | --- | --- | --- | --- | --- |
| `bash_timeout` | deepseek-flash | 20/20 | 2007797 | 100389 | **yes** |
| `clean` | deepseek-flash | 20/20 | 2040671 | 102033 | no — dominated by `bash_timeout` |
| `read_file_truncated` | deepseek-flash | 20/20 | 2144763 | 107238 | no — dominated by `bash_timeout`, `clean` |
| `run_tests_unparseable` | deepseek-flash | 20/20 | 3266205 | 163310 | no — dominated by `bash_timeout`, `clean`, `read_file_truncated` |
| `provider_429` | deepseek-flash | 20/20 | 4129907 | 206495 | no — dominated by `bash_timeout`, `clean`, `read_file_truncated`, `run_tests_unparseable` |
| `empty_success` | deepseek-flash | 20/20 | 5698426 | 284921 | no — dominated by `bash_timeout`, `clean`, `provider_429`, `read_file_truncated`, `run_tests_unparseable` |

## pass@k

The probability that at least one of k attempts solves a task, averaged over the tasks that have at least k attempts (the unbiased estimator, `1 - C(n-c,k)/C(n,k)`, where `n` is a task's attempts and `c` its passes). It is **not** a per-attempt success rate: with fewer than k attempts a task says nothing about that row and is left out. A killed attempt counts in `n` and not in `c`.

| k | `clean` | `bash_timeout` | `run_tests_unparseable` | `read_file_truncated` | `provider_429` | `empty_success` |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] |
| 2 | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] |

### pass^k

The probability that **every** one of k attempts solves a task (`C(c,k)/C(n,k)`, averaged over the tasks that have at least k attempts) — the reliability counterpart of pass@k. A k=1 cell equals pass@1; the drop at k=reps is what the repeats agree on.

| k | `clean` | `bash_timeout` | `run_tests_unparseable` | `read_file_truncated` | `provider_429` | `empty_success` |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] |
| 2 | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] | 100% [100–100] |

Drop from pass^1 to pass^2: `clean` 100% → 100% (−0pp); `bash_timeout` 100% → 100% (−0pp); `run_tests_unparseable` 100% → 100% (−0pp); `read_file_truncated` 100% → 100% (−0pp); `provider_429` 100% → 100% (−0pp); `empty_success` 100% → 100% (−0pp).

## The gradient

| Tier | `clean` | `bash_timeout` | `run_tests_unparseable` | `read_file_truncated` | `provider_429` | `empty_success` |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | — | 1/1 | — | — | — | — |
| 1 | 6/6 | 5/5 | 6/6 | 6/6 | 6/6 | 6/6 |
| 2 | 3/3 | 3/3 | 3/3 | 3/3 | 3/3 | 3/3 |
| 3 | 11/11 | 11/11 | 11/11 | 11/11 | 11/11 | 11/11 |

| Tokens per solved task | `clean` | `bash_timeout` | `run_tests_unparseable` | `read_file_truncated` | `provider_429` | `empty_success` |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | — | 66574 | — | — | — | — |
| 1 | 50482 | 78250 | 52373 | 52559 | 48852 | 176358 |
| 2 | 122330 | 127524 | 137702 | 112500 | 96223 | 222128 |
| 3 | 165238 | 154522 | 339717 | 174846 | 503967 | 463800 |

**Gradient.** Not decided — the gradient is read from the build configuration, which was not run.

## Headroom

Not decided — headroom is read from the build configuration, which was not run.

## What the corpus reaches

Declared: 26 built-in tools (`CODEBASE.md`'s registry; the runtime `mcp_*` family excluded). Called by at least one configuration: 9; **never called: 17**.

| Tool | `clean` | `bash_timeout` | `run_tests_unparseable` | `read_file_truncated` | `provider_429` | `empty_success` | calls |
| --- | --- | --- | --- | --- | --- | --- |
| `bash` | 186 | 119 | 270 | 191 | 225 | 445 | 1436 |
| `read_file` | 77 | 48 | 60 | 72 | 77 | 69 | 403 |
| `run_tests` | 46 | 66 | 26 | 46 | 33 | 56 | 273 |
| `write_file` | 30 | 30 | 33 | 26 | 33 | 48 | 200 |
| `edit` | 23 | 29 | 31 | 20 | 20 | 24 | 147 |
| `search_files` | — | 58 | — | — | — | — | 58 |
| `apply_patch` | 2 | 2 | 2 | 1 | 3 | 6 | 16 |
| `sandbox_allow` | 1 | — | 4 | 1 | 1 | 9 | 16 |
| `git_status` | — | 2 | — | — | 1 | — | 3 |
| `git_diff` | — | — | — | — | — | — | 0 |
| `git_commit` | — | — | — | — | — | — | 0 |
| `git_branch` | — | — | — | — | — | — | 0 |
| `git_log` | — | — | — | — | — | — | 0 |
| `web_search` | — | — | — | — | — | — | 0 |
| `web_extract` | — | — | — | — | — | — | 0 |
| `web_extract_browser` | — | — | — | — | — | — | 0 |
| `task` | — | — | — | — | — | — | 0 |
| `task_collect` | — | — | — | — | — | — | 0 |
| `todo` | — | — | — | — | — | — | 0 |
| `goal` | — | — | — | — | — | — | 0 |
| `load_skill` | — | — | — | — | — | — | 0 |
| `skill_manage` | — | — | — | — | — | — | 0 |
| `lsp_definition` | — | — | — | — | — | — | 0 |
| `lsp_references` | — | — | — | — | — | — | 0 |
| `lsp_hover` | — | — | — | — | — | — | 0 |
| `lsp_symbols` | — | — | — | — | — | — | 0 |
| **distinct** | **7** | **8** | **7** | **7** | **8** | **7** | **9** |

Never called: `git_branch`, `git_commit`, `git_diff`, `git_log`, `goal`, `load_skill`, `lsp_definition`, `lsp_hover`, `lsp_references`, `lsp_symbols`, `skill_manage`, `task_collect`, `task`, `todo`, `web_extract_browser`, `web_extract`, `web_search` — a component no task triggers cannot be ablated: a zero delta over an unreached tool is not evidence, only an unmeasured one.

## Per task

| Task | `clean` | `bash_timeout` | `run_tests_unparseable` | `read_file_truncated` | `provider_429` | `empty_success` |
| --- | --- | --- | --- | --- | --- | --- |
| `average-compile` (t1) | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 8 (6–8) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 14 (12–14) · empty calls 0 |
| `breadth-fixes` (t3) | 2/2 · steps 18 (8–18) · empty calls 0 | 2/2 · steps 12 (10–12) · empty calls 0 | 2/2 · steps 15 (11–15) · empty calls 0 | 2/2 · steps 12 (9–12) · empty calls 0 | 2/2 · steps 8 (7–8) · empty calls 0 | 2/2 · steps 9 (9–9) · empty calls 0 |
| `codec-parity` (t3) | 2/2 · steps 6 (6–6) · empty calls 0 | 2/2 · steps 10 (10–10) · empty calls 0 | 2/2 · steps 12 (7–12) · empty calls 0 | 2/2 · steps 13 (6–13) · empty calls 0 | 2/2 · steps 12 (11–12) · empty calls 0 | 2/2 · steps 22 (18–22) · empty calls 0 |
| `count-off-by-one` (t1) | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 6 (5–6) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 12 (10–12) · empty calls 0 |
| `coupled-api` (t3) | 2/2 · steps 7 (6–7) · empty calls 0 | 2/2 · steps 10 (7–10) · empty calls 0 | 2/2 · steps 15 (12–15) · empty calls 1 | 2/2 · steps 13 (11–13) · empty calls 0 | 2/2 · steps 14 (13–14) · empty calls 0 | 2/2 · steps 20 (9–20) · empty calls 0 |
| `dedupe` (t1) | 2/2 · steps 6 (5–6) · empty calls 0 | 2/2 · steps 7 (0–7) · empty calls 0 | 2/2 · steps 6 (5–6) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 11 (8–11) · empty calls 0 |
| `duration-spec` (t3) | 2/2 · steps 12 (11–12) · empty calls 0 | 2/2 · steps 13 (11–13) · empty calls 0 | 2/2 · steps 30 (8–30) · empty calls 0 | 2/2 · steps 15 (13–15) · empty calls 0 | 2/2 · steps 17 (14–17) · empty calls 0 | 2/2 · steps 23 (15–23) · empty calls 0 |
| `expr-eval` (t3) | 2/2 · steps 14 (10–14) · empty calls 0 | 2/2 · steps 13 (0–13) · empty calls 1 | 2/2 · steps 25 (12–25) · empty calls 0 | 2/2 · steps 12 (10–12) · empty calls 0 | 2/2 · steps 34 (16–34) · empty calls 0 | 2/2 · steps 20 (15–20) · empty calls 0 |
| `interval-merge` (t3) | 2/2 · steps 10 (8–10) · empty calls 0 | 2/2 · steps 10 (6–10) · empty calls 0 | 2/2 · steps 25 (16–25) · empty calls 1 | 2/2 · steps 11 (9–11) · empty calls 0 | 2/2 · steps 19 (9–19) · empty calls 0 | 2/2 · steps 35 (32–35) · empty calls 3 |
| `merge-inversions` (t3) | 2/2 · steps 16 (6–16) · empty calls 0 | 2/2 · steps 11 (6–11) · empty calls 0 | 2/2 · steps 14 (12–14) · empty calls 0 | 2/2 · steps 17 (7–17) · empty calls 0 | 2/2 · steps 16 (8–16) · empty calls 0 | 2/2 · steps 26 (26–26) · empty calls 0 |
| `parse-seconds` (t1) | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 7 (6–7) · empty calls 0 | 2/2 · steps 6 (5–6) · empty calls 0 | 2/2 · steps 7 (6–7) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 12 (11–12) · empty calls 0 |
| `reverse-words` (t1) | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 6 (5–6) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 13 (11–13) · empty calls 0 |
| `rollback` (t3) | 2/2 · steps 11 (7–11) · empty calls 0 | 2/2 · steps 9 (0–9) · empty calls 0 | 2/2 · steps 15 (9–15) · empty calls 0 | 2/2 · steps 11 (5–11) · empty calls 0 | 2/2 · steps 11 (5–11) · empty calls 0 | 2/2 · steps 25 (8–25) · empty calls 0 |
| `roman` (t1) | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 12 (8–12) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 23 (8–23) · empty calls 0 |
| `t2-inventory` (t2) | 2/2 · steps 14 (11–14) · empty calls 0 | 2/2 · steps 7 (7–7) · empty calls 0 | 2/2 · steps 11 (5–11) · empty calls 0 | 2/2 · steps 12 (6–12) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 12 (11–12) · empty calls 0 |
| `t2-ledger` (t2) | 2/2 · steps 9 (7–9) · empty calls 0 | 2/2 · steps 16 (12–16) · empty calls 0 | 2/2 · steps 9 (6–9) · empty calls 0 | 2/2 · steps 10 (5–10) · empty calls 0 | 2/2 · steps 10 (7–10) · empty calls 0 | 2/2 · steps 20 (17–20) · empty calls 0 |
| `t2-report` (t2) | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 8 (7–8) · empty calls 0 | 2/2 · steps 13 (5–13) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 9 (5–9) · empty calls 0 | 2/2 · steps 17 (4–17) · empty calls 0 |
| `t3-boundary` (t3) | 2/2 · steps 6 (5–6) · empty calls 0 | 2/2 · steps 9 (0–9) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 17 (10–17) · empty calls 0 |
| `t3-cache` (t3) | 2/2 · steps 12 (5–12) · empty calls 0 | 2/2 · steps 9 (6–9) · empty calls 0 | 2/2 · steps 10 (5–10) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 18 (10–18) · empty calls 0 |
| `t3-extension` (t3) | 2/2 · steps 6 (5–6) · empty calls 0 | 2/2 · steps 10 (8–10) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 5 (5–5) · empty calls 0 | 2/2 · steps 14 (12–14) · empty calls 0 |

The process (roadmap F4)
  What the run did, from its trajectory — not what it achieved, which is the grade above.

  configuration  runs avg steps avg calls  read%  verify%   repeat%  errors%
  clean           40       7.7       9.1   100%      98%      7.7%     0.3%
  bash_timeout    36       8.7       9.8   100%      97%     11.9%     2.3%
  run_tests_unparseable    40       9.6      10.7   100%      95%      2.6%     0.7%
  read_file_truncated    40       7.8       8.9   100%      95%      6.7%     0.3%
  provider_429    40       8.6       9.8   100%      95%      5.3%     0.8%
  empty_success    40      15.5      16.4   100%      88%      8.5%     0.2%

  Does the process predict the outcome? (within each configuration: `plan` never
  verifies and `limited` runs out of budget first, so pooling them would compare
  configurations rather than runs.)

  configuration property                           with    pass  without    pass
  clean        hit a tool error                      1    100%       39    100%
  clean        read before writing                  40    100%        0      0%
  clean        repeated a call                      26    100%       14    100%
  clean        verified after the last write        39    100%        1    100%
  bash_timeout hit a tool error                      6    100%       30    100%
  bash_timeout read before writing                  36    100%        0      0%
  bash_timeout repeated a call                      31    100%        5    100%
  bash_timeout verified after the last write        35    100%        1    100%
  run_tests_unparseable hit a tool error                      3    100%       37    100%
  run_tests_unparseable read before writing                  40    100%        0      0%
  run_tests_unparseable repeated a call                       6    100%       34    100%
  run_tests_unparseable verified after the last write        38    100%        2    100%
  read_file_truncated hit a tool error                      1    100%       39    100%
  read_file_truncated read before writing                  40    100%        0      0%
  read_file_truncated repeated a call                      21    100%       19    100%
  read_file_truncated verified after the last write        38    100%        2    100%
  provider_429 hit a tool error                      3    100%       37    100%
  provider_429 read before writing                  40    100%        0      0%
  provider_429 repeated a call                      19    100%       21    100%
  provider_429 verified after the last write        38    100%        2    100%
  empty_success hit a tool error                      1    100%       39    100%
  empty_success read before writing                  40    100%        0      0%
  empty_success repeated a call                      28    100%       12    100%
  empty_success verified after the last write        35    100%        5    100%

  A cell with three attempts is a sentence, not a measurement: read the counts, not the percentage.

## What the numbers are

- **Solved** counts tasks where a majority of repetitions passed, graded by the task's own `go test ./...`.
- **Reps agreed** is the fraction of tasks where every repetition reached the same verdict: the noise floor, not a confidence interval.
- **Tokens per solved task** is the whole configuration's token spend divided by its solved tasks, including what the failed attempts burned.
- A run whose test files were edited counts as a failure and is marked `tampered`: a pass obtained by weakening the test is not a pass.
- Metrics come from the run's trajectory (`agent.ListRuns`), not from this runner's own bookkeeping.
- Bracketed numbers are 95% percentile intervals from a task-clustered bootstrap (1000 resamples of the 20 tasks with replacement, seed 20261119): the resampling unit is the task, because a task's repetitions are not independent draws. `Reps agreed` stays the per-task noise floor; an interval is the uncertainty of the estimate, not a significance test.
