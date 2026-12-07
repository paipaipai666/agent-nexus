> **[中文](Wiki-System.md) | [English](Wiki-System.en.md)**

# Wiki 系统

混合 Wiki + RAG 知识管理系统。Wiki 页面从 RAG 文档块确定性编译而来，通过机械验证确保声明与源文档一致，并基于置信度路由决定查询响应策略。

## 系统架构

```
用户查询 / 文档摄取
    │
    ├── WikiService（编排层）
    │     ├── Ingest() ──── 摄取源文档 → WikiPage
    │     │     ├── 读取该 source_uri 的 RAG chunks
    │     │     ├── 每个 chunk 生成一条 direct_quote statement
    │     │     ├── 机械验证所有 statements（Jaccard + cosine）
    │     │     ├── 计算页面置信度
    │     │     ├── 写入 SQLite（wiki_pages, wiki_statements, ...）
    │     │     └── OnRAGIngest() 触发 chunk → Wiki 反向验证
    │     │
    │     ├── Query() ──── 置信度路由查询
    │     │     ├── SearchPages() 按关键词在页面/声明中检索
    │     │     ├── route() 决定响应策略
    │     │     └── 四种决策：use_wiki / with_sources / with_disclaimer / RAG fallback
    │     │
    │     ├── Lint() ──── 健康检查
    │     │     ├── 定义冲突检测
    │     │     ├── 语义漂移检测
    │     │     └── 覆盖率检测
    │     │
    │     ├── Backfill() ──── 删除命名空间页面并从 RAG 文档重建
    │     └── Calibrate() ──── 阈值网格搜索
    │
    ├── 机械验证（service.go）
    │     ├── jaccardSimilarity() ──── 字符串重叠度（快速筛选）
    │     ├── cosineSimilarity() ──── 嵌入向量语义相似度
    │     └── verifyStatement() ──── 验证并修正 synthesis_level
    │
    ├── 置信度路由（service.go）
    │     ├── computeConfidence() ──── 规则树计算页面置信度
    │     └── route() ──── 根据置信度决定查询路由
    │
    ├── PropagationEngine（传播层）
    │     ├── PropagateDegradation() ──── 降级级联（min 继承，深度 3）
    │     ├── PropagateRecovery() ──── 恢复触发（重新验证，不自动恢复）
    │     └── OnChunkUpdate() ──── RAG → Wiki 反向触发
    │
    └── WikiStore（存储层）── SQLite（与 RAG catalog 共享 rag_catalog.db）
```

## 核心概念

### Page

| 字段 | 类型 | 说明 |
|------|------|------|
| `page_id` | string | 唯一标识（`page_{hex}`） |
| `title` | string | 页面标题；默认取 source URI 的文件名 |
| `page_type` | string | `entity` / `concept` / `overview` / `source_summary` |
| `content` | string | 页面正文（源文本截断 2000 字符） |
| `statements` | []Statement | 页面声明列表 |
| `canonical_definitions` | map[string]CanonicalDefinition | 术语规范化定义 |
| `confidence` | string | `high` / `medium` / `low` / `untrusted` |
| `flags` | []string | 传播标记，如 `depends_on_degraded_page:xxx` |
| `source_namespace` | string | 绑定的 RAG 命名空间 |

### Statement

| 字段 | 类型 | 说明 |
|------|------|------|
| `statement_id` | string | 唯一标识（`stmt_{hex}`） |
| `page_id` | string | 所属页面 |
| `text` | string | 声明文本（chunk 截断 500 字符） |
| `synthesis_level` | string | 初始合成级别；当前摄取写入 `direct_quote` |
| `source_chunk_ids` | []string | 关联的 RAG chunk IDs |
| `canonical_term` | *string | 关联的规范术语 |
| `verified_synthesis_level` | *string | 机械验证后的级别（nil = 未验证） |

### CanonicalDefinition

| 字段 | 类型 | 说明 |
|------|------|------|
| `definitions` | []map | 来自不同源的定义列表 |
| `consensus` | *string | 共识定义 |
| `divergence` | float | 定义间分歧度 |
| `last_recalculated` | string | 最近重算时间 |

当前摄取流程不生成 canonical definitions；该表用于导入或后续扩展的数据。

### SynthesisLevel（合成级别）

| 级别 | 信任排名 | 说明 |
|------|----------|------|
| `direct_quote` | 3 | 与单个源 chunk 高 Jaccard 重叠（直接引用） |
| `paraphrase` | 2 | 与单个源 chunk 高余弦相似度（转述） |
| `cross_reference` | 1 | 多个源 chunk，每个均验证相关 |
| `synthesis` | 0 | 无单一源；跨文档综合结论 |

### ConfidenceLevel（置信度）

