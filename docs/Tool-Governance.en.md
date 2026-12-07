> **[中文](Tool-Governance.md) | [English](Tool-Governance.en.md)**

# 🔧 Tool Governance System

Every tool invocation goes through `tools.Registry.Invoke()` (`go/internal/tools/registry.go`). Governance lives in the registry, not in individual tools.

## Call chain

Registry lookup is dispatch, not one of the security gates. The seven gates are RBAC, enabled state, parameter schema, rate limit, HITL, timeout, and audit. Risk level is metadata used in confirmation summaries, UI, and audit records; it does not block a call by itself.

### Before the gates: registry lookup
An unknown name returns `Tool '<name>' not found in registry` and executes nothing.

### ① RBAC
`ToolMeta.AllowedAgents` controls callers. Unset (nil) means no restriction; a non-nil empty slice denies every caller; `"*"` is a wildcard. Built-in tools leave the field unset. `react_agent`, `subagent_explorer`, and `subagent_executor` are the built-in agent IDs.

### ② Enabled state
`ToolMeta.Enabled == false` returns `Tool '<name>' is disabled`. Tool listings and OpenAI tool descriptions skip disabled tools.

### ③ Parameter schema
`ToolMeta.ParamSchema` is a JSON Schema; `ValidateSchema` checks required properties and types. An empty schema is skipped.

### ④ Rate limiting
With `RateLimitPerMin > 0`, a 60-second sliding window applies; 0 disables the limit. `shell_exec`, `express_reaction`, `todo_*`, and subagent tools are unlimited by default.

### ⑤ HITL confirmation
When `ToolMeta.RequireHITL` is true, the approver installed through `Registry.SetApprover` is called. Without a channel the result is `[blocked] ...没有可用的确认通道`; a denial returns `[blocked] 用户取消了该工具调用`. Desktop/TUI show a prompt; non-interactive execution (such as subagents) sets `RequireHITL` to false.

Risk level (`low` / `medium` / `high`) is metadata used in descriptions, confirmation summaries, and audit. **Confirmation is controlled by `RequireHITL`, not derived from risk level.**

### ⑥ Execution and timeout
The tool runs in its own goroutine. `TimeoutSec` expiry returns an error, and panics are recovered and converted to errors. Timing out does not kill threads inside the tool, but the caller immediately receives a failure.

## ⑦ Audit

Every call to a tool with `AuditEnabled` writes an `AuditEntry`:

```go
type AuditEntry struct {
    ToolName, Caller, Params, ResultSummary string
    DurationMS                             float64
    HITLTriggered                          bool
    Error                                  *string
    Timestamp                              float64
    RiskLevel, SchemaValid, HITLDecision   string
}
```

`Params` is redacted (`api_key`, `token`, `password`, `authorization`, and similar keys become `[REDACTED]`) and truncated to 300 characters. `HITLDecision` is `no_channel` / `user_denied` / `user_allowed`. Audit entries stay in registry memory and are exposed through `GET /api/audit`.

## Tool Registration

Go has no provider interface; registration is grouped by function:

```text
tools.RegisterCoreTools
  ├── file_read, file_list, file_write, grep_search, shell_exec
  ├── kb_search                (when RAG is available)
  ├── history_search, memory_search, memory_save,
  │   memory_project_status    (when Memory is available)
  └── todo_add, todo_update, todo_list (when Todo is available)

tools.RegisterWebTools
  └── web_search, web_fetch, express_reaction

app session registration
  ├── subagent_run, subagent_start, subagent_wait, subagent_send
  ├── exit_plan_mode
  └── subagent_report, subagent_ask (child registry only)

mcp.Manager.RegisterTools
  └── mcp_{prefix}__{tool}, plus resource/prompt bridge tools
```

## Built-in Tools

| Tool | Parameters | Rate Limit | Timeout | Risk |
| --- | --- | --- | --- | --- |
| `file_read` | `path`, `offset?`, `limit?` | 30/min | 30s | LOW |
| `file_list` | `path?`, `pattern?` | 20/min | 30s | LOW |
| `file_write` | `path`, `content`, `mode?`, `expected_version?` | 20/min | 10s | MEDIUM, confirmation in interactive mode |
| `grep_search` | `pattern`, `path?`, `glob?`, `max_results?`, `literal?` | 20/min | 30s | LOW |
| `shell_exec` | `command`, `cwd?`, `timeout?` | Unlimited | 60s | HIGH, confirmation in interactive mode |
| `kb_search` | `query`, `namespace?`, `top_k?`, `view?`, 8 filters | 20/min | 30s | LOW |
| `history_search` | `query`, `max_results?` | 15/min | 30s | LOW |
| `memory_search` | `query` | 10/min | 30s | LOW |
| `memory_save` | `content`, `category?`, `importance?`, `scope?`, `kind?`, `tags?` | 10/min | 30s | LOW |
| `memory_project_status` | No parameters | 10/min | 30s | LOW |
| `todo_add` | `description` | Unlimited | 30s | LOW |
| `todo_update` | `item_id`, `status` | Unlimited | 30s | LOW |
| `todo_list` | No parameters | Unlimited | 30s | LOW |
| `web_search` | `query`, `max_results?`, `search_depth?`, `time_range?`, `topic?`, `include_answer?`, `include_domains?`, `exclude_domains?` | 10/min | 30s | LOW |
| `web_fetch` | `urls`, `url?`, `extract_depth?`, `format?` | 10/min | 60s | LOW |
| `express_reaction` | `reaction`, `comment?` | Unlimited | 10s | LOW |
| `subagent_run` | `task`, `role?`, `name?`, `allowed_tools?` | Unlimited | 300s | MEDIUM |
| `subagent_start` | Same as `subagent_run` | Unlimited | 30s | MEDIUM |
| `subagent_wait` | `subagent_id?`, `timeout?` | Unlimited | 65s | LOW |
| `subagent_send` | `subagent_id`, `content`, `question_id?` | Unlimited | 30s | LOW |
| `subagent_report` | `content`, `request_id?` | Unlimited | 30s | LOW |
| `subagent_ask` | `content`, `timeout?` | Unlimited | 125s | LOW |
| `exit_plan_mode` | `plan` | Unlimited | 120s | LOW |

`kb_search` registers only when the RAG service is available; memory tools when session memory is available; `todo_*` when the session Todo list is available; subagent and plan tools register per session. MCP tool count depends on connected servers.

> See [MCP Integration](MCP-Integration.en.md) for external tools.

## grep_search Glob Patterns

| Pattern | Description |
| --- | --- |
| `*.md` | Match all .md files, including subdirectories |
| `**/*.md` | Same as `*.md` |
| `test_*` | Match all files starting with test_, including subdirectories |
| `**/test_*` | Same as `test_*` |
| `[abc].md` | Match a.md, b.md, c.md |
| `[!abc].md` | Match files other than a.md, b.md, c.md |