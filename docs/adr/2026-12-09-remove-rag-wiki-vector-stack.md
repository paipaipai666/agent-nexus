# 移除 RAG、Wiki 与向量检索栈

- 日期：2026-12-09
- 状态：已采纳
- 分支：`paipaipai666/chore-remove-rag-wiki`

## 背景

项目原本不依赖 ChromaDB。"Chroma" 只以遗留命名存在：配置项 `chroma_persist_dir`、
`long_term_memories.chroma_id` 列，以及文档与历史记录中的文字。真正的向量能力是自研的：

- `go/internal/rag`：BERT embedder、safetensors 加载、sentencepiece reranker、
  SQLite `go_vectors` 表与余弦相似度、BM25 + RRF 混合检索、分块与查询扩展。
- `go/internal/wiki`：依赖 `rag.Service` 与 `rag.Embedder` 做机械校验与置信度路由。
- `go/internal/memory`：长期记忆 `memory_embeddings` 表 + 余弦相似度检索。
- `go/internal/eval`：BEIR / RGB / MultiHop 检索基准与 RAG 评测数据集。
- Go 直接依赖 `github.com/sugarme/tokenizer`、`github.com/tggo/goSentencePiece`。

验收要求：仓库内不得再存在任何 ChromaDB、embedding、向量检索相关依赖与实现。

## 决策

1. **长期记忆检索整体移除**，不引入替代方案（不保留词法回退、不引入 FTS5）。
   检索能力后续重新设计。记忆保留写入、驱逐、过期清理、`ListRecent`、pending 审批与统计。
2. **旧数据尽量删除**：删除 `rag_catalog.db` 与 `chroma/` 目录，`memory.db` 中删除
   `memory_embeddings` 表、`idx_ltm_chroma_id` 索引与 `chroma_id` 列；记忆正文保留。
3. **配置改为显式 `data_dir`**，不兼容读取旧的 `chroma_persist_dir`。工具结果卸载与
   history 归档改挂 `data_dir`，默认值与原 `filepath.Dir(chroma_persist_dir)` 一致；
   `memory_db_path` 与 `traces_dir` 的默认值也由 `data_dir` 派生。
4. **RAG 评测一并删除**：检索基准、RAG 评测数据集、相关命令与路由，以及 RAG judge 提示词。
5. **历史记录保留**：`CHANGELOG.md`、`log/`、`.audit/`、`.codegraph/`、`.benchmarks/` 与
   `docs/` 下的历史提案、计划、验证记录不改写；仓库门禁对这些路径放行。
6. **接口直接删除，不留兼容层**：KB / Wiki 的 HTTP 路由、CLI 子命令、TUI 命令与
   `kb_search`、`memory_search` 工具全部移除。

## 删除清单（不可逆）

| 对象 | 动作 |
| --- | --- |
| `~/.agentnexus/rag_catalog.db`（含 `-wal`、`-shm`） | 删除文件 |
| `~/.agentnexus/chroma/` | 删除目录（若存在） |
| `memory.db` → `memory_embeddings` | `DROP TABLE` |
| `memory.db` → `idx_ltm_chroma_id` | `DROP INDEX` |
| `memory.db` → `long_term_memories.chroma_id` | `ALTER TABLE ... DROP COLUMN` |
| `memory.db` → `long_term_memories.embedding_synced` | `ALTER TABLE ... DROP COLUMN` |
| `memory.db` → `long_term_memories` 正文 | 保留 |

清理在 `NewRuntime` 启动时执行，幂等；`memory.db` 侧由 schema 版本 4 的迁移完成。
清理失败（例如文件被其他进程占用）不阻塞启动，下次启动重试。**代码可回滚，数据不可回滚**，
因此数据清理单独成 commit。清理只针对默认位置；自定义过 `rag_catalog_db_path` 的旧文件不会被触碰。

## 影响

- 代理不再自动注入"相关历史记忆"（`Manager.InitSession` 的记忆块移除）。
- 记忆去重不再做相似度判重，仅保留 `Save` 中按 `content + category` 的精确判重。
- `memory_search` 工具、`POST /api/memory/search`、TUI `/memory search`、桌面端记忆搜索框移除。
- 自定义过 `chroma_persist_dir` 的用户，其卸载与 history 归档目录会回到默认 `data_dir`。
- 依赖图收敛：`go mod tidy` 后 tokenizer / sentencepiece 及其传递依赖消失。

## 后续

记忆检索由后续设计重新实现；本记录不预设方案。
