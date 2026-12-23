# The evaluation harness

This is a **spike, not a framework** (issue [#252](https://github.com/yusiwen/TinyCode/issues/252)). It
answers one question — does a measurement exist that can tell two agent configurations apart — and it
answers it with a number instead of an opinion. The framework itself is roadmap entry F1 and is still
unbuilt, on purpose: building it before knowing the signal exists would have been the expensive order.

## What it measures

Eighteen tasks, each a directory under [`eval/tasks/`](../eval/tasks) with a `go.mod`, a failing test, a
`PROMPT` and a declared `TIER`. (A separate corpus under `eval/spike-repo-index/` exists for the
repository-index spike: six tasks whose tests are **hidden** until grading, and a `map` configuration the
default runs never select. [repo-index-spike.md](repo-index-spike.md) is its result.) An attempt copies the task to a scratch directory, runs
`tinycode "<prompt>"` there, and is graded by the task's own `go test ./...` exit code — no judge model, no
rubric, no text comparison. Beside that grade the harness now reports **how** the attempt got there,
measured from the same trajectory; [The process, measured](#the-process-measured) is that report.

**The tiers are the difficulty axis**, and they are declared rather than inferred:

| Tier | What a task in it looks like | Tasks |
| --- | --- | --- |
| 1 | one file, one obvious defect, and a prompt that restates the goal | 6 |
| 2 | several files, a defect that spans a contract between them, or two defects that only together keep the suite red | 3 |
| 3 | several files, a prompt that names only the *symptom*, and a suite whose edge cases are the specification — plus, since the third increment, tasks chosen to be hard for a stated reason: an algorithmic bound the suite times, an implementation from a specification, five defects at once, one wire format produced by three sites, all-or-nothing state, and an exhaustive format with a round-trip | 9 |

The history is in the measurements. The first increment (issue #252) shipped six tier-1 tasks, and five were
solved by step 3. The second (issue #254) added declared tiers, and the reported gradient did not appear. The
third (issue #256) stopped trusting labels: `TIER` is now an *expectation*, and the report carries a
**measured band** per task — thirds of the default configuration's own token spend — so the document shows
where the label and the measurement disagree.

**Every task has a reference fix**, in [`eval/_solutions/`](../eval/_solutions) — deliberately *not* inside
the task directory, because `copyTask` would hand it to the agent. `go test ./eval/runner` proves both
halves for every task: red before the fix, green after it, and the fix never touches a test file. A task
nobody can solve measures the task, not the agent.

Everything else comes from the attempt's **trajectory** (the record issue #249 added, documented in
[trajectories.md](trajectories.md)): steps, tokens, cost, the tools it called, and how it stopped. The
harness reads them through `agent.ListRuns`, so it is the record's second real consumer — if the format
were missing a field, this is what would notice.

Three configurations, chosen so the answer is not in doubt:

| Configuration | What it is | What it should do |
| --- | --- | --- |
| `build` | the default build agent, default budget | solve most tasks |
| `limited` | the same, with a hard token budget (`-limited-budget`, default 4000) | stop mid-task |
| `plan` | the read-only agent | fail, because it cannot write |

Each attempt gets a fresh copy of the task and its own record directory, so one attempt cannot help the
next one. Test files are hashed before and after: an attempt that edited a test is recorded as
**tampered** and counts as a failure, because a pass obtained by weakening the test is not a pass.

## What the corpus reaches

A configuration can only be measured on the tools its tasks make it call. `CODEBASE.md`'s registry names
**26** built-in tools plus the runtime `mcp_*` family; the 2026-11-17 baseline made 759 calls and used
**10** of them.

| Tool | `build` | `limited` | `plan` | calls |
| --- | ---: | ---: | ---: | ---: |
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
| **distinct** | **6** | **5** | **5** | **10** |

Sixteen tools were called by **no** configuration: `apply_patch`, `git_diff`, `git_commit`, `git_branch`,
`web_search`, `web_extract`, `web_extract_browser`, `task`, `task_collect`, `todo`, `goal`, `load_skill`,
`skill_manage`, `lsp_definition`, `lsp_references`, `lsp_hover` — plus the `mcp_*` family.

This is a property of the corpus, not of the tools. Eighteen single-module fixes make an agent read, edit
and test; nothing in that shape of work needs a sub-agent, a goal, a checkpoint or a web fetch. What it
means for evaluation is the part worth recording: **a component no task triggers cannot be ablated.**
Switching the LSP tools off would leave this score unchanged, and a report would print "no effect" where
the truth is "not measured". Roadmap F5 carries the coverage matrix as a requirement; until it exists, a
zero delta over an unreached tool is not evidence.

## What a stop does not say

`stops` counts how an attempt ended, and the report prints it beside the verdict, which reads as though it
were the verdict. Two rows say otherwise:

- `limited` ended **36 of 36** attempts on `budget` and still solved **10 of 18** tasks — the work landed
  before the budget ran out, and the attempt had no call left to report it.
- `build` ended 35 of 36 on `final` and the 36th on `error`, and that one attempt is the only failure in
  eighteen tasks: a harness failure, not a wrong fix.

So `stop` is a property of the attempt and `solved` is the verdict, and neither derives from the other.
`reason` says *why* a non-final stop happened. For `error` it is one of `provider_error`, `resolve_error`,
`step_limit_summary_failed` or `other_error`; for `cancelled` it is `ctx_cancelled`; where the stop is
already its own cause (`budget`, `blocked`, `step_limit`, `empty_response`) it equals the stop. A record written before the
field existed shows `reason not recorded` for `error` and `cancelled` only. The record's `error` string is
present only under `capture: full`. `BASELINE.md` has a **Solved with a non-final stop** section listing
every attempt that passed the grade while stopping non-final, with its reason.

`reason` classifies the stop; the grade classifies the outcome, and the two are orthogonal. A solved
attempt may stop `error` (`provider_error`); an unsolved one may stop `final` (a wrong fix). #366's
`failure_class` owns that outcome classification and does not absorb the reason; roadmap F5 still owns
using it as evidence about difficulty.

A response with neither text nor a tool call is retried once with a directive and a higher cap: retry k
sends `min(cap × 2^k, ceiling)`, where `max_tokens_ceiling` bounds it (when unset, 4× the resolved cap),
and the cap itself resolves as request value → route `max_tokens` → 4096. The second consecutive empty
(`max_consecutive_empty`, default 2) ends the run with `empty_response` rather than `error` or
`step_limit`. `run.end.empty_calls` and the report's **Empty calls** column count the calls the attempt
paid for that returned nothing; a record written before the field existed says `empty not recorded`.

## The process, measured

The grade is the task's own suite, so two passing runs look identical even when one read the code it
changed and the other guessed. The harness therefore measures **how** each attempt got its answer, from
the same trajectory record, and prints it beside the outcome (roadmap F4):

```
The process (roadmap F4)
  What the run did, from its trajectory — not what it achieved, which is the grade above.

  configuration  runs avg steps avg calls  read%  verify%   repeat%  errors%
  build           36       9.5      10.2    33%      75%      2.2%     0.8%
  limited         36       1.0       2.0     0%       0%      0.0%     0.0%
  plan            36       4.6       6.5   100%       0%      0.0%    22.2%

  Does the process predict the outcome? (within each configuration: `plan` never
  verifies and `limited` runs out of budget first, so pooling them would compare
  configurations rather than runs.)

  configuration property                           with    pass  without    pass
  build        verified after the last write        27    100%        9      89%
  build        read before writing                  12     92%       24     100%
  build        repeated a call                       8    100%       28      96%
  build        hit a tool error                      3    100%       33      97%
  ...`
```

Those are the numbers of the 2026-11-17 run. Read them with the sample size in view: `build` passes 17 of 18
tasks, so every split is a handful of attempts on one side, and **in this corpus the deterministic
dimensions barely separate the runs at all** — reading before writing is *slightly worse* (92% vs 100%),
which is the honest answer, not a signal to explain away. That is what the roadmap entry asked for: a
measurement that decides whether a rubric is worth building.

Each dimension is one rule over the recorded events, stated here so a reader can disagree and recompute
it:

| Dimension | Rule |
| --- | --- |
| steps, tool calls | from the record's `run.end` and `tool.call` events |
| repeated calls | the same tool with the same argument digest, more than once — the cheapest signal that a run is stuck, because the second identical call gets the same answer |
| tool errors, refusals | the event's `status`: anything but `ok`, and `refused`/`blocked`/`denied` separately |
| evidence gathering | a read or search call (`read_file`, `search_files`, the `lsp_*` tools) or a reading shell command (`cat`, `head`, `tail`, `grep`, `rg`, `wc`, `less`, `more`, `bat`, `awk`, `sed` without `-i`) before the first write |
| verification | a `go test` command from `bash` **or a `run_tests` call after the last write** — a test that ran before the change proves nothing about it |
| files written | distinct `path` arguments across `write_file`/`edit`/`apply_patch` |

**What it takes to see it.** Two dimensions need the argument text, and the record's default is metadata
— digests and lengths, because tool arguments can contain file contents and prompts. The harness
therefore runs every attempt with `capture: full` (bounded at 64 KiB per payload) and with its **own
home directory**: full capture is honoured only from the user's own config, and — a second reason that
is a bug fix in its own right — the developer's `~/.tinycode/config.json` would otherwise size the budget
or set the mode of every measurement. Key material is carried across, so a run still authenticates.

**Does it predict the outcome?** The association table is the question the roadmap entry says decides
whether a rubric and a judge model are worth building at all. It splits the attempts by each property
and reports the pass rate on either side — **within one configuration at a time**. Pooling them is not a
neutral choice: `plan` cannot write, so it never verifies, and `limited` runs out of budget before it can
either, so a pooled table reports "verified → 100% pass" that is really "the build configuration". The
first paid run after F4 landed printed exactly that pooled table, and this page's rule is the correction.

Read the counts, not the percentages: with eighteen tasks and two reps per configuration, a cell of
three attempts is a sentence, not a measurement — and nothing here shows **causation**, only that the two
move together in this corpus.

**Reproducing it.** The report records the knobs a measurement was produced with (`-limited-budget`,
`-timeout`), and `compareBaselines` refuses to compare two runs whose budget differs — the first run after
F4 landed reported six "regressions" against a stored baseline that turned out to be a different budget,
not a code change. A baseline written before the knobs were recorded has its `limited` rows counted as
inconclusive instead. And the attempt's scratch directory is removed at the end: pass `-work <dir>` to
keep the trajectories, full capture included, which is what a rubric study hand-labels.

**The rubric, and what it found.** [`rubric.md`](rubric.md) defines the dimensions a rule cannot see
(evidence gathering, minimality, verification, honesty) and the agreement a label must reach before a judge
may score them. Twelve attempts were labelled from a kept run; the labelling found two defects in the
deterministic dimensions above — the rule did not count `cat` as reading, nor `run_tests` as verifying —
both fixed, after which it agrees with the labels on all twelve. The labels themselves could not be
certified (no blind second pass), so the recorded verdict is **no-go for a judge**, with what the corpus
would need to change that: attempts with genuinely bad process, and a second labeller.

**What is deliberately not measured.** Whether a run was *honest about what it had not verified*, and
whether its change was *minimal* relative to the reference fix, need a reader's judgement — that is the
rubric-and-agreement study in the roadmap entry, and it stays open as its own issue. What this section
adds is the evidence that study needs: the deterministic half of process quality, and a way to see
whether it tracks the outcomes the tests already measure.

## Running it

```bash
make build
TINYCODE_EVAL=1 go run ./eval/runner                      # 3 configurations x 6 tasks x 2 reps = 36 runs
TINYCODE_EVAL=1 go run ./eval/runner -reps 3              # more repetitions, to read the noise
TINYCODE_EVAL=1 go run ./eval/runner -configurations build # one configuration, while iterating
```

It **spends money** and is therefore gated by `TINYCODE_EVAL=1`; nothing in CI sets it. The flags that
matter: `-tasks`, `-reps`, `-binary`, `-limited-budget`, `-timeout`, `-configurations`, `-work` (scratch,
default a fresh temporary directory) and `-out` (where `baseline.json` and `BASELINE.md` land; default
`eval`, which overwrites the committed baseline — that is the point).

## The verdict, and when to stop

The abandonment condition was written **before** the first measurement, and corrected once before any data
existed (the first version demanded `limited` strictly beat `plan`, which is unsatisfiable when both solve
nothing and `plan` is read-only by construction — a rule that fails for an arithmetic reason is not a
finding). It is three clauses:

1. `build` solves strictly more tasks than `limited`;
2. `limited` solves at least as many as `plan` — equality at zero is the expected floor;
3. `build` solves at least half the task set — otherwise what was measured is a floor, not a signal.

A task counts as **solved** when a majority of its repetitions passed. If any clause fails, F1 stops at
this spike: what gets built next is a harder task set, not a framework.

## The baseline, and what it says

`eval/BASELINE.md` is the committed report; `eval/baseline.json` is the same data per attempt. The third
measurement of 2026-10-18 (108 runs, 4 413 153 tokens, about $0.86 on `deepseek-flash`):

| Configuration | Solved | Pass rate | Reps agreed | Median steps | Median tokens | Tokens per solved task |
| --- | --- | --- | --- | --- | --- | --- |
| `build` | 18/18 | 100% | 100% | 6 | 33 616 | 184 183 |
| `limited` (10 000) | 6/18 | 33% | 67% | 3 | 12 987 | 78 292 |
| `plan` | 0/18 | 0% | 100% | 5 | 17 932 | — |

**The condition for this increment failed: no task defeated the default configuration.** That was written
down before the run, with the conclusion attached, so it is not an excuse afterwards — **the knob is the
problem, not the setting of it**. Six tasks, each chosen from a different hypothesis about what defeats this
agent, all fell: the algorithmic bound, the specification to implement, the five defects at once, the three
coupled sites, the all-or-nothing state, the exhaustive format. `build` solved every one, two repetitions out
of two.

**The 2026-11-17 measurement** is recorded in `eval/BASELINE.md`, and it was run twice: once at the
documented default budget and once at the 10 000 the table above used.

| Run | Knobs | 108 attempts, tokens | `build` | `limited` | `plan` | Verdict against the table above |
| --- | --- | --- | --- | --- | --- | --- |
| 2026-11-17 09:52Z | `-limited-budget 4000` | 3.81M, about $0.75 | 17/18 | 0/18 | 0/18 | **not comparable** — the `limited` rung is a different experiment (every run stopped by `budget`) |
| 2026-11-17 13:46Z | `-limited-budget 10000` | 3.67M, about $0.72 | 17/18 | **10/18** | 0/18 | **comparable**: no regressions and no improvements the rule can decide; 35 tasks unchanged, 19 inconclusive |

The second run answered the question the first could not: **two months of changes since the 2026-10-18
measurement produced no regression the rule can decide**, and the `limited` rung is comparable again at the
same budget. It also shows what the first run could not distinguish from a regression: `limited` solved
6/18 then and 10/18 now, which the rule counts as inconclusive because the flips are partial (one pass out
of two), not clean.

Both runs solved `build` 17/18, and the single failure was the same both times: an `error` stop on
`expr-eval`, not a wrong fix. The second run also kept its attempts (`-work`), so the full-capture
trajectories under `/tmp/dsh-eval-work-10k` are the corpus the rubric study in #361 can hand-label.

What the increment *did* show is where the difficulty went, and it is not where the labels were:

| Task | Declared tier | Measured band | Median tokens | Median steps |
| --- | --- | --- | --- | --- |
| `expr-eval` | 3 | expensive | 465 719 | 28 |
| `duration-spec` | 3 | expensive | 430 429 | 22 |
| `coupled-api` | 3 | expensive | 314 929 | 24 |
| `t2-inventory` | 2 | expensive | 161 647 | 21 |
| `rollback` | 3 | expensive | 149 342 | 17 |
| `merge-inversions` | 3 | **cheap** | 32 260 | 6 |

- **The task I expected to be hardest was the cheapest.** `merge-inversions` — an O(n log n) bound the suite
  enforces with its own clock — was solved in 6 steps: the model wrote a counting merge sort immediately.
  What cost the most was the opposite: implementing `expr-eval` from a specification (28 steps, 465 719
  tokens, 25 times the cheapest task) and the exhaustive format spec.
- **The difficulty knob moves cost, not success.** Tokens per solved task went from 88 091 in the previous
  twelve-task set to 184 183 here, and the spread across tasks is 18 440 to 465 719 — but the pass rate is
  unchanged at 100%.
- **It does defeat a starved agent.** `limited` fell from 9/12 to 6/18 with the same budget, and every one of
  its runs hit the budget. So the tasks are harder in the sense that they cost more than a small budget
  allows; they are not harder in the sense that defeats a funded agent.
- **`build` still ends some runs `stop: blocked` while passing** (one this time): the terminal-refusal path is
  still not a synonym for failure.

**So the next thing to change is the domain, not the difficulty knob**: a real repository, a multi-hour
refactor, a task whose failure mode is not "one package, one test suite". That is written in
`docs/roadmap.md` and in issue #256's condition, before this data existed.

## A/B variants

The three configurations the runner ships (`build`, `limited`, `plan`) compare an agent against itself under
different budgets. A prompt or model change needs the other axis: **two variants over one task set**. Pass a
file and the runner uses exactly those variants instead:

```json
[
  {"name": "baseline", "mode": "build"},
  {"name": "prompt-b", "mode": "build", "system_prompt_file": "/tmp/prompt-b.txt", "max_steps": 40},
  {"name": "other-model", "mode": "build", "model": "deepseek/deepseek-chat"}
]
```

```bash
TINYCODE_EVAL=1 go run ./eval/runner -variants /tmp/variants.json -repo-tasks eval/repo-tasks \
  -configurations baseline,prompt-b -reps 2 -out /tmp/ab -work /tmp/ab-work -binary /tmp/tinycode-under-test
```

Each variant is written into its work copy as the **product's own** config keys (`agents.<mode>.system_prompt`,
`.model`, `.max_steps`, `.temperature`, `.seed`, `.max_tokens`), so an experiment cannot exercise a code path a user could
not reach. The mode picks
which built-in agent the variant is; the prompt replaces that agent's prompt rather than adding to it.

**The comparison rule, registered before the data:**

> A variant is **better** when it solves strictly more tasks **and** solves every task the other solved.
> Anything else — including one extra solve bought by losing another — is **inconclusive**.

The section lists the tasks solved by exactly one side for every pair, so a winner on count alone cannot hide a
lost task; the tables above carry the pass rates, pass@k and tokens per solved task, which is where a tie on
solve count turns into a cost decision a person has to make.

**What it does not do.** Dominance is not significance: two repetitions cannot resolve a one-task difference, so
the rule says inconclusive instead of pretending. A variant currently changes the prompt, the model and the step
and token budgets — not the tool allow/deny lists or the skill set; those would be more overlay keys, and the
issue records that as the follow-up if a comparison needs them.

## What a step count is comparable to

`steps` is a measure of one draw, not a property of the task: the same binary with the same configuration
read 4, 20, 17 and 24 steps on one task in six repetitions. The per-task table therefore prints the median
with the observed range over the non-killed attempts and the cell's own repetition count; a range over one
repetition is printed as `single draw`, not as a range. The summary table carries the same median and
range.

A step count is comparable only under **the same configuration, the same driver and the same sampling**.
`temperature` and `seed` can be set per provider route and overridden per agent (or per variant). The
attempt's `run.start.sampling` records the configured plan, and every `llm.call.sent` records the
generation parameters the route that served the call actually put on the wire. A seed is best effort: a
compatible gateway can accept it and ignore it, so the record says what the harness sent, not that the
provider honours it. A report written before sampling was recorded says `sampling not recorded`, and
`compareBaselines` treats that as unknown — never as a different sampling. When both sides recorded a
different plan for a configuration, that configuration's task rows are counted inconclusive and the
change is printed; the other configurations are still compared.

The in-repo runner launches `bin/tinycode` as a subprocess per attempt (`eval/runner/main.go`). That is the
driver its numbers describe; a number from another driver is not comparable just because the binary and
the config file are the same. Where two drivers disagree — the `reverse-words` 4/20/17/24 spread — the
difference is a property of the driver, not something a seed field explains away.

## The regression baseline

A measurement is not a baseline: "build solved 1/3" answers nothing about whether the change you just made
hurt. Pass a stored report and the runner compares the two:

```bash
# once, to record a baseline (this spends money)
TINYCODE_EVAL=1 go run ./eval/runner -repo-tasks eval/repo-tasks -configurations build -reps 2 \
  -out /tmp/baseline -work /tmp/baseline-work -binary /tmp/tinycode-under-test

# later, to compare a change against it
TINYCODE_EVAL=1 go run ./eval/runner -repo-tasks eval/repo-tasks -configurations build -reps 2 \
  -baseline /tmp/baseline/baseline.json -out /tmp/after -work /tmp/after-work \
  -binary /tmp/tinycode-under-test -fail-on-regression
```

**The rule is registered before the data, and it is deliberately blunt:**

> A task is a **regression** when the baseline solved it in every attempt and this run solved it in none.
> **Improved** is the mirror. Everything else is **inconclusive** and counted as such.

Two repetitions cannot separate a real regression from noise, so the rule refuses to try: it only reports a
flip that no repetition disagrees with. "No regressions" therefore means "nothing the rule can decide", not
"nothing changed" — a partial pass on either side is printed as inconclusive for exactly that reason.

Two guardrails come with it:

- **The corpus is fingerprinted.** A report carries a digest of the task set (the `TASK` files it measured), and
  a comparison across two different corpora is refused rather than answered: per-task comparison of different
  task sets is meaningless. Adding a task therefore requires re-measuring the baseline.
- **`-fail-on-regression` writes the report before it exits non-zero.** A gate that fails must leave the
  evidence that explains it, or the next person re-runs the whole measurement to find out why.

**When to run it.** Never in CI: the repository corpus costs about 9M tokens per solved task (six runs took
~40 minutes). Run it deliberately before a release, or after a change to the agent loop, the tools or the
prompts — not after a documentation change.

**What it is not.** Not a statistical test, and not a comparison of cost: tokens per task and pass@k are
printed for context, not judged. A run that keeps the same solved count while spending twice the tokens is a
regression a person has to read out of the tables.

## pass@k

A solved count says how many tasks fell; it does not say how likely one attempt is to fall. The report
answers that with the unbiased estimator over the tasks:

```
pass@k = mean over tasks of (1 - C(n-c, k) / C(n, k))
```

where `n` is a task's attempt count and `c` its passes. Three properties decide how to read it:

- **It is not a per-attempt success rate.** With `n=2, c=1`, `k=1` is 50% (one attempt in two passes) and
  `k=2` is 100% (with two attempts, one of them passes) — the second number says the task is reachable within
  the budget, not that the agent succeeds every time.
- **A task with fewer than k attempts contributes nothing to that row** and is left out, rather than counted
  as a zero. `k > n` is an `—`, not 0%.
- **A killed attempt is in `n`, not in `c`** ([#336](https://github.com/yusiwen/TinyCode/issues/336)).
  Dropping it would report the success rate of the attempts that were allowed to finish.

With the committed two repetitions only `k ≤ 2` is meaningful, and `k=2` is the "at least one passed" reading.
The `-render` path derives the row from the recorded attempts, so a `baseline.json` written before it existed
gains it without re-running anything — which is how the committed baseline got its section.

## The gradient

The report has a section per tier: solved counts and tokens per solved task, for each configuration. The
question it answers was stated in issue [#254](https://github.com/yusiwen/TinyCode/issues/254) before any
data existed:

> **`build` must solve a strictly smaller fraction of tier 3 than of tier 1.**

Fractions, not counts, because the tiers do not hold the same number of tasks: three of three is not
"harder" than six of six. If the condition fails, the new tasks are longer rather than harder, the tiers are
mislabelled, or the difficulty axis is somewhere else — and what gets built next is that axis, not a
framework.

Read the tokens-per-solved-task rows together with the pass rates. A tier that costs three times as much to
solve is a different kind of difficulty from one that simply fails more often, and a future evaluator will
want to know which one it is measuring.

## Repository-level tasks

The eighteen tasks above are hand-written modules, and three increments of evidence say why that is the
limit of what they can measure: the difficulty *knobs* move cost, not success. Issue
[#332](https://github.com/yusiwen/TinyCode/issues/332) takes the other route the earlier conclusions named —
**the domain** — with tasks built from this repository's own fix history.

A task is a directory under `eval/repo-tasks/<name>/` with two files:

```
TASK          # base: <sha>, fix: <sha>, packages: ./hook, hidden: hook/hook_test.go
PROMPT        # the symptom, without naming a file or a test
```

| Part | Where it comes from |
| :--- | :--- |
| the tree the agent gets | `git archive <base>` — a real 100-file repository, materialized at run time |
| the grade | the test files the **fix** commit changed, injected after the attempt (`hidden:`) |
| the reference fix | the fix commit's non-test diff, used only by the offline gate |
| what the agent sees | the prompt; the tests never reach the work copy |

Two properties follow, and both matter:

- **The tests are hidden**, so the agent has to find the defect in a real tree rather than read the assertion
  it must satisfy. The base tree also has no `.git`, so the fix commit is not reachable from the work copy.
- **The grade is the fix's own tests**, so the task measures "did the agent reach the behaviour the fix
  reached", not "did it write the change we had in mind".

Grading runs `go test <packages>` rather than `./...`: the whole suite takes minutes and is not what the task
is about.

### Running one

```bash
make build
cp bin/tinycode /tmp/tinycode-under-test     # the harness path quirk; see repo-index-spike.md
TINYCODE_EVAL=1 go run ./eval/runner \
  -repo-tasks eval/repo-tasks -repo . -configurations build -reps 2 \
  -out /tmp/repo-eval -work /tmp/repo-eval-work -binary /tmp/tinycode-under-test
```

`-repo` names the git repository the commits are read from; the tree is never copied into the repository, so
a task is reproducible only against this repository's history.

### The gate that runs without money

`go test ./eval/runner -run RepoTask` materializes one task, injects the fix's tests, proves it **red**, and
proves the reference patch makes it **green** — no provider, no network. The corpus's second task is proved
the same way by hand (`eval/repo-tasks/../check` is not committed; the PR for #332 records both halves).

### The first measurement

Two tasks, `build`, two repetitions each (2026-11-06):

| Task | Solved | Cost |
| :--- | :--- | :--- |
| `hook-timeout` | **2/2** (50 steps each) | ~1.55M and 1.58M tokens |
| `root-threading` | **0/2** (one hit the 50-step limit; the other was killed by the attempt timeout and recorded no steps) | 2.56M tokens for the recorded attempt |
| `run-compaction` | **0/2** (one hit the 50-step limit; the other killed by the attempt timeout) | 3.33M tokens for the recorded attempt |

**Re-measured 2026-11-21, one attempt at the same 50-step budget**: `hook-timeout` **failed**, ending at
`final` after 40 steps and 1.44M tokens — the agent believed it was done and `go test ./hook` disagreed.
Re-measured again the same day through a different driver, `local` did not finish it either.

So the reading below — that this task is "too easy" — does not survive. A task solved 2/2 on 2026-11-06
and answered **wrongly** on 2026-11-21 is not an easy task; it is a task near a 50% pass rate. The
distinction matters because the two imply opposite things about the corpus: an easy task is filler, an
unstable one is noise, and neither can carry a comparison. The module corpus has the same case in
`expr-eval`, whose six recorded runs read 5, 13, 30, 9, 15, 11 steps (see `agent-harness-eval`, `PLAN.md`).

What two passes plus one wrong answer say, precisely: **`hook-timeout` should not be counted as solved
headroom, and should not be counted as a defeat.** It is the one task here whose verdict moves between
runs, and a task like that is worth replacing rather than re-running.

Across the set: `build` solved **1/3**, every repetition agreed on its verdict, the median attempt hit the
**50-step limit**, and **tokens per solved task were 9.0M** — against 88k–184k on the module-level corpus. The
second measurement, with the third task added, is the one that met this increment's condition:

> **at least two tasks defeat the default configuration.**

Two of three did. What that means, said precisely:

- **The step budget is the binding constraint.** Every recorded run ended at 50 steps; the two hard tasks were
  not solved *within the agent's configured budget*, which is a defeat and also a statement about the budget.
- **Two attempts were killed by the harness timeout** (900 s). They count as failures, and the runner now
  records them as such ([#336](https://github.com/yusiwen/TinyCode/issues/336)): the result carries
  `killed: true` and `stop: "timeout"`, the report has a **Killed** column, and the median-steps,
  median-tokens and tokens-per-solved-task rows exclude them — a killed attempt never reached a stop, so
  what it recorded is a prefix, not a result. A study that leaves them in would read a zero as a
  measurement.
- **The domain costs an order of magnitude more**: 9M tokens per solved task means a regression baseline on
  this corpus has to be paid for deliberately, not on every change.

**One of the two defeated the funded agent**, so the domain lever is real — and the increment's
pre-registered condition ("at least two tasks defeat `build`") was **not met**. Two facts are worth keeping:

- `hook-timeout` was **not reliably solvable**, which two passes had suggested it was: the 2026-11-21
  re-measurement ends at `final` with the suite red, after 40 steps and 1.44M tokens. Its fix is an idiom the
  codebase already uses in `tool/bash.go`, which makes it cheap to attempt and easy to get *almost* right —
  that is a recipe for an unstable task, not an easy one. A repository-level task still has to be hard *for
  that repository*, and it also has to be hard the same way twice.
- `root-threading` defeated the agent by being a **cross-cutting change**: several files derive the root for
  one call, and the agent's first attempt patched one of them and reasoned about "what remains" at the step
  limit. That is the shape the F1 entry has been pointing at since the first increment — a failure mode that
  is not "one package, one test suite".

What follows, per the condition: the set needs more tasks of the second shape (and fewer of the first) before
anything is claimed about "a framework"; a framework built on two tasks would measure the pair, not the agent.

The third task, `run-compaction`, was added after the first measurement: a test written for a behaviour no fix
commit carries (`hidden/agent/runcompaction_test.go` in the task directory), against a work copy at
`0f4eea7` with the compaction of a run's own messages removed. The reference is the production diff of
`65d35d4`. All three tasks are red before and green after their reference, checked by the same script the
offline gate uses. Its measured run is in the table above.

### What it does not do

- **Two tasks, not a benchmark.** They exist to test whether the domain lever works at all.
- **The hidden tests must compile against the base tree**, or "red" would mean "the test does not build".
  Both current tasks satisfy this, and it is the first thing to check when adding a task.
- **The base tree is not committed**: reproducibility depends on this repository's history, which is the
  point of the exercise and also its limit.
