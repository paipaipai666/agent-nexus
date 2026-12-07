> **[中文](App-Runtime.md) | [English](App-Runtime.en.md)**

# 🧩 应用运行时 (App Runtime)

## 概述

`app.Runtime` 是 AgentNexus 的**统一组装层**，负责把配置、SQLite 存储、RAG、Wiki、Skill、钩子、MCP、评估与会话生命周期组装成一个应用实例。CLI、TUI、Server 和桌面端后端都从这一个 Runtime 读取依赖。

**文件**：`go/internal/app/runtime.go`

**设计原则**：

- 显式依赖：`Runtime` 以导出字段持有各服务，`Session` 持有单个会话的 Agent、记忆、版本管理、待办和工具包。
- 构造期失败即返回：`NewRuntime` 在打开数据库或构建服务失败时立即关闭已打开的资源并返回错误。
- 会话延迟创建：Runtime 启动时不创建 Agent；`CreateSession` / `RestoreSession` 才为具体工作区装配工具、记忆和 Agent。

## 核心类型

```go
type Runtime struct {
    Config        *config.Config
    MemoryStore   *store.MemoryStore
    Catalog       *store.CatalogStore
    AuthToken     string
    StartTime     time.Time
    Sessions      map[string]*Session
    mu            sync.RWMutex
    Audit         []tools.AuditEntry
    Shutdown      func()
    RAG           *rag.Service
    Wiki          *wiki.Service
    Skills        *skills.Service
    Hooks         *hooks.Manager
    MCP           *mcp.Manager
    Eval          *eval.Service
    ReflectionLLM func(prompt string) (string, error)
    // 私有字段：subagents、subagentSem、confirmations、ltm 等
}
```

`Session` 的关键字段：

```go
type Session struct {
    ID        string
    Workspace string
    Skill     string
    Profile   string
    Version   *store.VersionManager
    Agent     *agent.Agent
    Memory    *memory.Manager
    Todo      *tools.TodoList
    Toolkit   *tools.Toolkit
    PlanMode  bool
    // 私有字段：running、cancel、lastRunID、submissions、emit 等
}
```

## 组装流程：NewRuntime

`app.NewRuntime(cfg)` 按以下顺序构建全局服务：

| 步骤 | 操作 | 说明 |
|------|------|------|
| 1 | 打开记忆库 | `store.OpenMemory(cfg.MemoryDBPath)` |
| 2 | 打开 RAG 目录库 | `store.OpenCatalog(cfg.RAGCatalogDBPath)`；失败时关闭记忆库 |
| 3 | 构建 RAG | `rag.NewCatalog` → `rag.NewEmbedder` → `rag.NewService`；注入 `agent.NewLLMClient`、重排器与查询增强开关 |
| 4 | 构建 Wiki | `wiki.NewStore` + `wiki.NewService`，共享 RAG 目录与嵌入器 |
| 5 | 构建 Skill | `skills.FromConfig(home, cfg.ExtensionsDirs, cwd, cfg.SkillsDefaultNamespace)` + `skills.NewService` |
| 6 | 构建钩子 | `hooks.NewManager(cfg, home, cwd)` |
| 7 | 构建 MCP | `mcp.NewManager(cfg)`；启动由入口层调用 `runtime.MCP.Start()` |
| 8 | 构建评估 | `eval.NewService(cfg.TracesDir, nil, judgeFn)`，并把 `runtime.evalRunner` 装上 |
| 9 | 初始化字段 | `Sessions`、审计、子代理映射、确认通道、子代理并发信号量 |
| 10 | 返回 | `*app.Runtime` |

`NewRuntime` 不启动 MCP，也不创建任何会话。`nexus serve` 与 TUI 在拿到 Runtime 后显式调用 `MCP.Start()`。

## 会话组装：CreateSession

`Runtime.CreateSession(skill, profile, workspace)` 为单个工作区创建会话：

| 步骤 | 操作 | 说明 |
|------|------|------|
| 1 | 规整工作区 | 空值回退到 `os.Getwd()`，校验目录并调用 `store.NormalizeWorkspace` |
| 2 | 生成会话 ID | `store.NewSessionID()` |
| 3 | 校验 Skill | 指定 Skill 不存在时返回错误 |
| 4 | 版本管理 | `store.NewVersionManager(memoryStore, sessionID, workspace, profile)` |
| 5 | 会话待办 | `tools.NewTodoList(memoryStore.DB, sessionID)` |
| 6 | LLM 客户端 | `agent.NewLLMClient(cfg)`：解析活动模型，检测/缓存能力 |
| 7 | 记忆 | `memory.NewShortTerm` + `memory.NewLongTerm` + `memory.NewManager` |
| 8 | 工具注册表 | `tools.NewRegistry`，设置 HITL approver；`tools.NewToolkit` 注入 Todo/Memory/RAG |
| 9 | 注册工具 | `RegisterCoreTools` → `RegisterWebTools` → `MCP.RegisterTools` → `registerSubagentTool` |
| 10 | 创建 Agent | `agent.New(cfg, client, registry, workspace)`，并连接 Todo、Memory、Hooks、确认/计划回调与上下文记录器 |
| 11 | 注入上下文 | MCP 实时上下文 provider、Skill 上下文、计划模式回调、审计统计 |
| 12 | Skill 路由 | 若启用自动路由，注册 `SkillRouter` 闭包（分数与 margin 门槛） |
| 13 | 缓存上限 | 记录 `client.Caps.MaxContextTokens` 到 `session.ctxMax` |

