> **[中文](Evaluation.md) | [English](Evaluation.en.md)**

# 📊 评估体系

评估分为三条轨道：基于 JSONL trace 的 Agent 质量、基于内置数据集的 RAG 检索、以及 YAML 任务/套件评测。

## Agent 层

| 评估器 | 方法 | 指标 | 命令 |
|--------|------|------|------|
| **Agent** | Trace 提取答案率/工具成功率/截断率/延迟 | answer≥85%, tool≥80%, trunc<10% | `eval agent` |
| **Trajectory** | 逐 trace 检查 llm_error / truncated / no_answer | 每项扣 25 分 | `eval trajectory` |
| **Component** | 按 Agent 角色汇总工具成功率 | success≥80% | `eval component` |
| **Hallucination** | Trace 上下文 + Judge LLM | 平均 faithfulness | `eval hallucination` |
| **Coherence** | 基于答案/错误/步数的启发式 | 0-100 分 | `eval coherence` |
| **Tool Selection** | 统计 trace 中各工具调用与错误 | 工具成功率 | `eval tool-selection` |
| **HumanEval** | 加载 HumanEval JSONL | 显示题目与测试数 | `eval humaneval` |
| **SWE-bench** | 加载 SWE-bench JSONL | 显示 issue 与测试数 | `eval swe-bench` |
| **Memory** | 长期记忆健康统计 | total / never_accessed / superseded / pending | `eval memory` |

`eval agent` 与 `eval ci` 读取 `traces_dir` 下的 JSONL trace；`eval ci` 在不达标时 `exit 1`。`eval trajectory --trace-id <id>` 可只看单条 trace。

## RAG 层

`eval rag` 使用内置 `go/internal/eval/rag_eval.json`（60 条样本，含负样本）在临时 namespace 中摄取知识库并检索：

```bash
nexus eval rag --top-k 3
```

| 指标 | 含义 |
|------|------|
| `hit_rate` | top-k 中至少命中一个参考上下文的题目比例 |
| `mrr` | 第一个命中的排名倒数均值 |
| `avg_latency_ms` | 单题平均检索延迟 |

当前 Go 评估不调用 judge LLM，不计算 faithfulness / answer relevancy / correctness；这些字段不再由 `eval rag` 产出。

## 公开基准（Benchmark Track）

```bash
eval benchmark list
eval benchmark run beir-lite
eval benchmark run multihop
eval benchmark gate --suite multihop --metric ndcg@10 --min 0.66
```

- `list` 返回 `beir-lite`（NFCorpus / SciFact / ArguAna）与 `multihop`（MultiHop-RAG）。
- `run` 接受 `beir-lite` / `multihop`，加载真实 BEIR（NFCorpus / SciFact / ArguAna）或 MultiHop-RAG 语料；缓存缺失时自动下载，报告写入 `traces/evals/benchmark-*.json`。`ndcg@10`、`hit_rate`、`mrr`、`map`、`precision@10`、`recall@100` 均为实际检索指标，`elapsed_s` 为本次索引与检索耗时。
- `--mode dense|hybrid|sparse` 选择稠密、RRF 混合或纯 BM25；`--dataset NAME` 只运行一个数据集。`sparse` 不需要加载 embedding 模型，适合快速核对真实语料和 BM25 指标。
- `gate` 读取最新 benchmark 报告，按 `--metric`（默认 `ndcg@10`）和 `--min` 判定，失败 `exit 1`。

## 任务与套件

任务用 YAML 定义，位于 `go/internal/eval/tasks/<category>/`：

```yaml
id: eval_agent_001
description: 用 Python 实现一个快速排序算法
category: coding
difficulty: medium
eval_type: capability
input:
  prompt: 用 Python 实现一个快速排序算法
  tools: [write]
graders:
  - type: tool_calls
    required_tools:
      - tool: write
    weight: 0.3
  - type: llm_rubric
    assertions:
      - 回答应包含快速排序函数
    weight: 0.5
  - type: transcript
    max_turns: 10
    weight: 0.2
```

套件用 `_suite.yaml` 组织，字段包括 `name`、`eval_type`、`task_ids`、`thresholds`（如 `min_pass_rate`）。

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

评分：每个 grader 按权重加权平均，trial 分数 ≥ 0.6 且所有 `required` grader 通过才算 passed；套件指标为 `task_count`、`passed`、`pass_rate`、`avg_score`。

支持的 grader：`tool_calls`、`transcript`、`llm_rubric`、`hallucination`、`code_execution`。`llm_rubric` / `hallucination` 需要 Judge LLM，否则退化为断言关键词匹配。

## 记忆层（Memory Track）

| 命令 | 说明 |
|------|------|
| `eval memory` | 打印 `LongTerm.StatsDetailed()`：总数、分类计数、从未访问率、被替代数、待确认数 |
| `eval memory-bench --limit 20` | 自检索基准：取最近 N 条记忆，用其内容检索，统计原记忆是否回到 top-3 |

`eval memory` 不运行 LLM 探针，也没有 `--judge` 参数。`eval memory-bench` 输出 `memories`、`self_hits`、`hit_rate`。

## 校准

```bash
eval calibrate --output calibrate_samples.json
eval calibrate --output calibrate_samples.json --score-file human_scores.json
```

第一条命令导出 RAG 评估样本及空的 judge/human 分数字段；第二条读取带 `human_precision` / `human_recall` 的 JSON，计算 judge 与人工评分的平均绝对误差。当前校准不计算 Spearman/Pearson。

## 数据集

| 路径 | 内容 |
|------|------|
| `go/internal/eval/rag_eval.json` | 内置 60 题 RAG 评估集 |
| `go/internal/eval/tasks/` | YAML 任务与套件 |
| `tests/evals/humaneval.jsonl` | HumanEval 题目 |
| `tests/evals/swebench.jsonl` | SWE-bench issue |

`tests/evals/` 不存在时，相关命令返回空或提示路径无效；可用 `--dataset` 指定自定义 JSONL。
