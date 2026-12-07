> **[中文](Architecture.md) | [English](Architecture.en.md)**

# 🏗 Overall Architecture

## Layered Architecture

```text
┌───────────────────────────────────────────────────────────┐
│                   Entrypoints                              │
│  CLI / TUI (Cobra + Bubble Tea)                            │
│  nexus init / config / tui / stats / audit / serve ...     │
│  HTTP/WebSocket server (net/http)                          │
│  Desktop backend (go/cmd/agentnexus)                       │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│           app.Runtime dependency assembly                  │
│  Config · MemoryStore · Catalog · RAG · Wiki · Skills       │
│  Hooks · MCP · Eval · Sessions · Audit · Shutdown           │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│           agent.Agent (FSM driven)                         │
│  6 states × 14 transition rules (go/internal/agents)       │
│  CallingStrategy 3-tier: Native → JSON → Prompt JSON       │
│  agent.LLMClient (OpenAI/Anthropic streaming, 3 retries)   │
│  Batched sequential tools; max_steps ends with an answer   │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│         tools.Registry governance gateway (7 gates)        │
│  RBAC → Enabled → Schema → Rate-limit → HITL → Timeout     │
│  → Audit                                                   │
│  Built-in file/search/exec/memory/todo/web/subagent/plan   │
│  tools + MCP                                               │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│              Local infrastructure layer                    │
│  SQLite (memory.db / rag_catalog.db) · JSONL (traces)      │
│  Native Go vector store + lexical search + BM25 + rerank   │
│  native shell sandbox / Docker backend · MCP tools         │
└───────────────────────────────────────────────────────────┘
```

## Project Structure

```text
go/
├── cmd/nexus                ── CLI entry point
├── cmd/agentnexus           ── desktop backend entry point
├── internal/agent           ── ReAct loop, LLM client, tool execution
├── internal/agents          ── FSM, transition table, decisions, capability tracking
├── internal/app             ── runtime dependency assembly and session lifecycle
├── internal/capabilities    ── capability probe cache and runtime state
├── internal/cli             ── Cobra CLI and Bubble Tea TUI
├── internal/config          ── config loading, env overrides and validation
├── internal/domain          ── shared message and tool-call types
├── internal/eval            ── evaluators, datasets and benchmarks
├── internal/hooks           ── command hook discovery, trust and execution
├── internal/jsonx           ── tolerant JSON parsing and repair
├── internal/llm             ── OpenAI / Anthropic transport
├── internal/mcp             ── MCP servers, tools and prompts
├── internal/memory          ── STM/LTM/compaction/reflection/projection
├── internal/observability   ── statistics, alerts, audit log, drift detection
├── internal/pii             ── PII detection and masking
├── internal/prompts         ── system prompts, fragments and eval templates
├── internal/property        ── property tests
├── internal/rag             ── retrieval, chunking, embeddings and reranking
├── internal/server          ── HTTP/WebSocket server
├── internal/skills          ── skill discovery and routing
├── internal/store           ── SQLite storage and versioning
├── internal/tools           ── tool registry and native shell sandboxes
├── internal/trace           ── run span collection
├── internal/wiki            ── Wiki and RAG knowledge management
├── integration/             ── cross-component integration tests
├── security/                ── security and sandbox tests
└── regression/              ── regression tests
```

## Tool Groups

Tools are written into one `tools.Registry` by `tools.RegisterCoreTools`, `tools.RegisterWebTools`, and the Runtime/session registration helpers:

| Group | Tools | Description |
| --- | --- | --- |
| Files and search | `file_read`, `file_list`, `file_write`, `grep_search`, `shell_exec` | File I/O, ripgrep search, sandboxed command execution |
| Knowledge base | `kb_search` | Local RAG retrieval (registered when the RAG service exists) |
| Long-term memory | `memory_search`, `memory_save`, `history_search`, `memory_project_status` | Memory search/save, archived history search, project memory status |
| Todos | `todo_add`, `todo_update`, `todo_list` | SQLite-backed per-session todo list |
| Web | `web_search`, `web_fetch`, `express_reaction` | Search, URL fetch, emoji reactions |
| Subagents | `subagent_run`, `subagent_start`, `subagent_wait`, `subagent_send` | Synchronous delegation, background start, wait and follow-ups; child agents also get `subagent_report` / `subagent_ask` |
| Plan mode | `exit_plan_mode` | Submit a plan document for user approval |
| MCP | dynamic import | External server tools registered from config |

## Runtime Assembly Sequence

`app.NewRuntime(cfg)`:

1. `store.OpenMemory(cfg.MemoryDBPath)` opens the session/memory database
2. `store.OpenCatalog(cfg.RAGCatalogDBPath)` opens the RAG catalog database
3. Create `rag.Catalog`, `rag.NewEmbedder`, `rag.Service`; inject the reranker and LLM and copy query-enhancement switches
4. Create `wiki.Service` sharing the RAG catalog and embedder
5. `skills.FromConfig` + `skills.NewService` discover and manage skills
6. `hooks.NewManager` loads user/project command hooks
7. `mcp.NewManager` prepares MCP servers
8. `eval.NewService` binds the Runtime evaluation runner
9. Return `*app.Runtime`, which owns the databases, services and `Sessions` map

