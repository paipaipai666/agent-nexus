> 中文版（暂无英文版）

# 🌐 Server + Services 模块（详细版）

## 概述

- **Server**：基于 Go `net/http` 的 HTTP/WebSocket API，供 Electron 桌面端与外部客户端使用，入口为 `go/internal/server`。
- **Services**：CLI、TUI、Server 共享的服务集合，由 `app.Runtime`（`go/internal/app/runtime.go`）统一装配。没有聚合所有服务的容器类型；各领域服务以独立包存在，由 Runtime 持有。

## Server 模块

### 架构

```text
┌─────────────────────────────────────────────────────────────┐
│                  net/http Server (go/internal/server)        │
│  ServeMux 方法路由 + CORS（localhost / 127.0.0.1）           │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐     │
│  │ REST API │  │ WebSocket│  │ 健康检查 │  │ 会话恢复 │     │
│  │ /api/*   │  │ /api/ws  │  │ /alive   │  │ recovery │     │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘     │
└─────────────────────────────────────────────────────────────┘
                              │
                        app.Runtime
```

`nexus serve` 的启动流程（`go/internal/cli/serve.go`）：

1. `config.Load()` 读取配置；
2. `app.NewRuntime(cfg)` 打开 SQLite、RAG、Wiki、Skills、Hooks、MCP、Eval；
3. 标记中断的 KB 摄取任务，启动 MCP 管理器；
4. `server.New(runtime, host, port, token)` 构建 handler；
5. 向 stdout 打印一行就绪 JSON：`{"status":"ready","port":<port>,"auth_token":<token|null>}`；
6. `http.Server.ListenAndServe()`。

`POST /api/runtime/shutdown` 先取消所有运行，再经 `SetShutdown` 回调关闭 HTTP 服务。

### 监听地址与参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--host` | `127.0.0.1` | 监听地址；默认仅本机可访问 |
| `--port` | `18765` | 监听端口 |
| `--no-auth` | `false` | 关闭 WebSocket 鉴权；REST 端点本就不校验 token |

### 鉴权与 CORS

- 未指定 `--no-auth` 时，`serve` 生成 32 字节随机 token（base64url），通过启动 JSON 的 `auth_token` 交给桌面端。
- **只有 WebSocket** 校验 `api_key` 查询参数；token 不匹配返回 401。REST 路由没有 bearer token 校验，安全性依赖默认绑定 `127.0.0.1` 与操作系统账户边界。
- CORS 允许 `http://localhost*` 与 `http://127.0.0.1*` 来源，允许 `Authorization` 头与 credentials；其他 Origin 不返回 CORS 头。`OPTIONS` 预检直接返回 204。

### 健康检查

- `GET /alive`：无条件返回 `{"status":"alive"}`，用于存活探测。
- `GET /health`：调用 `Runtime.Health()`，聚合 `llm`、`memory`、`traces_dir`、`disk_space`、`mcp`、`shell_sandbox` 六项检查与 `uptime_seconds`。任一项降级时整体 `status = degraded`，HTTP 返回 503；全部正常返回 200。

### API 路由

路由使用 Go 1.22+ 的 `"METHOD /path/{param}"` 模式注册，集中定义在 `server.go` 的 `Handler()`，领域 handler 分散在同包文件中。

