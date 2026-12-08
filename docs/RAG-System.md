> **[中文](RAG-System.md) | [English](RAG-System.en.md)**

# 📚 RAG 检索系统

## 检索流水线

```
用户查询
    │
    ▼
1. 查询增强
    ├── [可选] 查询重写: 口语化→检索式 (默认开)
    ├── [可选] 多查询扩展: N=3 语义变体 (默认开)
    └── [可选] HyDE: 假设文档作为额外查询 (默认关)
    │
    ▼
2. 双路检索
    ├── 稠密: 本地 BERT 嵌入 → SQLite go_vectors 余弦
    └── 稀疏: Go BM25 (中文字符 unigram/bigram + 英文词)
    │
    ▼
3. RRF 融合: score = Σ 1/(k + rank), k=60
    │
    ▼
4. 结构分数提升
    ├── 代码块(命中代码相关词→+0.02)
    ├── 列表块(+0.015)
    └── 标题块(+0.01, 深度折算)
    │
    ▼
5. [可选] 本地 CrossEncoder 重排: BAAI/bge-reranker-v2-m3
    │
    ▼
6. 上下文扩展: 取命中块同文档前后各 1 块
```

多查询模式下，每个查询变体各自执行一次双路检索，再以 RRF 融合；HyDE 假设文档以 0.5 权重加入融合。

## 存储与向量

| 数据 | 存储 |
|------|------|
| 知识库目录 | `rag_catalog.db`：`knowledge_bases`、`source_documents`、`document_chunks` |
| 向量 | 同一数据库的 `go_vectors` 表：`collection`、`id`、`embedding BLOB`、`document`、`metadata_json` |
| 记忆向量 | `memory.db` 的 `memory_embeddings` |

- 集合名 = `rag_collection_prefix`（默认 `kb_`）+ 清洗后的 namespace；namespace 默认 `default`。
- 向量检索在 Go 进程内计算余弦相似度，不依赖外部向量数据库。
- 旧版向量库数据不会被读取；升级后需重新执行 `nexus kb add` 摄入文档。

## 文档摄取

```
nexus kb add <path>
    │
    ▼
LoadDocument(path) → 按扩展名选择加载器
    PDF / Markdown / TXT / 源码 / HTML / JSON / DOCX / XLSX
    │
    ▼
ChunkDocument()
    策略: recursive（默认）/ fixed / semantic
    大小: 512 字符, 重叠 50
    │
    ▼
持久化: source_documents + document_chunks
    │
    ▼
逐块 embedding → go_vectors upsert
```

块元数据：`block_type`, `has_code`, `has_list`, `heading_depth`, `section_id`, `section_index`, `page_number` — 用于过滤和结构提升。

## 查询增强

| 阶段 | 行为 | 默认 |
|------|------|------|
| 查询重写 | 口语化→检索式 | 开 |
| 多查询 | N 个变体分别检索后 RRF 融合 | 开 (N=3) |
| HyDE | 假设文档编码检索 (权重 0.5) | 关 |
| HyDE 仅问题 | 仅对疑问句生成假设文档 | 开 |

配置项：`enable_query_rewrite`、`enable_multi_query`、`rag_multi_query_count`、`enable_hyde`、`hyde_question_only`。

## 模型与降级

- 嵌入模型默认 `BAAI/bge-small-zh-v1.5`，重排模型默认 `BAAI/bge-reranker-v2-m3`。
- 模型缓存于 `~/.agentnexus/models/<模型名中的 / 替换为 _>`。
- 缺少嵌入模型时使用确定性哈希嵌入（512 维字符/词哈希），检索仍可用但语义质量下降。
- 缺少重排模型时保留 RRF 混合排序，结果标记为混合检索。

## RAG 评估

```bash
# 运行真实 BEIR 检索基准
nexus eval rag --top-k 3

# 查看基准套件
nexus eval benchmark list

# 运行检索基准（beir-lite / multihop）
nexus eval benchmark run beir-lite

# CI 门禁：最新报告指标低于下限则 exit 1
nexus eval benchmark gate --suite multihop --metric ndcg@10 --min 0.66
```

内置数据集为 `go/internal/eval/rag_eval.json`，包含知识库文本与 60 条样本（含负样本）。`RunRAGEval` 在临时 namespace 中摄取知识库，逐题检索并记录：

| 指标 | 含义 |
|------|------|
| `hit_rate` | top-k 中至少命中一个参考上下文的题目比例 |
| `mrr` | 第一个命中的排名倒数均值 |
| `avg_latency_ms` | 单题平均检索延迟 |

`nexus eval benchmark run` 会加载真实 BEIR/MultiHop 语料，输出 `ndcg@10`、`hit_rate`、`mrr`、`map`、`precision@10`、`recall@100` 与 `elapsed_s`，并写入 `traces/evals/benchmark-*.json`；`gate` 读取最新报告并按 `--metric`、`--min` 判定。

## 维护

```bash
# 检查并修复目录与向量一致性
nexus kb reconcile

# 只报告不修复
nexus kb reconcile --dry-run
```

`reconcile` 默认删除孤儿向量并重新嵌入缺失块；`--dry-run` 只统计 `orphans_deleted` 与 `vectors_reembedded`。
