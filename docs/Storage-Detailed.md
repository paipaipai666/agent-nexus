> 中文版（暂无英文版）

# 💾 Storage 模块（详细版）

## 概述

- **Storage** 模块：SQLite 存储抽象层，覆盖对话记忆、会话版本、长期记忆向量和 RAG 目录/向量。
- 向量直接存放在 SQLite 的 BLOB 列中，由 Go 代码在进程内计算余弦相似度。

## 核心文件

| 文件 | 职责 |
| --- | --- |
| `store.go` | `OpenMemory` / `OpenCatalog`，SQLite 连接与 schema 初始化 |
| `schema.go` | 记忆、目录、Wiki 的建表语句 |
| `version.go` | 会话检查点、消息日志、undo/redo |
| `sessions.go` | 工作区会话查询与预览 |
| `timeline.go` | 会话事件时间线 |
| `collaboration.go` | 协作消息 |

## 数据库路径

默认根目录为 `~/.agentnexus`，可用 `AGENTNEXUS_HOME` 覆盖。

| 配置键 | 默认路径 | 内容 |
| --- | --- | --- |
| `memory_db_path` | `~/.agentnexus/memory.db` | STM 快照、LTM、pending、会话、待办、时间线 |
| `rag_catalog_db_path` | `~/.agentnexus/rag_catalog.db` | 知识库目录、文档/块、向量、摄入运行、Wiki |
| `traces_dir` | `~/.agentnexus/traces` | trace 与评估报告 |
| `chroma_persist_dir` | `~/.agentnexus/chroma` | 兼容配置键；当前仅用于推导卸载/历史文件的父目录 |

## 连接参数

`store.open()` 使用 `modernc.org/sqlite`（纯 Go，无 CGO）：

- `PRAGMA journal_mode=WAL`
- `PRAGMA busy_timeout=5000`
- `SetMaxOpenConns(1)`
- Catalog 额外开启 `PRAGMA foreign_keys=ON`

## 主要表

### `memory.db`

| 表 | 用途 |
| --- | --- |
| `long_term_memories` | LTM 正文、类别、importance、访问计数、superseded_by |
| `memory_embeddings` | memory_id → `[]float32` 小端 BLOB |
| `pending_memories` | 反思提案隔离区 |
| `conversation_checkpoints` | 线性检查点链 |
| `conversation_sessions` | 工作区、profile、head 指针、token 统计 |
| `conversation_messages` | 完整消息日志 |
| `conversation_redo` | redo 栈 |
| `session_todos` | 会话待办 |
| `session_events` | 事件时间线 |
| `context_snapshots` | 上下文快照 |
| `collaboration_messages` | 协作消息 |

### `rag_catalog.db`

| 表 | 用途 |
| --- | --- |
| `knowledge_bases` | namespace → collection 映射 |
| `source_documents` | 文档原文、索引文本、稀疏文本、section |
| `document_chunks` | 块文本、元数据、页码、section |
| `go_vectors` | `(collection, id)` 主键，embedding BLOB |
| `ingestion_runs` | 摄入运行状态 |
| `kb_content_revisions` | 内容修订记录 |
| `kb_deletion_log` | 删除失败重试日志 |
| `wiki_*` | Wiki 页面、声明、定义、依赖、审查、校准 |

## 向量存储

`rag.Catalog.UpsertVector()` 把 `[]float32` 按小端写入 `go_vectors.embedding`；`QueryVectors()` 扫描同一 collection 的向量并计算余弦相似度。LTM 使用相同编码方式，表为 `memory_embeddings`。

## 模块依赖关系

```
store (SQLite)
    ├── memory.LongTerm ── memory_embeddings
    ├── store.VersionManager ── conversation_*
    ├── rag.Catalog ── go_vectors / document_chunks
    └── wiki.Store ── wiki_*（与 RAG 目录同库）
```