| 路由组 | 代表端点 | 说明 |
| --- | --- | --- |
| 系统 | `GET /alive`、`GET /health`、`GET /api/runtime/status`、`POST /api/runtime/shutdown` | 存活/就绪、运行时状态、关闭 |
| 会话与聊天 | `POST /api/session`、`POST /api/chat`、`POST /api/session/restore`、`GET /api/sessions`、`DELETE /api/sessions`、`GET /api/sessions/recent`、`GET /api/session/{sid}` | 创建、恢复、列出、删除会话；同步执行一轮对话 |
| 运行控制 | `POST /api/chat/cancel`、`POST /api/chat/confirm`、`POST /api/chat/{runID}/cancel`、`POST /api/chat/{runID}/confirm`、`GET /api/chat/{runID}/snapshot`、`POST /api/chat/{runID}/retry-save` | 取消、HITL 确认、token 快照、保存重试 |
| 恢复与提交回执 | `GET /api/session/{sid}/recovery`、`GET /api/sessions/{sid}/run-snapshot`、`GET /api/session/{sid}/submissions/{clientMessageID}`、`POST /api/session/{sid}/submissions/{clientMessageID}/cancel` | 运行恢复信息、幂等提交回执与取消 |
| 会话状态 | `GET /api/session/{sid}/events`、`GET /api/session/{sid}/context/{runID}/{stepID}`、`GET /api/session/{sid}/context-steps/{runID}`、`GET /api/session/{sid}/checkpoints`、`GET /api/session/{sid}/todos`、`POST /api/session/{sid}/plan-mode`、`POST /api/session/{sid}/thinking-effort` | 时间线事件、上下文快照、检查点、todo、计划模式、推理强度 |
| 子代理 | `GET /api/session/{sid}/subagents`、`GET / POST /api/session/{sid}/subagents/{subagentID}/messages`、`POST /api/session/{sid}/subagents/{subagentID}/cancel` | 子代理状态、协作消息、取消 |
| 记忆 | `GET /api/memory/long`、`POST /api/memory/search`、`DELETE /api/memory/clear`、`DELETE /api/memory/{memoryID}`、`GET /api/memory/short`、`POST /api/memory/short/clear`、`GET /api/memory/short/history`、`GET /api/memory/pending`、`GET /api/memory/stats`、`POST /api/memory/pending/{pendingID}/approve`、`POST /api/memory/pending/{pendingID}/reject`、`POST /api/memory/reflect` | 长/短期记忆、待审记忆、反思 |
| 可观测性 | `GET /api/stats`、`GET /api/logs`、`GET /api/logs/{traceID}`、`GET /api/audit`、`GET /api/alerts`、`GET /api/alerts/rules` | 统计、Trace、审计、告警 |
| 配置与版本 | `GET / PUT /api/config`、`GET / PUT /api/config/llm/providers`、`POST /api/config/llm/active`、`GET /api/config/llm/capabilities`、`POST /api/config/llm/capabilities/refresh`、`PUT /api/config/persona`、`GET /api/config/extensions`、`POST /api/config/llm/discover`、`GET /api/version/status`、`GET /api/version/log`、`POST /api/version/{undo,redo,reset,jump,compact}` | 配置读写、Provider 管理、版本历史 |
| 知识库 | `GET /api/kb/models`、`POST /api/kb/models/{kind}/prepare`、`GET / POST /api/kb/documents`、`POST /api/kb/search`、`GET /api/kb/documents/runs`、`GET /api/kb/documents/runs/{runID}`、`DELETE /api/kb/documents/{docID}`、`GET /api/kb/documents/deletions`、`POST /api/kb/documents/deletions/{logID}/retry`、`POST /api/kb/documents/deletions/{logID}/rollback` | 嵌入/重排模型、文档摄取与删除、检索 |
| Wiki | `GET /api/wiki/stats`、`GET /api/wiki/pages`、`GET / DELETE /api/wiki/pages/{pageID}`、`POST /api/wiki/query`、`POST /api/wiki/ingest`、`POST /api/wiki/ingest/file`、`POST /api/wiki/lint`、`GET /api/wiki/review`、`POST /api/wiki/review/{resolve,process}`、`POST /api/wiki/backfill`、`GET /api/wiki/calibration` | 混合 Wiki + RAG：查询、摄取、lint、审核、回填、校准 |
| Skills | `GET /api/skills`、`GET /api/skills/status`、`POST /api/skills/reset`、`POST /api/skills/use`、`POST /api/skills/validate`、`POST /api/skills/bulk-toggle`、`POST /api/skills/recommend`、`POST /api/skills/refresh`、`GET /api/skills/recommend`、`GET /api/skills/context`、`GET /api/skills/{skillID}`、`POST /api/skills/{skillID}/{use,validate,enable,disable}` | 技能发现、路由、启停、推荐 |
| MCP | `GET /api/mcp/status`、`GET /api/mcp/tools`、`GET /api/mcp/resources`、`GET /api/mcp/prompts`、`GET /api/mcp/failures`、`POST /api/mcp/retry`、`POST /api/mcp/reload`、`POST /api/mcp/{serverName}/{enable,disable}`、`GET /api/mcp/{serverName}/resources/read`、`POST /api/mcp/{serverName}/prompts/{promptName}` | MCP 状态、工具/资源/提示、失败重试、启停 |
| Eval | `GET /api/eval/datasets`、`POST /api/eval/run`、`GET /api/eval/reports`、`POST /api/eval/compare`、`GET /api/eval/tasks`、`GET /api/eval/tasks/validate`、`GET /api/eval/tasks/{taskID}`、`POST /api/eval/tasks/{taskID}/run`、`GET /api/eval/suites`、`GET /api/eval/suites/{suiteName}`、`GET / POST /api/eval/suites/{suiteName}/baseline`、`POST /api/eval/suites/{suiteName}/{run,compare}`、`GET /api/eval/stats`、`GET /api/eval/benchmark/suites`、`POST /api/eval/benchmark/run`、`GET /api/eval/benchmark/reports` | 数据集、任务、套件、基线、基准报告 |
| Hooks | `GET /api/hooks`、`POST /api/hooks/trust` | 钩子发现、journal、信任指纹批准/吊销 |
| WebSocket | `GET /api/ws/agent/{sid}` | 实时事件、发消息、取消、HITL 确认 |

