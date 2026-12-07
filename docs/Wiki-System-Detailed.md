> **[中文](Wiki-System-Detailed.md) | [English](Wiki-System-Detailed.en.md)**

# 📚 Wiki 知识系统（详细版）

## 概述

Wiki 系统是 RAG 之上的结构化知识层。当前 Go 实现从 RAG 文档块确定性生成声明，用机械验证计算可信度，并按置信度路由查询。核心能力包括：

- **机械验证**：Jaccard 字符串重叠 + 嵌入余弦相似度，不调用 LLM，可复现。
- **置信度路由**：页面级规则树决定直接回答、附来源、附免责声明或回退 RAG。
- **信任传播**：依赖页面降级时按 min 继承，恢复时重新验证。
- **校准**：人工标注样本上网格搜索阈值，输出混淆矩阵。

实现入口：`go/internal/wiki/service.go`、`calibrate.go`、`propagation.go`、`store.go`。

## 架构总览

```
┌─────────────────────────────────────────────────────────────┐
│                        WikiService                           │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐   │
│  │Ingestion │→│ Verifier │→│ Router   │→│ Store    │   │
│  │(chunks)  │  │(mechanical)│ │(rules) │  │(SQLite)  │   │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘   │
│       │              │             │             │           │
│       ▼              ▼             ▼             ▼           │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐   │
│  │Propagation│ │ Linter  │  │Calibration│ │ RAG      │   │
│  │ Engine   │  │(3 checks)│ │(grid)     │  │ Service  │   │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘   │
└─────────────────────────────────────────────────────────────┘
```

## 数据模型

**文件**：`go/internal/wiki/service.go`

### Page

```go
type Page struct {
    PageID               string
    Title                string
    PageType             string
    Content              string
    Statements           []Statement
    Confidence           string
    Flags                []string
    SourceNamespace      string
    Metadata             map[string]any
    CanonicalDefinitions map[string]CanonicalDefinition
    CreatedAt            string
    UpdatedAt            string
}
```

### Statement

```go
type Statement struct {
    StatementID       string
    PageID            string
    Text              string
    SynthesisLevel    string
    SourceChunkIDs    []string
    CanonicalTerm     *string
    VerifiedSynthesis *string
    Metadata          map[string]any
    CreatedAt         string
    UpdatedAt         string
}
```

### CanonicalDefinition

```go
type CanonicalDefinition struct {
    Definitions      []map[string]any
    Consensus        *string
    Divergence       float64
    LastRecalculated string
}
```

### 枚举

**SynthesisLevel**

| 级别 | 信任排名 | 验证方式 |
|------|----------|----------|
| `direct_quote` | 3 | Jaccard ≥ 0.6 |
| `paraphrase` | 2 | Jaccard ≥ 0.4 且 cosine ≥ 0.7，或 cosine ≥ 0.7 |
| `cross_reference` | 1 | 多源中至少 2 个 cosine ≥ 0.35 |
| `synthesis` | 0 | 无有效来源 |

**ConfidenceLevel**

| 级别 | 含义 | 查询路由 |
|------|------|----------|
| `high` | 80%+ 高信任声明 | 直接使用 Wiki |
| `medium` | 50%+ 高信任 | Wiki + 来源 chunks |
| `low` | 含 synthesis | Wiki + 免责声明 |
| `untrusted` | 路由层支持 | 回退 RAG；当前计算不会产生 |

## 摄取流程

**入口**：`Service.Ingest(sourceText, sourceURI, namespace, pageType)`

1. `RAG.Catalog.ChunksForSource(sourceURI)` 读取该文档已摄入的块。
2. 每个 chunk 生成一条 Statement：文本截断 500 字符，`SynthesisLevel="direct_quote"`，`SourceChunkIDs=[chunkID]`。
3. 若没有 chunk，则用源文本前 500 字符生成一条 `synthesis` statement。
4. 页面正文取源文本前 2000 字符，标题取 sourceURI 文件名。
5. `verifyPage()` 对每条 statement 计算 `VerifiedSynthesis`。
6. `computeConfidence()` 得到页面置信度。
7. 若同 namespace 下已有同标题页面，复用 page_id、删除旧 statements 后替换。
8. `UpsertPage` + 逐条 `UpsertStatement`。
9. `OnRAGIngest(chunkIDs)` 触发 chunk → statement 反向验证。