`Runtime.CreateSession` then assembles the per-session Agent, tool registry, memory and version manager; see [App Runtime](App-Runtime.en.md).

`Runtime.Close()` closes every session's `memory.Manager`, the MCP manager, then `MemoryStore` and `Catalog`.

> See [ReAct Agent](ReAct-Agent.en.md) for FSM details, [Tool Governance](Tool-Governance.en.md) for the 7 gates, [MCP Integration](MCP-Integration.en.md) for external tools, and [App Runtime](App-Runtime.en.md) for the full assembly flow.

## Module Details

| Module | Document | Description |
| --- | --- | --- |
| Core | [Core-Detailed.md](Core-Detailed.md) | Configuration, LLM client, capability detection, hooks, PII, observability |
| App Runtime | [App-Runtime.en.md](App-Runtime.en.md) | Assembly layer, dependency injection, lifecycle |
| Agents | [Agents-Detailed.md](Agents-Detailed.md) | FSM, 6 states and 14 transitions, 3-tier strategy |
| Tools | [Tools-Detailed.md](Tools-Detailed.md) | 7 gates, built-in tools, MCP |
| Skills | [Skills-Detailed.md](Skills-Detailed.md) | Discovery, routing, runtime, SKILL.md format |
| Memory and RAG | [Memory-RAG-Detailed.md](Memory-RAG-Detailed.md) | STM/LTM/versioning/compaction and retrieval/reranking |
| Wiki | [Wiki-System-Detailed.en.md](Wiki-System-Detailed.en.md) | Wiki plus RAG, mechanical verification, propagation, calibration |
| Prompts | [Prompts-Detailed.md](Prompts-Detailed.md) | Template loading and fragment assembly |
| Evaluation | [Evaluation-Detailed.md](Evaluation-Detailed.md) | Evaluators and task system |
| Observability | [Observability-Detailed.md](Observability-Detailed.md) | Traces, token stats, audit, alerts |
| Extensions | [Extensions-Detailed.md](Extensions-Detailed.md) | Capability state, extension boundaries, plugin gaps |
| Server and Services | [Server-Services-Detailed.md](Server-Services-Detailed.md) | net/http server, routes and WebSocket |
| Storage | [Storage-Detailed.md](Storage-Detailed.md) | SQLite and native Go vector catalog |
| CLI and TUI | [CLI-TUI-Detailed.en.md](CLI-TUI-Detailed.en.md) | Cobra commands, Bubble Tea TUI |
| MCP | [MCP-Integration.en.md](MCP-Integration.en.md) | External tool import |

## Architecture Diagrams

Interactive HTML diagrams for browsers. They support light and dark themes and export to PNG, SVG, or PDF.

| Diagram | File | Description |
| --- | --- | --- |
| Runtime architecture | [AgentNexus-Runtime-Architecture.html](AgentNexus-Runtime-Architecture.html) | CLI/TUI/desktop to agent, tools and storage |
| Subsystems | [AgentNexus-Subsystems-Architecture.html](AgentNexus-Subsystems-Architecture.html) | Subsystem boundaries and dependency direction |
| Memory dataflow | [AgentNexus-Memory-Dataflow.html](AgentNexus-Memory-Dataflow.html) | STM compaction to LTM extraction and eviction |
| Governance and observability | [AgentNexus-Governance-Observability.html](AgentNexus-Governance-Observability.html) | 7 gates plus traces, alerts and health |
| Wiki engine | [AgentNexus-Wiki-Engine.html](AgentNexus-Wiki-Engine.html) | Wiki component interaction and verification |

## API Routes

The server exposes the following routes (net/http, prefix `/api`):

| Route Prefix | Implementation | Description |
| --- | --- | --- |
| `/api/session*`, `/api/chat*`, `/api/ws/agent` | `server.go`, `ws.go` | Sessions, chat, cancel/confirm, WebSocket |
| `/api/kb` | `kb_routes.go` | Knowledge base management |
| `/api/memory` | `server.go`, `routes_misc.go` | Memory management |
| `/api/skills` | `skill_routes.go` | Skill management |
| `/api/stats`, `/api/logs`, `/api/audit`, `/api/alerts` | `routes_misc.go` | Statistics, logs, audit, alerts |
| `/api/config` | `server.go`, `config_extra.go` | Configuration and LLM provider management |
| `/api/eval` | `eval_routes.go` | Evaluation tasks, suites and benchmarks |
| `/api/mcp` | `mcp_routes.go` | MCP status and tool management |
| `/api/hooks` | `hook_routes.go` | Hook listing and trust management |
| `/api/runtime` | `routes_misc.go` | Runtime status and shutdown |
| `/api/wiki` | `wiki_routes.go` | Hybrid Wiki + RAG knowledge management |
| `/api/session/{sid}/subagents` | `subagent_routes.go` | Subagent messages and cancellation |
