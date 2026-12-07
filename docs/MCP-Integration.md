> **[中文](MCP-Integration.md) | [English](MCP-Integration.en.md)**

# 🔌 MCP 集成

MCP（Model Context Protocol）支持从外部服务导入工具、资源和提示词。实现位于 `go/internal/mcp`，使用 JSON-RPC 与服务器通信。

## 传输方式

| 类型 | 配置 | 场景 |
|------|------|------|
| `stdio` | `command` + `args` / `env` / `cwd` | 本地子进程 |
| `streamable_http` | `url` + `headers` | 远程 HTTP |

`transport: http` 会归一化为 `streamable_http`。stdio 必须提供 `command`，streamable_http 必须提供 `url`。

## 连接流程

`mcp_enabled: true` 时，`nexus tui`、`nexus serve` 等入口在创建 Runtime 后调用 `MCP.Start()`，并发连接所有 `enabled` 的服务器：

1. 建立 stdio 或 HTTP 连接
2. 发送 `initialize`（协议版本 `2024-11-05`）
3. 发送 `notifications/initialized`
4. 拉取 `tools/list`、`resources/list`、`prompts/list`
5. 状态置为 `healthy` 并缓存发现结果

状态为 `connecting` / `healthy` / `disconnected`。连接失败记录 `last_error` 并累加 `reconnect_attempts`。

当前**没有后台健康检查或自动重连循环**。`health_check_interval_sec`、`reconnect_*`、`max_concurrency_per_server` 会被解析和校验，但重连需要显式调用 retry/reload；`mcp_startup_timeout` 也尚未参与连接超时，实际超时取每个服务器的 `timeout_sec`。

## 导入范围

| 类别 | 行为 |
|------|------|
| 工具 | 注册为 `mcp_{prefix}__{tool}`，`prefix` 取 `tool_prefix` 或服务器名 |
| 资源 | 服务器返回资源时注册 `...__list_resources`、`...__read_resource` |
| 提示词 | 服务器返回提示词时注册 `...__list_prompts`、`...__get_prompt` |

工具名会过滤为小写字母、数字和下划线。`import_tools: false` 跳过工具导入；`include_tools` / `exclude_tools` 按远端名或本地名过滤。`import_resources` / `import_prompts` 会被解析，但桥接工具当前按实际发现结果注册。

`auto_context: true` 时，健康的服务器会把资源与提示词摘要注入 agent 上下文，分别受 `auto_context_max_items` 和 `auto_context_max_chars` 限制。

## 治理融合

MCP 工具注册到每个会话的 `tools.Registry`，因此同样经过 RBAC、启用状态、参数 Schema、限流、HITL 与超时/隔离检查，并写入工具审计。服务器级配置映射如下：

- `allowed_agents` → 工具 RBAC
- `risk_level` → 审计与确认摘要中的风险级别（资源/提示桥接工具固定为 `medium`）
- `require_hitl` → 调用前人工确认
- `timeout_sec` → 连接与调用超时
- `rate_limit_per_min` → 每工具每分钟上限

## 重要配置项

| MCPServerConfig 字段 | 默认值 | 说明 |
|----------------------|--------|------|
| `name` | — | 必填 |
| `enabled` | `true` | |
| `transport` | `stdio` | `stdio` / `streamable_http` |
| `tool_prefix` | `null` | 默认使用服务器名 |
| `import_tools` | `true` | |
| `auto_context` | `true` | |
| `auto_context_max_items` | `20` | |
| `auto_context_max_chars` | `4000` | |
| `risk_level` | `medium` | `low` / `medium` / `high` |
| `require_hitl` | `false` | |
| `rate_limit_per_min` | `10` | 0 表示不限 |
| `timeout_sec` | `60` | 范围 1–600 |
| `allowed_agents` | `[react_agent, subagent_explorer, subagent_executor]` | |
| `health_check_interval_sec` | `30` | 声明并校验，无后台循环 |
| `reconnect_max_attempts` | `0` | 声明并校验 |
| `max_concurrency_per_server` | `4` | 声明并校验 |

## 配置示例

```yaml
mcp_enabled: true
mcp_servers:
  - name: local-docs
    transport: stdio
    command: npx
    args: ["-y", "@modelcontextprotocol/server-filesystem", "/path/to/docs"]
    tool_prefix: docs
    risk_level: low
    timeout_sec: 60
```

## 管理入口

```text
nexus mcp status
nexus mcp tools [--server NAME]
nexus mcp resources [--server NAME]
nexus mcp prompts [--server NAME]
nexus mcp retry [--server NAME]
nexus mcp reload [--server NAME]
nexus mcp enable SERVER
nexus mcp disable SERVER
```

HTTP API：

```text
GET  /api/mcp/status
GET  /api/mcp/tools
GET  /api/mcp/resources
GET  /api/mcp/prompts
GET  /api/mcp/failures
POST /api/mcp/retry
POST /api/mcp/reload
POST /api/mcp/{serverName}/enable
POST /api/mcp/{serverName}/disable
GET  /api/mcp/{serverName}/resources/read
POST /api/mcp/{serverName}/prompts/{promptName}
```