### 请求处理约定

- 成功响应为 JSON；错误统一为 `{"error":{"code":"...","message":"..."}}`。
- 请求体通过 `json.Decoder` 解析；`POST /api/chat` 为同步调用，直接返回 `run_id`、`answer`、`status`。流式过程由 WebSocket 推送。
- 未配置 LLM Provider 时，`POST /api/chat` 返回 409 `provider_not_configured`。
- 分页参数辅助函数 `ParsePageParams` 将 `limit` 限制在 100；部分列表端点（如 `/api/logs`）只返回最近 50 条 trace。
- 配置通过 `PUT /api/config` 修改时，`shell_blacklist` 被显式拒绝（403）；其他字段按 yaml 字段名匹配写入。API 返回的 `api_key` 字段用 `****` 遮蔽。

### WebSocket 协议

连接：`GET /api/ws/agent/{sid}?api_key=<token>`。支持 `resumeEventsFrom` 与 `resumeRunId` 查询参数，先从 `session_events` 重放事件。

客户端消息：

| `type` | 字段 | 行为 |
| --- | --- | --- |
| `ping` | — | 返回 `pong` |
| `cancel` | `run_id`（可选） | 取消指定运行或当前会话运行 |
| `confirm` | `confirmation_id`、`run_id`、`approved` | 处理 HITL 确认 |
| `send_message` | `content`、`client_message_id`、`attachments` | 启动一轮运行；会话忙碌时返回 `submission_rejected`（`busy`），提交 ID 冲突返回 `submission_conflict` |

服务端推送 `message_ack`、`run_started`、`tool_call`/`tool_start`、`tool_result`/`tool_done`、`token`、`reasoning`、`thinking`、`answer`、`error` 等事件，均带 `run_id`、`session_id`、`seq`。

## Services 模块

### 运行时容器

`app.Runtime` 是 Server、TUI、CLI 共享的服务容器：

