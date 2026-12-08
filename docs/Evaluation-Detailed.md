> 中文版（暂无英文版）

# 📈 Evaluation 评估模块（详细版）

## 概述

`go/internal/eval` 实现三类评估：

- **Trace 评估**：从 `traces_dir` 的 JSONL span 计算 Agent 执行质量。
- **RAG 评估**：用内置 60 题数据集测量检索命中率与 MRR。
- **任务/套件评估**：运行 YAML 定义的任务，按 grader 加权评分。

CLI 入口在 `go/internal/cli/eval.go`，运行时编排在 `go/internal/app/rag_eval.go`。

## 评估器架构

```
┌─────────────────────────────────────────────────────────────┐
│                    CLI: nexus eval ...                       │
│                                                              │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐   │
│  │Agent Eval│  │RAG Eval  │  │Task/Suite│  │Benchmark │   │
│  │ trace    │  │ 60 题    │  │ YAML     │  │ 检索     │   │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘   │
│                                                              │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐   │
│  │Memory    │  │HumanEval │  │SWE-bench │  │Calibrate │   │
│  │ stats    │  │ dataset  │  │ dataset  │  │ 导出/对比 │   │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘   │
└─────────────────────────────────────────────────────────────┘
```

## 评估器详情

| 评估器 | Go 文件 | 说明 |
| --- | --- | --- |
| Agent / Trace | `agent_eval.go` | 答案率、工具成功率、截断率、错误率、延迟分位、token、工具明细 |
| RAG | `app/rag_eval.go`、`eval/rag_eval.json` | 临时 namespace 摄取 + 逐题检索，输出 hit_rate / mrr / 延迟 |
| 任务/套件 | `service.go`、`tasks/*.yaml` | YAML 任务加载、grader 评分、套件并发执行、报告持久化 |
| Benchmark | `benchmark_data.go`、`benchmark_runner.go` | BEIR/MultiHop/RGB 数据加载与检索指标；CLI 运行真实 BEIR/MultiHop 语料 |
| HumanEval | `code_gen.go` | JSONL 题目加载、Python 子进程执行测试、pass@1 汇总 |
| SWE-bench | `code_gen.go` | 复用 HumanEval 执行器，按补丁测试结果统计 resolve rate |
| Statistics | `statistics.go` | 指标聚合与分位数 |
| 限速 | `benchmark_ratelimit.go` | benchmark LLM 调用限速 |

## Trace 评估

`EvaluateAgentTraces(tracesDir, days, traceID)` 读取 span 并聚合：

| 指标 | 含义 |
| --- | --- |
| `AnswerRate` | 有最终答案的 trace 比例 |
| `ToolSuccessRate` | 工具调用成功比例 |
| `TruncationRate` | 输出被截断的 trace 比例 |
| `ErrorRate` | 发生 LLM/工具错误的 trace 比例 |
| `LatencyP50/P95/P99MS` | 延迟分位 |
| `AvgInputTokens` / `AvgOutputTokens` | 平均 token |
| `ToolBreakdown` | 每个工具的 calls/errors/success_rate |

相关命令：

```bash
eval agent --days 7 --json
eval ci --days 1
eval trajectory --days 7
eval component --days 7
eval tool-selection --days 7
eval coherence --days 7
eval hallucination --days 7 --json
```

- `trajectory`：每条 trace 从 100 分开始，`llm_error`、`truncated`、`no_answer` 各扣 25 分。
- `component`：按 Coder/Researcher/Executor/Analyst 分组统计工具成功率，成功率 <80% 标 FAIL。
- `tool-selection`：输出各工具调用/错误数与整体成功率，不计算“期望工具 vs 实际工具”准确率。
- `coherence`：按答案缺失、错误、零步数扣分的启发式，不调用独立 Judge。
- `hallucination`：从 task span 取问题/答案，从 tool span 取上下文，调用 Judge LLM 返回 `{score, issues}`，输出平均 faithfulness。

## RAG 评估

```bash
nexus eval rag --top-k 3
```

流程：

1. `LoadRAGDataset()` 读取内嵌 `rag_eval.json`（60 条 samples）。
2. 为本次评估创建 `_eval_rag_<timestamp>` namespace。
3. 逐篇 `IngestText()`，记录 document IDs。
4. 逐题 `Search(namespace, question, topK, ..., "section")`。
5. 正样本：检查任一 `ReferenceContexts` 是否出现在结果 `Text` 或 `ContextText` 中；记录首个命中排名。
6. 负样本：只记录返回数量。
7. 汇总 `hit_rate`、`mrr`、`avg_latency_ms`。
8. 删除本次摄取的文档。

结果同时包含逐题 `samples`，供 `eval calibrate` 导出。

## Benchmark

`ListBenchmarkSuites()` 返回：

| 套件 | 数据集 |
| --- | --- |
| `beir-lite` | NFCorpus / SciFact / ArguAna |
| `multihop` | MultiHop-RAG |