当前 Go 摄取不会调用 LLM 生成页面、statements 或 canonical definitions。Schema 保留了这些能力所需字段。

## 机械验证器

**入口**：`verifyStatement(statement, chunkTexts, settings, embedder)`

### 单源验证

```go
jac := jaccardSimilarity(statement.Text, primary)
if jac >= settings.WikiJaccardDirectQuote { return "direct_quote" }
if jac >= settings.WikiJaccardParaphrase {
    if cosine >= settings.WikiCosineParaphrase { return "paraphrase" }
    return "cross_reference"
}
if cosine >= settings.WikiCosineParaphrase { return "paraphrase" }
```

### 多源验证

```go
valid := 0
for _, id := range statement.SourceChunkIDs {
    if cosine(statement.Text, chunkTexts[id]) >= settings.WikiCosineSource {
        valid++
    }
}
if valid > 1 { return "cross_reference" }
return "synthesis"
```

### 中文分词

`verifierTokens()` 将文本按非字母数字空白切分：

- 中文字符逐字成 token；
- 连续英文/数字保持整体；
- 标点被剥离。

`jaccardSimilarity()` 使用 token 集合交集/并集；`cosineSimilarity()` 调用 embedder 并归一化点积。

### 阈值配置

| 配置 | 默认 |
|------|------|
| `wiki_jaccard_direct_quote` | 0.6 |
| `wiki_jaccard_paraphrase` | 0.4 |
| `wiki_cosine_paraphrase` | 0.7 |
| `wiki_cosine_source` | 0.35 |

## 置信度路由器

**入口**：`computeConfidence(page)`

规则按顺序评估：

1. 无 statements → `high`（空页面按高置信处理）。
2. 高信任声明（direct_quote / paraphrase）占比 ≥ 0.8 → `high`。
3. 占比 ≥ 0.5 → `medium`。
4. 存在 `synthesis` → `low`。
5. 其他 → `medium`。

**查询路由** `route(confidence)`：

```go
case "untrusted": return "fallback_to_rag"
case "high":      return "use_wiki"
case "medium":    return "use_wiki_with_sources"
default:          return "use_wiki_with_disclaimer"
```

`Query()` 行为：

1. `forceRAG` 为 true 时直接 `RAG.Search(... view="section")`。
2. `Store.SearchPages(namespace, question, 5)` 按查询词在标题、正文、statement 中出现次数打分。
3. 取分数最高的页面；无页面或无匹配则回退 RAG。
4. 高/中/低置信度分别返回拼接后的 statement 文本；低置信度附加免责声明。
5. `SourceChunks` 汇总页面所有 statement 的 chunk IDs。
6. RAG 回退答案取第一条结果的 `ContextText`，否则 `Text`。

## 传播引擎

**文件**：`go/internal/wiki/propagation.go`

### 降级

`PropagateDegradation(pageID, depth)`：

- 深度达到 3 停止；
- 遍历 `ListDependents(pageID)`；
- `confidence = min(dependent.Confidence, source.Confidence)`；
- 若变化，`UpdatePageConfidence(dependentID, confidence, "depends_on_degraded_page:"+sourceID)`；
- 递归。

### 恢复

`PropagateRecovery(pageID, depth)`：

- 不直接把依赖页面升回原级别；
- 对每个依赖页面调用 `reverifyPage()`，重新验证其 statements 并重算置信度；
- 递归到深度 3。

### RAG → Wiki

`OnChunkUpdate(chunkIDs)`：

1. `FindStatementsByChunks()` 找到所有引用这些 chunk 的 statement。
2. 重新计算 `verifyStatement`。
3. 比较新旧信任排名：下降触发 `PropagateDegradation`，上升触发 `PropagateRecovery`。
4. 最后统一重算受影响页面置信度。

依赖图由 `wiki_dependency_graph` 表存储，`AddDependency` 写入；当前摄取流程不会自动建立依赖边。

## Lint 系统

**入口**：`Service.Lint(namespace, enqueue)`

| 检查 | 实现 | 优先级 | 入库条件 |
|------|------|--------|----------|
| 页面低置信 | confidence 为 `low`/`untrusted` | P2 | 总是 |
| 定义冲突 | 两个页面同 term 的 consensus cosine < 0.4 | P1 | canonical_definitions 存在时 |
| 语义漂移 | statement 文本与 canonical consensus cosine < `wiki_drift_threshold` | P2 | statement 有 canonical_term 且定义有 consensus |
| 覆盖率 | RAG chunk 未被任何 statement 引用 | P3 | 最多 20 条，page_id 为空 |

