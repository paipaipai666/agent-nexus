> 中文版（暂无英文版）

# 💾 Storage 模块（详细版）

## 概述

- **Storage** 模块：SQLite 存储抽象层，覆盖对话记忆、会话版本与长期记忆。

## 核心文件

| 文件 | 职责 |
| --- | --- |
| `store.go` | `OpenMemory`，SQLite 连接与 schema 初始化 |
| `schema.go` | 记忆、会话与协作的建表语句 |
| `version.go` | 会话检查点、消息日志、undo/redo |
| `sessions.go` | 工作区会话查询与预览 |
| `timeline.go` | 会话事件时间线 |
| `collaboration.go` | 协作消息 |
| `legacy_cleanup.go` | 启动时清理历史遗留数据 |

## 数据库路径

默认根目录为 `~/.agentnexus`，可用 `AGENTNEXUS_HOME` 覆盖；`data_dir` 可把数据根目录指向别处。

| 配置键 | 默认路径 | 内容 |
| --- | --- | --- |
| `data_dir` | `~/.agentnexus` | 数据根目录，卸载文件与历史归档的父目录 |
| `memory_db_path` | `~/.agentnexus/memory.db` | STM 快照、LTM、pending、会话、待办、时间线 |
| `traces_dir` | `~/.agentnexus/traces` | trace 与评估报告 |

## 连接参数

`store.open()` 使用 `modernc.org/sqlite`（纯 Go，无 CGO）：

- `PRAGMA journal_mode=WAL`
- `PRAGMA busy_timeout=5000`
- `SetMaxOpenConns(1)`

## 主要表

### `memory.db`

| 表 | 用途 |
| --- | --- |
| `long_term_memories` | LTM 正文、类别、importance、访问计数、superseded_by |
| `pending_memories` | 反思提案隔离区 |
| `conversation_checkpoints` | 线性检查点链 |
| `conversation_sessions` | 工作区、profile、head 指针、token 统计 |
| `conversation_messages` | 完整消息日志 |
| `conversation_redo` | redo 栈 |
| `session_todos` | 会话待办 |
| `session_events` | 事件时间线 |
| `context_snapshots` | 上下文快照 |
| `collaboration_messages` | 协作消息 |

## 模块依赖关系

```
store (SQLite)
    ├── memory.LongTerm ── long_term_memories / pending_memories
    └── store.VersionManager ── conversation_*
```