| 等级 | 路由决策 | 计算规则 |
|------|----------|----------|
| `high` | `use_wiki` | 80%+ statements 为 direct_quote 或 paraphrase |
| `medium` | `use_wiki_with_sources` | 50%+ 为高信任级别 |
| `low` | `use_wiki_with_disclaimer` | 含 synthesis statement |
| `untrusted` | `fallback_to_rag` | 路由支持；当前 `computeConfidence` 不产生该值 |

### QueryDecision（查询决策）

| 决策 | 行为 |
|------|------|
| `use_wiki` | 直接使用 Wiki 答案 |
| `use_wiki_with_sources` | 使用 Wiki 答案 + 附带源 chunk 引用 |
| `use_wiki_with_disclaimer` | 使用 Wiki 答案 + 附加免责声明 |
| `fallback_to_rag` | 退回到 RAG 搜索 |

## 机械验证流程

`verifyStatement()` 通过确定性检查修正摄取标注的 synthesis_level，不依赖 LLM 调用。

```
Statement
    │
    ├── 无 source_chunk_ids → synthesis
    │
    ├── 单源验证
    │     ├── Jaccard >= jaccard_direct_quote (0.6) → direct_quote
    │     ├── Jaccard >= jaccard_paraphrase (0.4)
    │     │     └── cosine >= cosine_paraphrase (0.7) → paraphrase
    │     │     └── cosine < 0.7 → cross_reference
    │     ├── Jaccard < 0.4, cosine >= 0.7 → paraphrase
    │     └── 两者都低 → 进入多源检查
    │
    ├── 多源验证
    │     ├── 对每个 source chunk 计算 cosine
    │     ├── cosine >= cosine_source (0.35) 视为有效
    │     ├── 有效 chunk > 1 → cross_reference
    │     └── 否则 → synthesis
    │
    └── 无有效源 → synthesis
```

**重要**：余弦阈值针对当前嵌入模型校准（默认 BAAI/bge-small-zh-v1.5）。更换嵌入模型后应重新运行 `nexus wiki calibrate`。

## 置信度路由

`computeConfidence()` 使用规则树（非公式），每条规则可独立审计：

1. 无 statements → `high`
2. 80%+ 为 direct_quote 或 paraphrase → `high`
3. 50%+ 为高信任 → `medium`
4. 含 synthesis → `low`
5. 默认 → `medium`

查询路由：

| 页面置信度 | 路由决策 |
|-----------|----------|
| `untrusted` | `fallback_to_rag` |
| `high` | `use_wiki` |
| `medium` | `use_wiki_with_sources` |
| `low` | `use_wiki_with_disclaimer` |

### 免责声明生成

当路由决策为 `use_wiki_with_disclaimer` 时，自动生成声明：

> "This answer is based on synthesized wiki content. X/Y statements are cross-document syntheses without direct source verification. Use 'nexus wiki query --rag-fallback' for source-grounded answers."

## 信任传播

`PropagationEngine` 管理 Wiki 页面间的信任传播，传播深度固定为 3 层。

### 降级传播

当页面置信度下降时，级联到依赖页面。使用 min 继承：`dependent_confidence = min(own, source)`。

```
源页面（降级）
    ├── 依赖页面 A → min(conf_A, conf_source) → 更新置信度 + 添加 flag
    │     ├── A 的依赖页面 → 递归（depth < 3）
    │     └── ...
    └── 依赖页面 B → ...
```

### 恢复传播

当页面置信度上升时，触发依赖页面重新验证（不自动恢复）。依赖页面可能在降级期间积累了自身问题。

### RAG → Wiki 反向触发

当 RAG chunk 更新时，自动重新验证引用这些 chunk 的所有 Wiki 声明。

```
RAG chunk 更新
    ├── FindStatementsByChunks() → 找到受影响的声明
    ├── 逐条重新验证
    ├── 检测退化/恢复方向
    │     ├── 退化 → PropagateDegradation()
    │     └── 恢复 → PropagateRecovery()
    └── 重算受影响页面的置信度
```

## Lint 与审查队列

`Lint()` 运行健康检查，发现问题后生成 ReviewItem 进入审查队列。

| 检查 | 优先级 | 默认 SLA | 说明 |
|------|--------|-----|------|
| 定义冲突 | P1 | 7 天 | 不同页面中同一术语的 consensus cosine < 0.4 |
| 语义漂移 | P2 | 14 天 | statement 偏离其 canonical definition（cosine < `wiki_drift_threshold`） |
| 覆盖率 | P3 | 30 天 | 未被任何 Wiki 声明引用的 RAG chunk（最多报告 20 个） |
| 页面低置信 | P2 | 14 天 | 页面置信度为 low/untrusted |

### ReviewItem 生命周期

```
创建（pending）
    ├── 手动解决 → resolved
    └── 超期未处理 → resolved（action=auto_resolved）
```

