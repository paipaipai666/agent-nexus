> **[中文](Evaluation.md) | [English](Evaluation.en.md)**

# 📊 Evaluation System

Evaluation has three tracks: Agent quality from JSONL traces, RAG retrieval on a built-in dataset, and YAML task/suite evaluation.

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

## RAG Layer

`eval rag` uses the built-in `go/internal/eval/rag_eval.json` (60 samples, including negatives), ingests the knowledge base into a temporary namespace, and retrieves:

```bash
nexus eval rag --top-k 3
```

| Metric | Meaning |
|------|------|
| `hit_rate` | Share of questions with at least one reference context in top-k |
| `mrr` | Mean reciprocal rank of the first hit |
| `avg_latency_ms` | Mean retrieval latency per question |

The current Go evaluation does not call a judge LLM and does not compute faithfulness / answer relevancy / correctness; `eval rag` no longer emits those fields.

## Benchmark Track

```bash
eval benchmark list
eval benchmark run beir-lite
eval benchmark run multihop
eval benchmark gate --suite multihop --metric ndcg@10 --min 0.66
```

- `list` returns `beir-lite` (NFCorpus / SciFact / ArguAna) and `multihop` (MultiHop-RAG).
- `run` accepts `beir-lite` / `multihop`, loads the real BEIR (NFCorpus / SciFact / ArguAna) or MultiHop-RAG corpus, downloads it when the cache is missing, and writes `traces/evals/benchmark-*.json`. `ndcg@10`, `hit_rate`, `mrr`, `map`, `precision@10`, and `recall@100` are measured retrieval metrics; `elapsed_s` covers indexing and retrieval.
- `--mode dense|hybrid|sparse` selects dense, RRF hybrid, or BM25-only retrieval; `--dataset NAME` runs one dataset. `sparse` skips embedding-model loading and is the fast way to validate real corpora and BM25 metrics.
- `gate` reads the latest benchmark report, compares `--metric` (default `ndcg@10`) against `--min`, and exits 1 on failure.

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
| `eval memory-bench --limit 20` | Self-retrieval benchmark: search recent N memories by their content and count whether each original returns in top-3 |

`eval memory` does not run LLM probes and has no `--judge` flag. `eval memory-bench` prints `memories`, `self_hits`, `hit_rate`.

## Calibration

```bash
eval calibrate --output calibrate_samples.json
eval calibrate --output calibrate_samples.json --score-file human_scores.json
```

The first command exports RAG samples with empty judge/human score fields; the second reads JSON with `human_precision` / `human_recall` and reports mean absolute error between judge and human scores. It does not compute Spearman/Pearson.

## Datasets

| Path | Contents |
|------|------|
| `go/internal/eval/rag_eval.json` | Built-in 60-question RAG eval set |
| `go/internal/eval/tasks/` | YAML tasks and suites |
| `tests/evals/humaneval.jsonl` | HumanEval problems |
| `tests/evals/swebench.jsonl` | SWE-bench issues |

When `tests/evals/` is absent, related commands return empty output or report an invalid path; use `--dataset` for a custom JSONL.
