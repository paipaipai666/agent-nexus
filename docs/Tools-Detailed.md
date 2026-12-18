# 🔧 Tools 工具模块（详细版）

## 概述

`go/internal/tools` 负责工具注册、参数校验、限流、HITL、执行隔离与审计。Agent 通过 `Registry.InvokeContext` 调用内置工具和 MCP 工具。

## 调用流程

```text
InvokeContext(ctx, name, params, caller)
    ├─ 查注册表 ─────────── 不存在 → 错误
    ├─ RBAC ────────────── allowed_agents 不含 caller → 错误
    ├─ enabled ─────────── false → 错误
    ├─ Schema 校验 ─────── ValidateSchema 失败 → 错误
    ├─ 限流 ────────────── 60 秒滑动窗口超限 → 错误
    ├─ HITL ────────────── RequireHITL 且无通道/被拒绝 → [blocked]
    ├─ 执行 ────────────── goroutine + TimeoutSec，panic 转错误
    └─ 审计 ────────────── AuditEnabled 时追加 AuditEntry
```

## 核心类型

### ToolMeta

```go
type ToolMeta struct {
    Name            string
    Description     string
    ParamSchema     map[string]any
    AllowedAgents   []string
    RiskLevel       RiskLevel
    RequireHITL     bool
    TimeoutSec      int
    RateLimitPerMin int
    OutputSchema    map[string]any
    AuditEnabled    bool
    SourceType      string
    SourceID        string
    Enabled         bool
    Recoverable     bool
    ConcurrencySafe bool
    Lane            string
    ReadOnly        bool
}
```

`AllowedAgents` 为 nil 表示不限制，非 nil 空切片会拒绝所有调用方；`RiskLevel` 是 `low` / `medium` / `high` 元数据；`SourceType` 区分 `builtin` 与 `mcp`。`ReadOnly` 供计划模式拦截写入/执行类工具；`Recoverable`、`ConcurrencySafe`、`Lane`、`OutputSchema` 当前只作为元数据记录。

### RiskLevel

```go
type RiskLevel string

const (
    RiskLow    RiskLevel = "low"
    RiskMedium RiskLevel = "medium"
    RiskHigh   RiskLevel = "high"
)
```

### AuditEntry

见 [工具治理](Tool-Governance.md)：参数脱敏后截断，记录调用方、耗时、HITL 决策、Schema 结果、错误与风险级别。

### Toolkit

```go
type Toolkit struct {
    Config         *config.Config
    Workspace      string
    NonInteractive bool
    Todo           *TodoList
    Memory         *memory.Manager
    ExtraPaths     []string
}
```

工具函数是 `Toolkit` 的方法。`NonInteractive` 为 true 时，`file_write` 与 `shell_exec` 不要求 HITL。`Memory`、`Todo` 为空时，对应工具不注册。

## Registry

| 方法 | 职责 |
| --- | --- |
| `NewRegistry()` | 创建独立注册表 |
| `NewSessionRegistry()` | 创建仅记录审计元数据的会话注册表 |
| `NewChildRegistry()` | 创建独立工具清单并共用父会话的审计历史 |
| `SetApprovalHandler` | 注入能区分批准、拒绝、超时、取消和缺少通道的回调 |
| `SetApprover(func(string) bool)` | 兼容返回布尔值的确认回调 |
| `RegisterWithReview` | 注册需人工确认且自定义审批内容的工具 |
| `Register(meta, fn)` | 注册或覆盖工具，保留首次注册顺序 |
| `GetMeta(name)` / `Has(name)` | 查询元数据 / 是否存在 |
| `List()` | 按注册顺序返回工具名 |
| `AvailableDescription(caller)` | 生成按 RBAC 过滤的文本清单 |
| `ToOpenAITools(caller)` | 生成 OpenAI function-calling 工具定义，移除参数默认值 |
| `InvokeContext(ctx, name, params, caller)` | 传递轮次上下文，检查取消并返回审批错误 |
| `Invoke(name, params, caller)` | 保留原有调用方式，审批被拦截时返回提示文本 |
| `AuditLog()` / `RecentAudit(tool, limit)` | 读取最多 256 条审计记录的副本，支持先按工具名筛选再截取最近记录 |
| `Restrict(names)` | 移除白名单之外的工具 |

## 注册入口

### RegisterCoreTools

```text
file_read, file_list, file_write, grep_search, shell_exec
history_search,
memory_save, memory_project_status         （toolkit.Memory != nil）
todo_add, todo_update, todo_list           （toolkit.Todo != nil）
```

### RegisterWebTools

```text
web_search, web_fetch, express_reaction
```

### 会话级工具（`go/internal/app`）

```text
subagent_run, subagent_start,
subagent_wait, subagent_send               （主代理）
subagent_report, subagent_ask              （子代理注册表）
exit_plan_mode                             （计划模式）
```

### MCP 工具

`mcp.Manager.RegisterTools` 把健康服务器发现的工具注册为 `mcp_{prefix}__{name}`，并在服务器返回资源或提示词时注册桥接工具：

```text
mcp_{prefix}__list_resources / read_resource
mcp_{prefix}__list_prompts   / get_prompt
```

桥接工具的 `RiskLevel` 固定为 `medium`；远端工具沿用服务器配置的 `risk_level`、`require_hitl`、`timeout_sec`、`rate_limit_per_min` 与 `allowed_agents`。

## 参数 Schema

`ParamSchema` 使用 JSON Schema 的子集：`type`、`properties`、`required`、`enum`、`minimum` / `maximum`、`minLength` / `maxLength`、`minItems` / `maxItems`、`items`、`default`、`description`。`ValidateSchema` 在注册表内、限流前执行。生成 OpenAI 工具定义时移除 `default`，避免模型把默认值当成显式输入。

## 审计与脱敏

`sensitiveTokens` 覆盖 `apikey`、`token`、`secret`、`password`、`authorization`、`credential`、`auth`、`private`、`accesskey`、`sessionkey`、`signingkey`。键名先去掉 `-` / `_` 再转小写匹配，嵌套 map 与数组递归处理。

## 依赖关系

```text
tools.Registry
    ├── ToolMeta / RiskLevel / AuditEntry
    ├── ValidateSchema (schema.go)
    ├── Toolkit
    │     ├── file.go / grep.go / shell.go
    │     ├── memory_tools.go / history.go
    │     ├── web.go
    │     └── todo.go
    └── RegisterCoreTools / RegisterWebTools

app
    ├── 注册 subagent / plan 工具
    └── mcp.Manager.RegisterTools
```