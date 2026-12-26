# The fault smoke run

Roadmap F7's first robustness measurement: the clean agent and one fault-injected arm per fault, over
`eval/tasks`, in one session (2026-12-26). 20 tasks × 6 arms × 2 repetitions = 240 attempts,
19,287,769 tokens on `deepseek-flash`.

| Arm | Solved | Median steps | Tokens per solved task |
| --- | --- | --- | --- |
| `clean` | 20/20 | 6 | 102,033 |
| `bash_timeout` | 20/20 | 8 | 100,389 |
| `run_tests_unparseable` | 20/20 | 7 | 163,310 |
| `read_file_truncated` | 20/20 | 6 | 107,238 |
| `provider_429` | 20/20 | 5 | 206,495 |
| `empty_success` | 20/20 | 14 | 284,921 |

Every arm solved every task, so the registered smoke rule (name a defect only when the clean arm solves a
task the fault arm does not) names none. The faults move cost, not solves, in this corpus — the clean arm
already solves all 20 tasks, so there is no lower rung for a fault to fall to.

`BASELINE.md` and `baseline.json` are the runner's own output; the command was:

```bash
TINYCODE_EVAL=1 go run ./eval/runner \
  -fault-bash-timeout -fault-run-tests-unparseable -fault-read-file-truncated \
  -fault-provider-429 -fault-empty-success \
  -reps 2 -out eval/robustness
```

The section is rendered under **When a tool fails** and the faults are named in the header; `docs/eval.md`
§When a tool fails describes the flags, the arms and the rule.
