# The evaluation signal, measured

Generated 2026-11-17T13:46:38Z. `TINYCODE_EVAL=1 go run ./eval/runner`

108 runs, 2 repetitions per (configuration x task).

Knobs: `-limited-budget 10000`, `-timeout 180s`, step budgets `build` 50, `limited` 50, `plan` 20.

Models: deepseek-flash


Sampling: sampling not recorded.

| Configuration | Solved | Pass rate | Reps agreed | Steps (median, range) | Median tokens | Tokens per solved task | Killed | Stops | Empty calls | Model |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `build` | 17/18 | 97% [92–100] | 94% | 6 (5–27) | 33039 | 150290 | 0 | final 35, error 1 (reason not recorded 1) | empty not recorded | deepseek-flash |
| `limited` | 10/18 | 61% [42–83] | 89% | 3 (3–3) | 14019 | 50547 | 0 | budget 36 | empty not recorded | deepseek-flash |
| `plan` | 0/18 | 0% [0–0] | 100% | 4 (2–8) | 14309 | 0 | 0 | final 32, error 4 (reason not recorded 4) | empty not recorded | deepseek-flash |

## Solved with a non-final stop

22 attempt(s) passed the grade while ending non-final. `stop` says how the run ended, not whether the work was done; a report grouped by `stop` alone would count these as failures. `limited`/`budget` is the documented expected case: the work landed before the budget cut the run.

By stop and reason: budget 22.

| Configuration | Task | Rep | Stop | Reason |
| --- | --- | --- | --- | --- |
| `limited` | `average-compile` | 0 | budget | — |
| `limited` | `average-compile` | 1 | budget | — |
| `limited` | `count-off-by-one` | 0 | budget | — |
| `limited` | `count-off-by-one` | 1 | budget | — |
| `limited` | `dedupe` | 0 | budget | — |
| `limited` | `dedupe` | 1 | budget | — |
| `limited` | `merge-inversions` | 0 | budget | — |
| `limited` | `merge-inversions` | 1 | budget | — |
| `limited` | `parse-seconds` | 0 | budget | — |
| `limited` | `parse-seconds` | 1 | budget | — |
| `limited` | `reverse-words` | 0 | budget | — |
| `limited` | `reverse-words` | 1 | budget | — |
| `limited` | `roman` | 0 | budget | — |
| `limited` | `roman` | 1 | budget | — |
| `limited` | `t2-inventory` | 0 | budget | — |
| `limited` | `t2-report` | 0 | budget | — |
| `limited` | `t2-report` | 1 | budget | — |
| `limited` | `t3-boundary` | 0 | budget | — |
| `limited` | `t3-boundary` | 1 | budget | — |
| `limited` | `t3-cache` | 0 | budget | — |
| `limited` | `t3-extension` | 0 | budget | — |
| `limited` | `t3-extension` | 1 | budget | — |

**Verdict.** The signal moves — build 17/18, limited 10/18, plan 0/18. An evaluation framework has something to measure; whether it should be built is a separate argument, and the task set's own gradient is what it turns on.

## Regression against the baseline

Rule: a task is regressed when the baseline solved it in every attempt and this run solved it in none; improved is the mirror; every other case is inconclusive.

No regressions and no improvements the rule can decide.

Unchanged: 35 task(s) decided; inconclusive: 19 (a partial pass on one side).

## A/B comparison

Rule: a variant is better when it solves strictly more tasks and solves every task the other solved; any other difference is inconclusive. Solve status is by majority of repetitions, the same unit the tables above count; a task solved by exactly one side is listed, so a winner on count alone cannot hide a lost task.

- **build vs limited** — winner: **build**. build solves 7 task(s) limited does not, and keeps every task limited solves
- **build vs plan** — winner: **build**. build solves 17 task(s) plan does not, and keeps every task plan solves
- **limited vs plan** — winner: **limited**. limited solves 10 task(s) plan does not, and keeps every task plan solves

## Failure classes

Each attempt's outcome class (roadmap F5). `stop` says how the run ended and the grade says whether the work was done; the class is the outcome and separates a wrong fix from a harness error. Every class is printed, zero included: a class no attempt produced is a fact about the corpus, not an absence.