CLI：

```bash
eval benchmark list
eval benchmark run beir-lite
eval benchmark run multihop
eval benchmark gate --suite multihop --metric ndcg@10 --min 0.66
```

`newEvalBenchmarkCommand` 的 `run` 调用 `RunRetrievalBenchmark(suite, "dense", 10)`，通过 `benchmark_data.go` 加载 BEIR 或 MultiHop-RAG 真实语料，再用 `benchmark_runner.go` 建立稠密/混合索引并计算 NDCG@10、hit rate、MRR、MAP、precision 与 recall。缓存缺失时下载到 `~/.cache/agentnexus/benchmarks`；报告写入 `traces/evals/benchmark-*.json`。RGB 加载器同时接受 JSON 数组与官方 JSONL 格式，用于生成式评测数据准备。

`gate` 读取最新报告，逐 dataset 检查 `--metric` 是否 ≥ `--min`，缺失指标也算失败。

## 任务系统

### 任务格式

```yaml
id: task_001
description: Write a fibonacci function
category: coding
difficulty: medium
eval_type: capability
input:
  prompt: Write a fibonacci function
  tools: [write]
graders:
  - type: tool_calls
    required_tools:
      - tool: write
    weight: 0.3
  - type: llm_rubric
    name: answer_quality
    assertions:
      - The answer defines a function
    weight: 0.5
  - type: transcript
    max_turns: 10
    weight: 0.2
reference_solution: ...
timeout_sec: 120
```

### 任务目录

| 类别 | 目录 |
| --- | --- |
| `coding` | `go/internal/eval/tasks/coding/` |
| `conversation` | `go/internal/eval/tasks/conversation/` |
| `rag` | `go/internal/eval/tasks/rag/` |
| `reasoning` | `go/internal/eval/tasks/reasoning/` |
| `regression` | `go/internal/eval/tasks/regression/` |
| `tool_use` | `go/internal/eval/tasks/tool_use/` |

### Grader

| 类型 | 评分 |
| --- | --- |
| `tool_calls` | 必需工具命中数 / 必需工具数 |
| `transcript` | 步数不超过 max_turns / max_tokens 得 1，否则 0 |
| `llm_rubric` | Judge LLM 按 assertions 评分；无 Judge 时退化为关键词命中比例 |
| `hallucination` | 同 `llm_rubric` 的 Judge 路径 |
| `code_execution` | 提取代码块，用 Python 子进程运行 test_files 中的断言 |

Trial 分数 = grader 加权平均；`score ≥ 0.6`、所有 `required` grader 通过、无执行错误才算 passed。

### 套件执行

`RunSuite()`：

- 读取 `_suite.yaml` 的 `task_ids`；
- 按 `--concurrency` 并发执行；
- 每个任务跑 `--trials` 次；
- 指标：`task_count`、`passed`、`pass_rate`、`avg_score`，并附带 `threshold_*`；
- 报告写入 `traces/evals/`。

## Memory 评估

| 命令 | 说明 |
| --- | --- |
| `eval memory` | `StatsDetailed()`：total、by_category、never_accessed、never_accessed_rate、superseded、pending |
| `eval memory-bench --limit 20` | 取最近 N 条记忆，用其内容 `SearchText` top-3，统计原记忆命中率 |

`eval memory` 没有 LLM 探针与 `--judge` 参数。

## HumanEval / SWE-bench

`HumanEvalEvaluator` 能加载 JSONL、剥离 Markdown 围栏、用 `python` 子进程执行测试，并汇总 pass@1；`SWEBenchEvaluator` 复用同一执行器统计 resolve rate。

当前 CLI：

- `eval humaneval` 只加载数据集并打印题目数量；`--trace` 打印单个题目的测试数量。
- `eval swe-bench` 只加载数据集并打印 issue 与测试数量。

真正执行评测需要调用 `EvaluateAll()`（Go API），CLI 尚未暴露解决方案输入。

## 校准

```bash
eval calibrate --output samples.json
eval calibrate --output samples.json --score-file human.json
```

第一条导出 RAG 评估样本，字段包括 `judge_precision`、`judge_recall`、`human_precision=null` 等。第二条读取人工评分，计算 `mean |judge-human|` 的 precision/recall。当前实现不计算 Spearman/Pearson。

## 报告

`SuiteResult` 持久化到 `traces_dir/evals/`：

```json
{
  "suite_name": "coding",
  "eval_type": "capability",
  "status": "completed",
  "tasks": [...],
  "metrics": {
    "task_count": 36,
    "passed": 24,
    "pass_rate": 0.667,
    "avg_score": 0.71,
    "threshold_min_pass_rate": 0.6
  },
  "generated_at": "..."
}
```

`eval reports` 列出历史报告，`eval baseline save/compare` 管理套件基线。