| 字段 | 类型 | 职责 |
| --- | --- | --- |
| `Config` | `*config.Config` | 配置快照 |
| `MemoryStore` | `*store.MemoryStore` | SQLite：会话、事件、快照、记忆 |
| `Catalog` | `*store.CatalogStore` | RAG/Wiki 目录库 |
| `Sessions` | `map[string]*Session` | 活跃会话 |
| `Audit` | `[]tools.AuditEntry` | 内存审计环形缓冲（上限 10000 条） |
| `RAG` | `*rag.Service` | 知识库检索 |
| `Wiki` | `*wiki.Service` | Wiki 页面与审核 |
| `Skills` | `*skills.Service` | 技能注册与当前路由 |
| `Hooks` | `*hooks.Manager` | 钩子发现、信任、journal |
| `MCP` | `*mcp.Manager` | MCP 服务器生命周期 |
| `Eval` | `*eval.Service` | 任务、套件、基线、报告 |
| `subagents` / `subagentSem` | map / 信号量 | 子代理状态与并发上限（4） |
| `confirmations` | map | 待处理 HITL 确认 |

### Session

每个会话持有独立的 `agent.Agent`、`memory.Manager`、`store.VersionManager`、`tools.Toolkit`、`TodoList` 与运行状态（`running`、`cancel`、`lastRunID`、恢复记录、提交回执）。核心操作：

- `RunTurn(...)`：准备附件、认领 `client_message_id`、执行 agent、持久化消息与事件、生成 recovery；
- `CancelRun()` / `ClaimSubmission()` / `SubmissionReceipt()` / `RetrySave()`；
- `PlanModeEnabled()` / `SetPlanMode()`、`ThinkingEffort`；
- `TokenSnapshot()` 与 `Recovery()` 供断线/重启恢复。

`Runtime.CancelRun(runID)` 按 `lastRunID` 找到会话并取消；`Runtime.RestoreSession(sessionID, workspace)` 从 SQLite 重建会话。

### 领域包

| 包 | 职责 |
| --- | --- |
| `go/internal/agent` | ReAct 循环、LLM 调用、工具执行、Trace span |
| `go/internal/agents` | 状态机、事件类型、运行上下文 |
| `go/internal/memory` | 短期/长期记忆、压缩、冲突判断 |
| `go/internal/skills` | 技能发现与路由 |
| `go/internal/hooks` | 钩子配置、信任、执行与 journal |
| `go/internal/mcp` | MCP 连接、工具导入、状态 |
| `go/internal/rag` / `go/internal/wiki` | 知识库与 Wiki |
| `go/internal/eval` | 评估任务、套件、基准、Trace 评估 |
| `go/internal/tools` | 工具注册、治理、文件/Shell/检索工具 |
| `go/internal/observability` | 统计、审计、告警、漂移检测 |
| `go/internal/trace` | JSONL Trace 读写 |
| `go/internal/store` | SQLite schema 与查询 |

## 依赖关系

```text
nexus serve (cli/serve.go)
    └── server (net/http)
          ├── app.Runtime
          │     ├── store.MemoryStore / CatalogStore (SQLite)
          │     ├── agent.Agent ──► llm / tools / memory / hooks / trace
          │     ├── rag.Service ──► store + embedder
          │     ├── wiki.Service ──► store + rag
          │     ├── skills.Service
          │     ├── hooks.Manager
          │     ├── mcp.Manager
          │     └── eval.Service
          └── trace.ReadSpans / observability.ComputeStats / ReadAlerts
```

## 主要源码文件

| 文件 | 职责 |
| --- | --- |
| `go/internal/cli/serve.go` | `nexus serve` 命令、参数、token 生成、就绪输出 |
| `go/internal/server/server.go` | 路由注册、CORS、系统/会话/聊天 handler |
| `go/internal/server/routes_misc.go` | 配置、统计、日志、审计、告警、版本 handler |
| `go/internal/server/kb_routes.go` / `wiki_routes.go` / `skill_routes.go` | 对应领域路由 |
| `go/internal/server/mcp_routes.go` / `eval_routes.go` / `hook_routes.go` / `subagent_routes.go` | 对应领域路由 |
| `go/internal/server/ws.go` | WebSocket 升级与消息循环 |
| `go/internal/server/auth.go` | token 生成与存取 |
| `go/internal/app/runtime.go` | Runtime/Session 与所有共享服务装配 |