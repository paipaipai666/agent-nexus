> **[中文](Evaluation.md) | [English](Evaluation.en.md)**

# 📊 Evaluation System

Evaluation has two tracks: Agent quality from JSONL traces and YAML task/suite evaluation.

## Agent Layer

| Evaluator | Method | Metrics | Command |
|--------|------|------|------|
| **Agent** | Trace answer rate / tool success / truncation / latency | answer≥85%, tool≥80%, trunc<10% | `eval agent` |
| **Trajectory** | Per-trace checks for llm_error / truncated / no_answer | 25 points per issue | `eval trajectory` |
| **Component** | Tool success grouped by Agent role | success≥80% | `eval component` |
| **Hallucination** | Trace context + Judge LLM | mean faithfulness | `eval hallucination` |
| **Coherence** | Heuristic from answer/error/steps | 0-100 score | `eval coherence` |
| **Tool Selection** | Tool calls and errors from traces | tool success rate | `eval tool-selection` |
| **HumanEval** | Load HumanEval JSONL | show problems and test count | `eval humaneval` |
| **SWE-bench** | Load SWE-bench JSONL | show issues and test count | `eval swe-bench` |
| **Memory** | Long-term memory health stats | total / never_accessed / superseded / pending | `eval memory` |

`eval agent` and `eval ci` read JSONL traces under `traces_dir`; `eval ci` exits 1 when thresholds fail. `eval trajectory --trace-id <id>` limits evaluation to one trace.



## Tasks and Suites

Tasks are YAML files under `go/internal/eval/tasks/<category>/`:

```yaml
id: eval_agent_001
description: Implement quicksort in Python
category: coding
difficulty: medium
eval_type: capability
input:
  prompt: Implement quicksort in Python
  tools: [write]
graders:
  - type: tool_calls
    required_tools:
      - tool: write
    weight: 0.3
  - type: llm_rubric
    assertions:
      - The answer contains a quicksort function
    weight: 0.5
  - type: transcript
    max_turns: 10
    weight: 0.2
```

Suites use `_suite.yaml` with `name`, `eval_type`, `task_ids`, and `thresholds` (such as `min_pass_rate`).

```bash
eval task list
eval task show <id>
eval validate
eval task run <id> --trials 3
eval suite list
eval suite run coding --trials 1 --concurrency 2
eval baseline save coding
eval baseline compare coding
eval reports
eval stats
```

Scoring: graders are weight-averaged; a trial passes at score ≥ 0.6 with all `required` graders passing. Suite metrics are `task_count`, `passed`, `pass_rate`, `avg_score`.

Supported graders: `tool_calls`, `transcript`, `llm_rubric`, `hallucination`, `code_execution`. `llm_rubric` / `hallucination` need a Judge LLM; otherwise they degrade to assertion keyword matching.

## Memory Track

| Command | Description |
|------|------|
| `eval memory` | Prints `LongTerm.StatsDetailed()`: total, per-category counts, never-accessed rate, superseded, pending |

`eval memory` does not run LLM probes and has no `--judge` flag.


## Datasets

| Path | Contents |
|------|------|
| `go/internal/eval/tasks/` | YAML tasks and suites |
| `tests/evals/humaneval.jsonl` | HumanEval problems |
| `tests/evals/swebench.jsonl` | SWE-bench issues |

When `tests/evals/` is absent, related commands return empty output or report an invalid path; use `--dataset` for a custom JSONL.
