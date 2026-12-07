> **[中文](App-Runtime.md) | [English](App-Runtime.en.md)**

# 🧩 App Runtime

## Overview

`app.Runtime` is the **unified assembly layer** of AgentNexus. It turns configuration, SQLite storage, RAG, Wiki, skills, hooks, MCP, evaluation, and session lifecycle into one application instance. The CLI, TUI, server, and desktop backend all read dependencies from this Runtime.

**File**: `go/internal/app/runtime.go`

**Design principles**:

- Explicit dependencies: `Runtime` holds services in exported fields; `Session` holds one session's Agent, memory, version manager, todo list, and toolkit.
- Fail fast during construction: `NewRuntime` closes already-opened resources and returns an error when opening a database or building a service fails.
- Sessions are created lazily: Runtime startup creates no Agent; `CreateSession` / `RestoreSession` assemble tools, memory, and the Agent for a concrete workspace.

## Core Types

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
    // private: subagents, subagentSem, confirmations, ltm, ...
}
```

Key `Session` fields:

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
    // private: running, cancel, lastRunID, submissions, emit, ...
}
```

## Assembly Flow: NewRuntime

`app.NewRuntime(cfg)` builds global services in this order:

| Step | Operation | Description |
|------|-----------|-------------|
| 1 | Open memory store | `store.OpenMemory(cfg.MemoryDBPath)` |
| 2 | Open RAG catalog | `store.OpenCatalog(cfg.RAGCatalogDBPath)`; closes the memory store on failure |
| 3 | Build RAG | `rag.NewCatalog` → `rag.NewEmbedder` → `rag.NewService`; inject `agent.NewLLMClient`, reranker, and query-enhancement switches |
| 4 | Build Wiki | `wiki.NewStore` + `wiki.NewService`, sharing the RAG catalog and embedder |
| 5 | Build skills | `skills.FromConfig(home, cfg.ExtensionsDirs, cwd, cfg.SkillsDefaultNamespace)` + `skills.NewService` |
| 6 | Build hooks | `hooks.NewManager(cfg, home, cwd)` |
| 7 | Build MCP | `mcp.NewManager(cfg)`; entrypoints call `runtime.MCP.Start()` |
| 8 | Build evaluation | `eval.NewService(cfg.TracesDir, nil, judgeFn)` and install `runtime.evalRunner` |
| 9 | Initialize fields | `Sessions`, audit, subagent maps, confirmations, subagent semaphore |
| 10 | Return | `*app.Runtime` |

`NewRuntime` does not start MCP and creates no session. `nexus serve` and the TUI call `MCP.Start()` explicitly after receiving the Runtime.

## Session Assembly: CreateSession

`Runtime.CreateSession(skill, profile, workspace)` creates a session for one workspace:

| Step | Operation | Description |
|------|-----------|-------------|
| 1 | Normalize workspace | Empty value falls back to `os.Getwd()`; validate the directory and call `store.NormalizeWorkspace` |
| 2 | Generate session ID | `store.NewSessionID()` |
| 3 | Validate skill | Return an error when the requested skill does not exist |
| 4 | Version manager | `store.NewVersionManager(memoryStore, sessionID, workspace, profile)` |
| 5 | Session todo | `tools.NewTodoList(memoryStore.DB, sessionID)` |
| 6 | LLM client | `agent.NewLLMClient(cfg)`: resolve the active model and detect/cache capabilities |
| 7 | Memory | `memory.NewShortTerm` + `memory.NewLongTerm` + `memory.NewManager` |
| 8 | Tool registry | `tools.NewRegistry` with a HITL approver; `tools.NewToolkit` gets Todo/Memory/RAG |
| 9 | Register tools | `RegisterCoreTools` → `RegisterWebTools` → `MCP.RegisterTools` → `registerSubagentTool` |
| 10 | Create Agent | `agent.New(cfg, client, registry, workspace)`, wiring Todo, Memory, Hooks, confirm/plan callbacks, and context recorder |
| 11 | Inject context | Live MCP context provider, skill context, plan-mode callback, usage stats |
| 12 | Skill routing | If auto-routing is enabled, register the `SkillRouter` closure (score and margin thresholds) |
| 13 | Cache limits | Store `client.Caps.MaxContextTokens` in `session.ctxMax` |

`RestoreSession(sessionID, workspace)` returns an existing in-memory session immediately; otherwise it validates the stored session, restores workspace and profile, and runs the same `initializeSession`.

## Lifecycle

```go
runtime, err := app.NewRuntime(cfg)
if err != nil { ... }
defer runtime.Close()

session, err := runtime.CreateSession("", "tui", workspace)
```

`Runtime.Close()`:

1. Iterates `Sessions` and closes each `memory.Manager`;
2. Closes `MCP`;
3. Closes `MemoryStore` and `Catalog`.

The CLI/TUI and server call `Close()` explicitly on exit. `Runtime` has no context-manager semantics and uses no resource stack.

## Module Boundaries

The Go version uses packages directly. The six conceptual modules map to packages held by `app.Runtime`:

| Conceptual module | Go packages | Runtime field |
|------|-------------|---------------|
| agent | `internal/agent`, `internal/agents` | `Session.Agent` |
| short_term / long_term | `internal/memory` | `Session.Memory` |
| RAG / knowledge | `internal/rag`, `internal/store` | `RAG`, `Catalog` |
| wiki | `internal/wiki` | `Wiki` |
| evaluation | `internal/eval` | `Eval` |
| observability | `internal/trace`, `internal/observability` | Agent `Tracer`, `Audit`, Hooks |

`config.ModulesConfig` still carries selection fields for `agent`, `short_term`, `long_term`, `wiki`, `evaluation`, and `observability` for configuration compatibility and `wiki_enabled` mapping; the current Go Runtime constructs each service directly and does not skip construction based on these fields.

## Sessions and Memory

**Historical sessions**: `Runtime.RecentSessions(limit, offset, query)` reads recent sessions across workspaces from `MemoryStore`; `RestoreSession` restores one on demand.

**Short-term memory**: created by `memory.NewShortTerm(50, 0, "")` and maintained by `memory.Manager` through `InitSession` / `MaybeCompact`. Version management stores messages and checkpoints separately.

**Long-term memory**: `memory.NewLongTerm` binds `memory.db` and the RAG embedder; `Runtime.LongTermMemory()` lazily loads a shared instance.

## Usage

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

`nexus serve` listens on `127.0.0.1:18765` by default; `--host` and `--port` override it. It generates a per-process WebSocket auth token unless `--no-auth` is set. The server calls `Runtime.CreateSession` / `RestoreSession` per request.

## Module Relationships

| Module | Relationship |
|--------|--------------|
| `config` | `Config` provides model, path, MCP, skill, RAG, Wiki, Persona and other settings |
| `store` | `MemoryStore` and `Catalog` are the SQLite base for sessions, versions, vectors and Wiki tables |
| `agent` / `agents` | The per-session `agent.Agent` drives the FSM run loop |
| `tools` | One `Registry` and `Toolkit` per session, delegating to session todos and memory tools |
| `memory` | Per-session `memory.Manager`; long-term memory shares the RAG embedder |
| `rag` / `wiki` | Runtime-level services used by the knowledge base, Wiki and `kb_search` |
| `skills` | Runtime-level registry/service providing skill context and auto-routing |
| `hooks` | Runtime-level command hook manager invoked by the Agent on key events |
| `mcp` | Runtime-level MCP manager registering external tools into each session |
| `eval` | Runtime-level evaluation service; `evalRunner` executes tasks in a temporary session |