`RestoreSession(sessionID, workspace)` 对已存在的内存会话直接返回；否则校验数据库中的会话，恢复工作区与 profile 后走同一套 `initializeSession`。

## 生命周期

```go
runtime, err := app.NewRuntime(cfg)
if err != nil { ... }
defer runtime.Close()

session, err := runtime.CreateSession("", "tui", workspace)
```

`Runtime.Close()`：

1. 遍历 `Sessions`，关闭每个会话的 `memory.Manager`；
2. 关闭 `MCP`；
3. 关闭 `MemoryStore` 与 `Catalog`。

CLI/TUI 与 Server 都在退出路径显式调用 `Close()`。`Runtime` 没有上下文管理器语义，也不使用资源栈。

## 模块边界

Go 版本直接以包为边界。概念上的六个模块映射到包，由 `app.Runtime` 持有：

| 概念模块 | Go 包 | Runtime 字段 |
|------|------|------|
| agent | `internal/agent`, `internal/agents` | `Session.Agent` |
| short_term / long_term | `internal/memory` | `Session.Memory` |
| RAG / knowledge | `internal/rag`, `internal/store` | `RAG`, `Catalog` |
| wiki | `internal/wiki` | `Wiki` |
| evaluation | `internal/eval` | `Eval` |
| observability | `internal/trace`, `internal/observability` | Agent 内置 Tracer、`Audit`、Hooks |

`config.ModulesConfig` 仍保留 `agent`、`short_term`、`long_term`、`wiki`、`evaluation`、`observability` 的选择字段，用于配置兼容与 `wiki_enabled` 映射；当前 Go Runtime 直接构造各服务，不会因这些字段跳过服务构造。

## 会话与记忆

**历史会话**：`Runtime.RecentSessions(limit, offset, query)` 从 `MemoryStore` 读取跨工作区的最近会话；`RestoreSession` 按需恢复单个会话。

**短期记忆**：`memory.NewShortTerm(50, 0, "")` 创建，由 `memory.Manager` 在每轮 `InitSession` / `MaybeCompact` 中维护。版本管理独立保存消息与 checkpoint。

**长期记忆**：`memory.NewLongTerm` 绑定 `memory.db` 与 RAG 嵌入器；`Runtime.LongTermMemory()` 懒加载共享实例。

## 使用方式

### CLI / TUI

```go
runtime, err := app.NewRuntime(cfg)
if err != nil {
    return err
}
defer runtime.Close()
if runtime.MCP != nil {
    runtime.MCP.Start()
}
session, err := runtime.CreateSession("", "", workspace)
```

### Server

`nexus serve` 默认监听 `127.0.0.1:18765`，可用 `--host`、`--port` 覆盖；默认生成一次性 WebSocket 鉴权 token，`--no-auth` 关闭 WebSocket token 校验。Server 按请求调用 `Runtime.CreateSession` / `RestoreSession`。

## 与其他模块的关系

| 模块 | 关系 |
|------|------|
| `config` | `Config` 提供模型、路径、MCP、Skill、RAG、Wiki、Persona 等设置 |
| `store` | `MemoryStore` 与 `Catalog` 是所有会话、版本、向量与 Wiki 表的 SQLite 基础 |
| `agent` / `agents` | 会话级 `agent.Agent` 驱动 FSM 执行循环 |
| `tools` | 每个会话一个 `Registry` 与 `Toolkit`，委托 `SessionTodoList` 和记忆工具 |
| `memory` | 会话级 `memory.Manager`；长期记忆与 RAG 嵌入器共享 |
| `rag` / `wiki` | Runtime 级服务，供知识库、Wiki 与 `kb_search` 使用 |
| `skills` | Runtime 级 Registry/Service，向 Agent 提供 Skill 上下文与自动路由 |
| `hooks` | Runtime 级命令钩子管理器，Agent 在关键事件调用 |
| `mcp` | Runtime 级 MCP 管理器，向每个会话注册外部工具 |
| `eval` | Runtime 级评估服务，`evalRunner` 使用临时会话执行任务 |