`enqueue=true` 时调用 `Store.EnqueueReview(pageID, statementID, description, priority, deadline)`，deadline 按 `wiki_review_sla_p{1,2,3}_days` 计算。

### 审查队列处理

- `review list`：按 status 过滤，按优先级和创建时间排序。
- `review resolve`：直接标记 `resolved`。
- `review process`：读取 pending 项，deadline 已过的标记 `resolved`，返回 `{"item_id", "action": "auto_resolved"}`。

当前实现没有 `auto_degraded` 状态，也不会在超期时自动降级页面。

## 校准系统

**入口**：`Service.Calibrate(samples)`，样本结构见 `wiki calibrate`。

网格：

- `jaccard_direct_quote`: 0.5, 0.55, 0.6, 0.65, 0.7, 0.75, 0.8
- `jaccard_paraphrase`: 0.3, 0.35, 0.4, 0.45, 0.5, 0.55（必须小于 direct）
- `cosine_paraphrase`: 0.5, 0.6, 0.7, 0.8, 0.85
- `cosine_source`: 固定 0.35

评分目标：`errorTotal*100 + mistakes`，其中误差按信任排名差累加。最优结果写入 `wiki_calibration`，返回：

- `false_degradation_rate`：预测级别低于人工级别；
- `miss_rate`：预测级别高于人工级别；
- `misclassified`：级别不一致样本数；
- `rounds`：组合数（210）。

样本为空时返回默认阈值 `{0.6, 0.4, 0.7, 0.35}`、零混淆矩阵、`rounds=0`。

## 存储

**文件**：`go/internal/wiki/store.go`

与 RAG catalog 共享 `rag_catalog.db`：

| 表 | 关键列 |
|----|--------|
| `wiki_pages` | page_id, title, page_type, confidence, flags_json, metadata_json |
| `wiki_statements` | statement_id, page_id, text, synthesis_level, source_chunk_ids_json, verified_synthesis_level |
| `wiki_canonical_definitions` | page_id, term, definitions_json, consensus, divergence |
| `wiki_dependency_graph` | source_page_id, dependent_page_id, relation_type |
| `wiki_review_queue` | item_id, priority, page_id, statement_id, status, deadline |
| `wiki_calibration` | thresholds_json, confusion_matrix_json, sample_size, calibrated_at |

`SearchPages()` 不做向量检索：它加载 namespace 下最多 500 个页面，按查询词出现次数排序。语义检索由底层 RAG 在 fallback 路径完成。

## 配置

| 配置 | 默认 | 说明 |
|------|------|------|
| `wiki_enabled` | false | 启用 Wiki 模块 |
| `wiki_namespace` | `"wiki"` | 服务端 API 默认 namespace |
| `wiki_jaccard_direct_quote` | 0.6 | direct_quote 阈值 |
| `wiki_jaccard_paraphrase` | 0.4 | paraphrase 的 Jaccard 阈值 |
| `wiki_cosine_paraphrase` | 0.7 | paraphrase 的 cosine 阈值 |
| `wiki_cosine_source` | 0.35 | cross_reference 源阈值 |
| `wiki_drift_threshold` | 0.5 | 漂移检测阈值 |
| `wiki_propagation_max_depth` | 3 | 配置项；当前引擎内部固定 3 |
| `wiki_calibration_retrigger_pct` | 0.5 | 配置项；当前不会自动触发校准 |
| `wiki_review_sla_p1_days` | 7 | P1 审查期限 |
| `wiki_review_sla_p2_days` | 14 | P2 审查期限 |
| `wiki_review_sla_p3_days` | 30 | P3 审查期限 |

## 已知边界

- 摄取不做 LLM 归纳，页面质量取决于 RAG 分块质量。
- `untrusted` 仅存在于路由和 schema，当前验证流程不会产生该级别。
- 定义冲突和语义漂移检查依赖 `canonical_definitions`，而默认摄取不填充该表。
- `review process` 只关闭超期项，不做自动降级。
- 查询候选页面使用关键词计数，不调用向量检索。
