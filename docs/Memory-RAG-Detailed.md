> 中文版（暂无英文版）

# 🧠 Memory + RAG 模块（详细版）

## 概述

- **Memory** 模块：管理短期记忆 (STM)、长期记忆 (LTM)、项目记忆、会话版本控制、上下文压缩、反思提案、卸载、投影和提取。
- **RAG** 模块：实现文档摄入、分块、嵌入、混合检索、重排和评估。

两者都是原生 Go 实现，持久化使用 SQLite。

## Memory 模块架构

```
用户消息
    │
    ▼
┌─────────────────────────────────────────────────────────────┐
│                      MemoryManager                           │
│                                                              │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐   │
│  │ShortTerm │  │ LongTerm │  │ Project  │  │Compaction│   │
│  │  STM     │  │  LTM     │  │ Memory   │  │ Engine   │   │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘   │
│       │              │             │             │           │
│       ▼              ▼             ▼             ▼           │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐   │
│  │Extraction│  │Projection│  │ Offload  │  │Reflection│   │
│  │ 记忆提取 │  │ 投影裁剪 │  │ 大结果卸载│  │ 反思提案 │   │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘   │
└─────────────────────────────────────────────────────────────┘
```

### 核心结构与职责

| 文件 | 职责 |
| --- | --- |
| `manager.go` | `MemoryManager`：会话初始化、追加消息、卸载、异步提取、压缩入口 |
| `short_term.go` | STM：消息列表、token 估算、重要性评分、WAL 恢复 |
| `long_term.go` | LTM：SQLite 表、向量 BLOB、检索评分、TTL、驱逐、pending 队列 |
| `compaction_engine.go` | 压缩编排：断路器、Snip、微压缩、分段摘要、文件恢复 |
| `projection.go` | 读时投影：mild / aggressive 两种非破坏性裁剪 |
| `project.go` | 项目记忆：`.agentnexus/` 索引、memo、decisions、lessons、worklog |
| `conflict.go` | LLM 提取结果落库、PII 脱敏、语义去重 |
| `circuit_breaker.go` | 压缩失败退避与半开探测 |
| `extract.go` | 提取响应的 JSON 解析（支持 ```json 围栏） |

### 长期记忆类别

| 类别 | 说明 | 默认权重 | TTL |
| --- | --- | --- | --- |
| `fact` | 实体事实、结论 | 0.85 | 永久 |
| `preference` | 用户偏好、工具偏好 | 0.9 | 永久 |
| `note` | 任务进展、错误模式、对话上下文 | 0.7 | 90 天 |

旧类别（`entity_fact`、`conclusion`、`user_preference`、`tool_preference`、`task_progress`、`error_pattern`、`conversation`）在写入和检索时映射到上述三类。

### 上下文压缩策略

```
原始消息列表
    │
    ├── Snip
    │       └── 超过 14 条时保留最近 10 条
    │
    ├── 时间微压缩 / 消息微压缩
    │       └── 清除可恢复工具结果，保留最近 5 条
    │
    ├── LTM Drain
    │       └── importance ≥ 0.7 的消息先落库
    │
    ├── LLM 分段摘要
    │       └── 按 memory_index_segment_size 分段生成索引摘要
    │
    └── 读时投影
            └── 90% / 95% 阈值选择 mild / aggressive
```

压缩失败由断路器保护：连续 3 次失败后指数退避 30s→120s，半开探测成功才恢复。

### 会话版本控制

`store.VersionManager`（`go/internal/store/version.go`）提供：

- `Commit(question, answer, messageCount)` 写入 `conversation_checkpoints`
- `conversation_sessions.head_checkpoint_id` 指向当前 head
- `conversation_messages` 保存完整消息日志
- undo/redo 使用 `conversation_redo` 表，新 commit 清空 redo 栈

## RAG 模块架构

```
源文档 (PDF/MD/TXT/HTML/JSON/DOCX/XLSX)
    │
    ▼
