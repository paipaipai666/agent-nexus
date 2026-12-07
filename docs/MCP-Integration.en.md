> **[中文](MCP-Integration.md) | [English](MCP-Integration.en.md)**

# 🔌 MCP Integration

MCP (Model Context Protocol) imports tools, resources, and prompts from external services. The implementation lives in `go/internal/mcp` and speaks JSON-RPC to servers.

## Transports

| Type | Config | Scenario |
|------|------|------|
| `stdio` | `command` + `args` / `env` / `cwd` | Local subprocess |
| `streamable_http` | `url` + `headers` | Remote HTTP |

`transport: http` normalizes to `streamable_http`. stdio requires `command`; streamable_http requires `url`.

## Connection Flow

With `mcp_enabled: true`, entry points such as `nexus tui` and `nexus serve` call `MCP.Start()` after creating the Runtime and connect every `enabled` server concurrently:

1. Open the stdio or HTTP connection
2. Send `initialize` (protocol version `2024-11-05`)
3. Send `notifications/initialized`
4. Fetch `tools/list`, `resources/list`, `prompts/list`
5. Mark the server `healthy` and cache the discovered items

States are `connecting` / `healthy` / `disconnected`. Failures record `last_error` and increment `reconnect_attempts`.

There is currently **no background health check or automatic reconnect loop**. `health_check_interval_sec`, `reconnect_*`, and `max_concurrency_per_server` are parsed and validated, but reconnect requires an explicit retry/reload; `mcp_startup_timeout` is not yet used for connection timeouts either — each server's `timeout_sec` governs that.

## Import Scope

| Category | Behavior |
|------|----------|
| Tools | Registered as `mcp_{prefix}__{tool}`; `prefix` is `tool_prefix` or the server name |
| Resources | When returned, registers `...__list_resources` and `...__read_resource` |
| Prompts | When returned, registers `...__list_prompts` and `...__get_prompt` |

Tool names are sanitized to lowercase letters, digits, and underscores. `import_tools: false` skips tool import; `include_tools` / `exclude_tools` filter by remote or local name. `import_resources` / `import_prompts` are parsed, but bridge tools currently follow what the server actually returns.

With `auto_context: true`, healthy servers inject resource and prompt summaries into the agent context, bounded by `auto_context_max_items` and `auto_context_max_chars`.

## Governance Integration

MCP tools are registered into each session's `tools.Registry`, so they pass the same RBAC, enabled, parameter-schema, rate-limit, HITL, and timeout/isolation checks, and write tool audit entries. Server config maps as follows:

- `allowed_agents` → tool RBAC
- `risk_level` → risk level in audit and confirmation summaries (resource/prompt bridge tools are always `medium`)
- `require_hitl` → confirmation before each call
- `timeout_sec` → connect and call timeout
- `rate_limit_per_min` → per-tool calls per minute

## Key Configuration

| MCPServerConfig Field | Default | Description |
|----------------------|--------|-------------|
| `name` | — | Required |
| `enabled` | `true` | |
| `transport` | `stdio` | `stdio` / `streamable_http` |
| `tool_prefix` | `null` | Defaults to the server name |
| `import_tools` | `true` | |
| `auto_context` | `true` | |
| `auto_context_max_items` | `20` | |
| `auto_context_max_chars` | `4000` | |
| `risk_level` | `medium` | `low` / `medium` / `high` |
| `require_hitl` | `false` | |
| `rate_limit_per_min` | `10` | 0 disables the limit |
| `timeout_sec` | `60` | Range 1–600 |
| `allowed_agents` | `[react_agent, subagent_explorer, subagent_executor]` | |
| `health_check_interval_sec` | `30` | Declared and validated; no background loop |
| `reconnect_max_attempts` | `0` | Declared and validated |
| `max_concurrency_per_server` | `4` | Declared and validated |

## Configuration Example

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

## Management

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

HTTP API:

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