`nexus wiki review process` 只把超期项标记为 resolved；当前实现不会自动修改页面置信度或回退定义。

### 审查队列查询

审查队列按优先级排序（P1 > P2 > P3），同优先级按创建时间排序。

## 校准工作流

`Calibrate()` 对阈值做网格搜索：

1. 读取人工标注样本 `{statement_id, text, source_texts, human_label}`
2. 遍历 `jaccard_direct_quote`、`jaccard_paraphrase`、`cosine_paraphrase` 组合（`cosine_source` 固定 0.35）
3. 以排序误差加权选择最优阈值（210 组）
4. 计算混淆矩阵并保存到 `wiki_calibration`
5. 返回阈值、`false_degradation_rate`、`miss_rate`、`misclassified`

`wiki_calibration_retrigger_pct` 目前只是配置项，代码不会自动触发重新校准。

## RAG 集成

| 集成点 | 方向 | 说明 |
|--------|------|------|
| 源文档 → Wiki | RAG → Wiki | Wiki 摄取读取该 source URI 的 RAG chunks |
| Wiki 查询 → RAG | Wiki → RAG | 置信度不足时退回 RAG 搜索 |
| RAG chunk 更新 → Wiki | RAG → Wiki | chunk 更新触发相关声明重新验证 |
| 共享数据库 | 双向 | Wiki 表与 RAG catalog 同在 `rag_catalog.db` |

## 数据库表

| 表名 | 用途 |
|------|------|
| `wiki_pages` | Wiki 页面 |
| `wiki_statements` | Wiki 声明（外键关联 wiki_pages） |
| `wiki_canonical_definitions` | 规范化定义（复合主键 page_id + term） |
| `wiki_dependency_graph` | 页面依赖关系图 |
| `wiki_review_queue` | 审查队列 |
| `wiki_calibration` | 校准历史记录 |

## CLI 命令参考

### wiki init

```bash
nexus wiki init <namespace>
```

### wiki ingest

```bash
nexus wiki ingest <source_path> --namespace <ns> --type <page_type>
```

- `--namespace` / `-n`：RAG 命名空间（默认 `default`）
- `--type` / `-t`：页面类型（`entity` / `concept` / `overview` / `source_summary`）

### wiki query

```bash
nexus wiki query "<question>" --namespace <ns> --rag-fallback
```

- `--namespace` / `-n`：RAG 命名空间
- `--rag-fallback` / `-r`：强制使用 RAG 回退
- `--top-k` / `-k`：结果数量（默认 5）

### wiki lint

```bash
nexus wiki lint --namespace <ns>
```

### wiki review list / resolve / process

```bash
nexus wiki review list --status pending --limit 20
nexus wiki review resolve <item_id>
nexus wiki review process
```

### wiki stats / backfill / full-check

```bash
nexus wiki stats --namespace <ns>
nexus wiki backfill --namespace <ns>
nexus wiki full-check --namespace <ns>
```

### wiki calibrate

```bash
nexus wiki calibrate <sample_file.json>
```

样本文件格式：
```json
[
  {
    "statement_id": "stmt_001",
    "text": "声明文本...",
    "source_texts": ["源 chunk 文本..."],
    "human_label": "direct_quote"
  }
]
```

## API 端点参考

基础路径：`/api/wiki`

| 方法 | 端点 | 说明 |
|------|------|------|
| `GET` | `/stats?namespace=<ns>` | 获取 Wiki 健康统计 |
| `GET` | `/pages?namespace=<ns>&limit=100` | 列出 Wiki 页面 |
| `GET` | `/pages/{page_id}` | 获取单个页面详情（含 statements） |
| `DELETE` | `/pages/{page_id}` | 删除 Wiki 页面 |
| `POST` | `/query` | 查询 Wiki（body: `{question, namespace, force_rag}`） |
| `POST` | `/ingest` | 摄取文本到 Wiki（body: `{source_text, source_uri, namespace, page_type}`） |
| `POST` | `/ingest/file` | 上传文件摄取到 Wiki（multipart form） |
| `POST` | `/lint?namespace=<ns>` | 运行健康检查 |
| `GET` | `/review?status=<status>&limit=50` | 列出审查队列 |
| `POST` | `/review/resolve` | 解决审查项（body: `{item_id}`） |
| `POST` | `/review/process` | 处理超期审查项 |
| `POST` | `/backfill` | 从 RAG 文档重建 Wiki |
| `GET` | `/calibration` | 获取最新校准状态 |

## 相关文档

- [RAG 系统](RAG-System.md) - Wiki 系统的底层 RAG 基础设施
- [Memory 系统](Memory-System.md) - 对话记忆管理
- [Configuration](Configuration.md) - Wiki 相关配置项