| Class | `build` | `limited` | `plan` |
| --- | --- | --- | --- |
| `solved` | 35 | 22 | 0 |
| `wrong_fix` | 0 | 0 | 32 |
| `error_stop` | 1 | 0 | 4 |
| `step_limit` | 0 | 0 | 0 |
| `timeout` | 0 | 0 | 0 |
| `budget` | 0 | 14 | 0 |
| `protocol` | 0 | 0 | 0 |
| `refused` | 0 | 0 | 0 |
| `tampered` | 0 | 0 | 0 |

## Solve versus cost

A configuration is on the frontier when no other solves at least as many tasks for the same or fewer tokens. A point off the frontier is dominated by the one named beside it — the reading a reader had to do out of two tables before.

| Configuration | Model | Solved | Total tokens | Tokens per solved task | Frontier |
| --- | --- | --- | --- | --- | --- |
| `build` | deepseek-flash | 17/18 | 2554940 | 150290 | **yes** |
| `limited` | deepseek-flash | 10/18 | 505477 | 50547 | **yes** |
| `plan` | deepseek-flash | 0/18 | 606961 | 0 | no — dominated by `limited` |

## pass@k

The probability that at least one of k attempts solves a task, averaged over the tasks that have at least k attempts (the unbiased estimator, `1 - C(n-c,k)/C(n,k)`, where `n` is a task's attempts and `c` its passes). It is **not** a per-attempt success rate: with fewer than k attempts a task says nothing about that row and is left out. A killed attempt counts in `n` and not in `c`.

| k | `build` | `limited` | `plan` |
| --- | --- | --- | --- |
| 1 | 97% [92–100] | 61% [42–83] | 0% [0–0] |
| 2 | 100% [100–100] | 67% [44–89] | 0% [0–0] |

### pass^k

The probability that **every** one of k attempts solves a task (`C(c,k)/C(n,k)`, averaged over the tasks that have at least k attempts) — the reliability counterpart of pass@k. A k=1 cell equals pass@1; the drop at k=reps is what the repeats agree on.

| k | `build` | `limited` | `plan` |
| --- | --- | --- | --- |
| 1 | 97% [92–100] | 61% [42–83] | 0% [0–0] |
| 2 | 94% [83–100] | 56% [33–78] | 0% [0–0] |

Drop from pass^1 to pass^2: `build` 97% → 94% (−3pp); `limited` 61% → 56% (−6pp); `plan` 0% → 0% (−0pp).

## The gradient

| Tier | `build` | `limited` | `plan` |
| --- | --- | --- | --- |
| 1 | 6/6 | 6/6 | 0/6 |
| 2 | 3/3 | 1/3 | 0/3 |
| 3 | 8/9 | 3/9 | 0/9 |

| Tokens per solved task | `build` | `limited` | `plan` |
| --- | --- | --- | --- |
| 1 | 54996 | 27248 | — |
| 2 | 75220 | 86624 | — |
| 3 | 354777 | 86458 | — |

**Gradient.** The set is harder at the top than at the bottom — tier 1 6/6 (100%), tier 3 8/9 (89%). A change can now be measured against a difficulty axis instead of a flat pass rate.

## Headroom

1 of 18 tasks defeated the default configuration and 17 were still solved: expr-eval.

## Difficulty, measured

| Task | Declared tier | Measured band | Median tokens | Median steps | Solved |
| --- | --- | --- | --- | --- | --- |
| `merge-inversions` | 3 | expensive | 326233 | 27 | 2/2 |
| `rollback` | 3 | expensive | 305832 | 24 | 2/2 |
| `duration-spec` | 3 | expensive | 292605 | 24 | 2/2 |
| `coupled-api` | 3 | expensive | 191642 | 21 | 2/2 |
| `expr-eval` | 3 | expensive | 111519 | 13 | 1/2 |
| `t3-boundary` | 3 | expensive | 67493 | 11 | 2/2 |
| `breadth-fixes` | 3 | middle | 47675 | 7 | 2/2 |
| `t3-cache` | 3 | middle | 46490 | 7 | 2/2 |
| `t2-inventory` | 2 | middle | 46017 | 8 | 2/2 |
| `t2-ledger` | 2 | middle | 41257 | 7 | 2/2 |
| `parse-seconds` | 1 | middle | 36819 | 7 | 2/2 |
| `count-off-by-one` | 1 | middle | 33039 | 7 | 2/2 |
| `t3-extension` | 3 | cheap | 29620 | 6 | 2/2 |
| `t2-report` | 2 | cheap | 25556 | 5 | 2/2 |
| `roman` | 1 | cheap | 24137 | 5 | 2/2 |
| `dedupe` | 1 | cheap | 23898 | 5 | 2/2 |
| `average-compile` | 1 | cheap | 23611 | 5 | 2/2 |
| `reverse-words` | 1 | cheap | 23486 | 5 | 2/2 |

The bands are thirds of this table's own token order, so they describe this run and not a label. A task whose measured band differs from its declared tier is a task whose label was a guess.

## What the corpus reaches

Declared: 26 built-in tools (`CODEBASE.md`'s registry; the runtime `mcp_*` family excluded). Called by at least one configuration: 10; **never called: 16**.

| Tool | `build` | `limited` | `plan` | calls |
| --- | --- | --- | --- |
| `bash` | 242 | 100 | — | 342 |
| `read_file` | 33 | 38 | 63 | 134 |
| `search_files` | — | — | 134 | 134 |
| `write_file` | 29 | 13 | — | 42 |
| `run_tests` | 28 | 11 | — | 39 |
| `git_status` | — | — | 33 | 33 |
| `edit` | 16 | 8 | — | 24 |
| `sandbox_allow` | 8 | — | — | 8 |
| `git_log` | — | — | 2 | 2 |
| `lsp_symbols` | — | — | 1 | 1 |
| `apply_patch` | — | — | — | 0 |
| `git_diff` | — | — | — | 0 |
| `git_commit` | — | — | — | 0 |
| `git_branch` | — | — | — | 0 |
| `web_search` | — | — | — | 0 |
| `web_extract` | — | — | — | 0 |
| `web_extract_browser` | — | — | — | 0 |
| `task` | — | — | — | 0 |
| `task_collect` | — | — | — | 0 |
| `todo` | — | — | — | 0 |
| `goal` | — | — | — | 0 |
| `load_skill` | — | — | — | 0 |
| `skill_manage` | — | — | — | 0 |
| `lsp_definition` | — | — | — | 0 |
| `lsp_references` | — | — | — | 0 |
| `lsp_hover` | — | — | — | 0 |
| **distinct** | **6** | **5** | **5** | **10** |

Never called: `apply_patch`, `git_branch`, `git_commit`, `git_diff`, `goal`, `load_skill`, `lsp_definition`, `lsp_hover`, `lsp_references`, `skill_manage`, `task_collect`, `task`, `todo`, `web_extract_browser`, `web_extract`, `web_search` — a component no task triggers cannot be ablated: a zero delta over an unreached tool is not evidence, only an unmeasured one.

## Per task

| Task | `build` | `limited` | `plan` |
| --- | --- | --- | --- |
| `average-compile` (t1) | 2/2 · steps 5 (5–5) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 4 (3–4) · empty calls empty not recorded |
| `breadth-fixes` (t3) | 2/2 · steps 7 (7–7) · empty calls empty not recorded | 0/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 7 (6–7) · empty calls empty not recorded |
| `count-off-by-one` (t1) | 2/2 · steps 7 (5–7) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 3 (3–3) · empty calls empty not recorded |
| `coupled-api` (t3) | 2/2 · steps 21 (9–21) · empty calls empty not recorded | 0/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 6 (5–6) · empty calls empty not recorded |
| `dedupe` (t1) | 2/2 · steps 5 (5–5) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 5 (3–5) · empty calls empty not recorded |
| `duration-spec` (t3) | 2/2 · steps 24 (11–24) · empty calls empty not recorded | 0/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 8 (5–8) · empty calls empty not recorded |
| `expr-eval` (t3) | 1/2 · steps 13 (5–13) · empty calls empty not recorded | 0/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 7 (4–7) · empty calls empty not recorded |
| `merge-inversions` (t3) | 2/2 · steps 27 (12–27) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 4 (4–4) · empty calls empty not recorded |
| `parse-seconds` (t1) | 2/2 · steps 7 (6–7) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 5 (2–5) · empty calls empty not recorded |
| `reverse-words` (t1) | 2/2 · steps 5 (5–5) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 4 (4–4) · empty calls empty not recorded |
| `rollback` (t3) | 2/2 · steps 24 (20–24) · empty calls empty not recorded | 0/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 5 (4–5) · empty calls empty not recorded |
| `roman` (t1) | 2/2 · steps 5 (5–5) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 4 (3–4) · empty calls empty not recorded |
| `t2-inventory` (t2) | 2/2 · steps 8 (5–8) · empty calls empty not recorded | 1/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 6 (4–6) · empty calls empty not recorded |
| `t2-ledger` (t2) | 2/2 · steps 7 (6–7) · empty calls empty not recorded | 0/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 6 (5–6) · empty calls empty not recorded |
| `t2-report` (t2) | 2/2 · steps 5 (5–5) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 4 (3–4) · empty calls empty not recorded |
| `t3-boundary` (t3) | 2/2 · steps 11 (5–11) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 4 (3–4) · empty calls empty not recorded |
| `t3-cache` (t3) | 2/2 · steps 7 (5–7) · empty calls empty not recorded | 1/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 5 (4–5) · empty calls empty not recorded |
| `t3-extension` (t3) | 2/2 · steps 6 (5–6) · empty calls empty not recorded | 2/2 · steps 3 (3–3) · empty calls empty not recorded | 0/2 · steps 4 (2–4) · empty calls empty not recorded |

The process (roadmap F4)
  What the run did, from its trajectory — not what it achieved, which is the grade above.

  configuration  runs avg steps avg calls  read%  verify%   repeat%  errors%
  build           36       8.9       9.9   100%      89%      3.4%     0.3%
  limited         36       3.0       4.7   100%       0%      0.0%     0.0%
  plan            36       4.4       6.5   100%       0%      0.0%    24.0%

  Does the process predict the outcome? (within each configuration: `plan` never
  verifies and `limited` runs out of budget first, so pooling them would compare
  configurations rather than runs.)

  configuration property                           with    pass  without    pass
  build        hit a tool error                      1    100%       35     97%
  build        read before writing                  36     97%        0      0%
  build        repeated a call                      12    100%       24     96%
  build        verified after the last write        32    100%        4     75%
  limited      hit a tool error                      0      0%       36     61%
  limited      read before writing                  36     61%        0      0%
  limited      repeated a call                       0      0%       36     61%
  limited      verified after the last write         0      0%       36     61%
  plan         hit a tool error                     33      0%        3      0%
  plan         read before writing                  36      0%        0      0%
  plan         repeated a call                       0      0%       36      0%
  plan         verified after the last write         0      0%       36      0%

  A cell with three attempts is a sentence, not a measurement: read the counts, not the percentage.

## What the numbers are

- **Solved** counts tasks where a majority of repetitions passed, graded by the task's own `go test ./...`.
- **Reps agreed** is the fraction of tasks where every repetition reached the same verdict: the noise floor, not a confidence interval.
- **Tokens per solved task** is the whole configuration's token spend divided by its solved tasks, including what the failed attempts burned.
- A run whose test files were edited counts as a failure and is marked `tampered`: a pass obtained by weakening the test is not a pass.
- Metrics come from the run's trajectory (`agent.ListRuns`), not from this runner's own bookkeeping.
- Bracketed numbers are 95% percentile intervals from a task-clustered bootstrap (1000 resamples of the 18 tasks with replacement, seed 20261119): the resampling unit is the task, because a task's repetitions are not independent draws. `Reps agreed` stays the per-task noise floor; an interval is the uncertainty of the estimate, not a significance test.
