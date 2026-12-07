> **[中文](Architecture.md) | [English](Architecture.en.md)**

# 🏗 Overall Architecture

## Layered Architecture

```text
┌───────────────────────────────────────────────────────────┐
│              CLI Layer (Cobra + Bubble Tea)                       │
│  10 top-level commands + 7 subcommand groups = 83 leaves    │
│  nexus init / config / tui / stats / audit / serve          │
│  nexus health / alerts / sessions / version                 │
│  nexus kb / wiki / memory / logs / eval / skill / hooks     │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│              Service Facade Layer                           │
│  ChatService  │  SkillService  │  Other services             │
│  Session mgmt │  Skill routing │  Eval/config/subagents      │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│           ReActAgent (FSM Driven)                           │
│  6 states × 14 transition rules                             │
│  CallingStrategy 3-tier: Native → JSON → Prompt             │
│  AgentLLM (litellm streaming, 3x exponential backoff)       │
│  Batch sequential execution, max_steps nudges (never hard)  │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│         ToolRegistry Governance Gateway                     │
│         (7 Security Gates)                                  │
│  RBAC → Schema → Rate-limit → Timeout                      │
│  → Risk → HITL → Audit                                     │
│  15 built-in tools + 3 session-scoped todo tools           │
│  + MCP dynamic import + sub-agent isolation                 │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│              Local Infrastructure Layer                      │
│  Go vectors  SQLite (Relational)                    │
│  JSONL (Traces)                                             │
│  SentenceTransformers + BM25 + BGE-Reranker                 │
│  bubblewrap / Seatbelt / Low-IL / Docker / Local sandbox   │
│  External browser MCP tools                                 │
└───────────────────────────────────────────────────────────┘
```

## Project Structure

```text
go/
├── cmd/nexus                ── CLI entry point
├── cmd/agentnexus           ── desktop backend entry point
├── internal/agent           ── ReAct loop and runtime
├── internal/agents          ── decisions and FSM
├── internal/app             ── runtime dependency assembly
├── internal/capabilities    ── capability discovery and hot reload
├── internal/cli             ── CLI and Bubble Tea TUI
├── internal/config          ── configuration loading and validation
├── internal/eval            ── evaluators, datasets and benchmarks
├── internal/memory          ── STM/LTM/compaction/reflection/projection
├── internal/observability   ── traces, statistics and alerts
├── internal/prompts         ── prompt templates
├── internal/rag             ── retrieval, chunking, embeddings and reranking
├── internal/server          ── HTTP/WebSocket server
├── internal/skills          ── skill discovery and routing
├── internal/store           ── SQLite and version storage
├── internal/tools           ── tool registry and native shell sandboxes
├── internal/wiki            ── Wiki and RAG knowledge management
├── integration/             ── cross-component integration tests
├── security/                ── security and sandbox tests
└── regression/              ── regression tests
```

## Tool Providers

The system uses `ToolProvider` protocol with 9 providers registered in order:

| Provider | Tools | Description |
| --- | --- | --- |
| `MemoryToolProvider` | `memory_search`, `memory_save`, `history_search`, `memory_project_status` | Long-term memory search/save, archived history search, project memory status |
| `SearchToolProvider` | `grep_search`, `web_search`, `web_fetch`, `kb_search` | Search tools |
| `FilesystemToolProvider` | `file_read`, `file_list`, `file_write` | File operations |
| `ExecutionToolProvider` | `shell_exec` | Code execution (sandboxed) |
| `SubagentToolProvider` | `subagent_run` | Sub-agent delegation |
| `McpBridgeToolProvider` | MCP dynamic import | External tool integration |
| `TodoToolProvider` | `todo_add`, `todo_update`, `todo_list` | Todo list management |
| `ReactionToolProvider` | `express_reaction` | Emoji reactions (disabled by default) |
| `PlanModeToolProvider` | `exit_plan_mode` | Plan mode review exit |

## Service Startup Sequence

`AppRuntime.build()` assembles all components in this order:

1. Resolve or create `ModuleHost` (six replaceable modules) and activate it for assembly
2. Fire the `BEFORE_APP_BUILD` hook
3. Create `AgentLLM` (when the agent module is enabled) + `ToolRegistry` + `ConfirmBridge`
4. Initialize `MCPToolManager` (if enabled) and register it for failure cleanup
5. Generate `session_id` and create `SessionTodoList`
6. Create `ReActAgent` through `modules.optional("agent")`
7. `register_all_tools()` — 9 providers + MCP + session-scoped `todo_*`
8. Create `MemoryManager` + `ConversationVersionManager`, restoring STM when requested
9. Create per-session agent/memory factories and install the live MCP context provider
10. `SkillRegistry.discover()` — scan skill directories; create `SkillService`
11. Create `CapabilityRuntime` (tools/skills/MCP hot reload)
12. Fire the `AFTER_APP_BUILD` hook
13. Create `ChatService`, attach the initial session, and adopt the 50 most recent sessions
14. Return `AppRuntime`; the `ExitStack` transfers resource ownership to the caller

On failure, the `ExitStack` closes created MCP/memory resources in reverse order, then `ModuleHost` closes module implementations, and the original exception is re-raised.

> See [ReAct Agent](ReAct-Agent.en.md) for FSM details, [Tool Governance](Tool-Governance.en.md) for the 7 security gates, [MCP Integration](MCP-Integration.en.md) for external browser tool integration.

## API Routes

The server exposes the following REST routes (net/http, prefix `/api`):

| Route Prefix | Module | Description |
| --- | --- | --- |
| `/api` | chat, alerts | Chat interface, alerts |
| `/api/kb` | knowledge | Knowledge base management |
| `/api/memory` | memory | Memory management |
| `/api/skills` | skills | Skill management |
| `/api/stats` | stats | Statistics |
| `/api/config` | config | Configuration |
| `/api/audit` | audit | Audit logs |
| `/api/eval` | eval_routes | RAG evaluation |
| `/api/mcp` | mcp | MCP tool management |
| `/api/hooks` | hooks | Hook journal and trust management |
| `/api/version` | version | Version info |
| `/api/runtime` | runtime | Runtime status |
| `/api/wiki` | wiki | Hybrid Wiki + RAG knowledge management |