┌─────────────────────────────────────────────────────────────┐
│                    Ingestion Pipeline                         │
│                                                              │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐   │
│  │ Loaders  │→│ Chunking │→│Embedding │→│ go_vectors│   │
│  │ 文档加载 │  │ 智能分块 │  │ 向量嵌入 │  │ SQLite   │   │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘   │
└─────────────────────────────────────────────────────────────┘

查询流程:
    │
    ▼
┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐
│ Query    │→│ Rewrite  │→│ Hybrid   │→│ Rerank   │
│ 查询入口 │  │ 查询改写 │  │ Dense+BM25│  │ 本地重排 │
└──────────┘  └──────────┘  └──────────┘  └──────────┘
```

### 文档加载器

`loaders.go` 通过扩展名选择加载方式：

| 格式 | 处理 |
| --- | --- |
| Markdown / TXT / 源码 | 文本清洗后按标题/空行分段 |
| HTML | 去除 script/style 标签，保留段落与标题换行 |
| JSON | 原文作为文本摄入 |
| PDF | 内置解析器提取文本 |
| DOCX | 解压 `word/document.xml`，按段落拼接 |
| XLSX | 解压工作表 XML，按工作表/行渲染 |

### 分块

`ChunkDocument()` 先生成 section，再对每个 section 调 `ChunkText()`：

| 策略 | 说明 |
| --- | --- |
| `recursive`（默认） | 按 `\n\n`、`\n`、中英文句读、空格逐级切分，再合并到目标大小 |
| `fixed` | 固定窗口 + 重叠 |
| `semantic` | 先按空行和代码块切成语义块，再合并 |

默认 512 字符、重叠 50。块元数据：`block_type`、`has_code`、`has_list`、`heading_depth`、`section_id`、`section_index`、`page_number`。

### 检索策略

| 策略 | 说明 |
| --- | --- |
| 稠密检索 | 本地 BERT 嵌入 + `go_vectors` 表余弦相似度 |
| 关键词检索 | Go BM25（字符 unigram/bigram + 英文词），每次查询对候选 chunk 构建 |
| 混合检索 | Reciprocal Rank Fusion（k=60）融合两路排名 |
| 查询改写 | LLM 将口语化查询改写为检索式 |
| 多查询 | 生成最多 `rag_multi_query_count` 个变体，分别检索后 RRF 融合 |
| HyDE | 生成假设文档并作为额外查询（权重 0.5） |
| 结构提升 | 代码块 +0.02、列表块 +0.015、标题块 +0.01（按深度衰减） |
| 上下文扩展 | 命中块前后各取 1 个同文档相邻块（`contextText`） |

### 重排序

| 方法 | 说明 |
| --- | --- |
| 本地 CrossEncoder | BAAI/bge-reranker-v2-m3，Go 实现 BERT 前向 + 分类头 |
| 不可用时 | 保留 RRF 混合排序，不报错 |

### 存储与目录

| 数据 | 位置 |
| --- | --- |
| 记忆与向量 | `memory.db`：`long_term_memories`、`memory_embeddings` |
| RAG 目录 | `rag_catalog.db`：`knowledge_bases`、`source_documents`、`document_chunks` |
| 向量 | `rag_catalog.db` 的 `go_vectors` 表 |
| 摄入运行记录 | `ingestion_runs`、`kb_deletion_log` |
| 卸载文件 | `<data-root>/offload/` |

## 模块依赖关系

```
app.Runtime
    ├── MemoryManager (memory)
    │     ├── ShortTerm
    │     ├── LongTerm ── memory.db
    │     ├── ProjectMemory ── .agentnexus/
    │     └── CompactionEngine
    ├── VersionManager (store) ── memory.db
    ├── RAG Service (rag)
    │     ├── Embedder (bert.go / embeddings.go)
    │     ├── Catalog ── rag_catalog.db (go_vectors)
    │     ├── BM25 / RRF (service.go)
    │     ├── Reranker (reranker.go)
    │     └── Loaders / Chunking
    └── Wiki Service (wiki) ── rag_catalog.db
```
