> **[中文](Tool-Governance.md) | [English](Tool-Governance.en.md)**

# 🔧 工具治理系统

Agent 通过 `go/internal/tools/registry.go` 的 `Registry.InvokeContext` 调用工具。`Registry.Invoke` 保留旧调用方式，在审批被拦截时仍返回提示文本和空错误。

## 调用链

注册表查找是前置分派，不计入安全关卡。七道治理关卡是 RBAC、启用状态、参数 Schema、限流、HITL、超时和审计；风险级别只是确认摘要、UI 与审计使用的元数据，不单独阻断调用。

### 前置：注册表查找
工具名不存在时返回 `Tool '<name>' not found in registry`，不执行任何代码。

### ① RBAC
`ToolMeta.AllowedAgents` 控制调用方。未设置（nil）表示不限制；非 nil 的空切片会拒绝所有调用方；`"*"` 是通配。内置工具均未设置该字段。`react_agent`、`subagent_explorer`、`subagent_executor` 是内置 agent ID。

### ② 启用状态
`ToolMeta.Enabled == false` 时返回 `Tool '<name>' is disabled`。注册表列表与 OpenAI 工具描述都会跳过禁用工具。

### ③ 参数 Schema
`ToolMeta.ParamSchema` 是 JSON Schema；`ValidateSchema` 校验必填项与类型。Schema 为空则跳过。

### ④ 速率限制
`RateLimitPerMin > 0` 时使用 60 秒滑动窗口；0 表示不限流。`shell_exec`、`express_reaction`、`todo_*`、子代理工具默认不限流。

### ⑤ HITL 确认
`ToolMeta.RequireHITL` 为 true 时，注册表通过 `SetApprovalHandler` 注入的回调请求确认。只有明确批准后才允许执行。`InvokeContext` 将拒绝、超时和缺少通道作为错误返回，Agent 在完成事件中设置 `error=true`。审批期间取消轮次会阻止分派。

`exit_plan_mode` 使用 `RegisterWithReview`，先验证计划模式和非空正文，再用 `[PLAN_REVIEW]` 标记提交完整计划。批准后在工作区 `.agentnexus/plans/` 下创建新文件。成功写入并关闭文件后才退出计划模式。计划正文在注册表审计参数中显示为 `[REDACTED]`，审批界面和工具事件仍包含正文。

风险级别（`low` / `medium` / `high`）是元数据，用于工具描述、确认摘要和审计；**是否确认由 `RequireHITL` 决定，不由风险级别自动推导**。

### ⑥ 执行与超时
工具在独立 goroutine 中执行，`TimeoutSec` 超时后返回错误；panic 被 recover 并转为错误。超时不会杀死工具内部线程，但调用方立即得到失败结果。

## ⑦ 审计

`AuditEnabled` 的工具每次调用都会写一条 `AuditEntry`：

```go
type AuditEntry struct {
    ToolName, Caller, Params, ResultSummary string
    DurationMS                             float64
    HITLTriggered                          bool
    Error                                  *string
    Timestamp                              float64
    Status, Gate                           string
    RiskLevel, SchemaValid, HITLDecision   string
}
```

会话注册表记录时直接用 `[REDACTED]` 替代参数、成功结果和错误正文。独立的 `NewRegistry()` 保留按敏感键脱敏的兼容行为。`HITLDecision` 区分 `no_channel`、`user_denied`、`user_allowed`、`timeout` 和 `cancelled`。批准后的执行结果决定 `Status` 是 `ok` 还是 `error`。

TUI 和 `GET /api/audit?session_id=…` 从对应会话的 `RecentAudit` 读取记录。每个会话与其子代理共用最近 256 条记录，进程重启后清空。查询参数见[可观测性文档](Observability.md)。

## 工具注册

Go 没有提供者接口，注册直接按函数分组：

```text
tools.RegisterCoreTools
  ├── file_read, file_list, file_write, grep_search, shell_exec
  ├── history_search, memory_save,
  │   memory_project_status    （Memory 可用时）
  └── todo_add, todo_update, todo_list（Todo 可用时）

tools.RegisterWebTools
  └── web_search, web_fetch, express_reaction

app 会话级注册
  ├── subagent_run, subagent_start, subagent_wait, subagent_send
  ├── exit_plan_mode
  └── subagent_report, subagent_ask（仅子代理注册表）

mcp.Manager.RegisterTools
  └── mcp_{prefix}__{tool}，以及资源/提示桥接工具
```

## 内置工具

| 工具 | 参数 | 限流 | 超时 | 风险 |
| --- | --- | --- | --- | --- |
| `file_read` | `path`, `offset?`, `limit?` | 30/min | 30s | LOW |
| `file_list` | `path?`, `pattern?` | 20/min | 30s | LOW |
| `file_write` | `path`, `content`, `mode?`, `expected_version?` | 20/min | 10s | MEDIUM，交互式需确认 |
| `grep_search` | `pattern`, `path?`, `glob?`, `max_results?`, `literal?` | 20/min | 30s | LOW |
| `shell_exec` | `command`, `cwd?`, `timeout?` | 不限 | 60s | HIGH，交互式需确认 |
| `history_search` | `query`, `max_results?` | 15/min | 30s | LOW |
| `memory_save` | `content`, `category?`, `importance?`, `scope?`, `kind?`, `tags?` | 10/min | 30s | LOW |
| `memory_project_status` | 无参数 | 10/min | 30s | LOW |
| `todo_add` | `description` | 不限 | 30s | LOW |
| `todo_update` | `item_id`, `status` | 不限 | 30s | LOW |
| `todo_list` | 无参数 | 不限 | 30s | LOW |
| `web_search` | `query`, `max_results?`, `search_depth?`, `time_range?`, `topic?`, `include_answer?`, `include_domains?`, `exclude_domains?` | 10/min | 30s | LOW |
| `web_fetch` | `urls`, `url?`, `extract_depth?`, `format?` | 10/min | 60s | LOW |
| `express_reaction` | `reaction`, `comment?` | 不限 | 10s | LOW |
| `subagent_run` | `task`, `role?`, `name?`, `allowed_tools?` | 不限 | 300s | MEDIUM |
| `subagent_start` | 同 `subagent_run` | 不限 | 30s | MEDIUM |
| `subagent_wait` | `subagent_id?`, `timeout?` | 不限 | 65s | LOW |
| `subagent_send` | `subagent_id`, `content`, `question_id?` | 不限 | 30s | LOW |
| `subagent_report` | `content`, `request_id?` | 不限 | 30s | LOW |
| `subagent_ask` | `content`, `timeout?` | 不限 | 125s | LOW |
| `exit_plan_mode` | `plan` | 不限 | 120s | LOW |

记忆工具在会话记忆可用时注册；`todo_*` 在会话 Todo 列表可用时注册；子代理与计划工具按会话注册。MCP 工具数量取决于已连接的服务器。

> 见 [MCP 集成](MCP-Integration.md) 了解外部工具接入。

## grep_search glob 模式

| 模式 | 说明 |
| --- | --- |
| `*.md` | 匹配所有 .md 文件（包括子目录） |
| `**/*.md` | 等同于 `*.md` |
| `test_*` | 匹配所有以 test_ 开头的文件（包括子目录） |
| `**/test_*` | 等同于 `test_*` |
| `[abc].md` | 匹配 a.md, b.md, c.md |
| `[!abc].md` | 匹配非 a.md, b.md, c.md 的文件 |