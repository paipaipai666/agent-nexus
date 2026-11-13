> **[中文](App-Runtime.md) | [English](App-Runtime.en.md)**

# 🧩 App Runtime

## Overview

`AppRuntime` is the **unified assembly layer** of AgentNexus. It turns LLM, tools, agents, memory, skills, Wiki, evaluation, and observability into one application instance shared by the CLI, TUI, and Server entry points.

Assembly is built on **six replaceable modules** (`agentnexus/core/modules.py`): `agent`, `short_term`, `long_term`, `wiki`, `evaluation`, and `observability`. Disabled modules are never imported; selection comes from `Settings.modules` or from factories injected through `ModuleFactories`.

**Design principles**:

- Explicit dependencies: implementations receive `settings`, `llm`, `tools`, `session_id`, `workspace_path`, and other dependencies through `ModuleContext`.
- Resource ledger: `build()` registers heavy resources such as MCP and memory in an `ExitStack`; failures release them in reverse order, while success calls `pop_all()` to transfer ownership to the runtime.
- Entry points own the activation scope: `build()` activates `ModuleHost` only during assembly. The CLI wraps an entire invocation with `ModuleCommandGroup`; the server activates modules per request through `RuntimeContextMiddleware`.

## Assembly Flow

```text
AppRuntime.build()
  │
  ├─ ModuleHost (agent / short_term / long_term / wiki / evaluation / observability)
  ├─ Settings
  ├─ AgentLLM ─────────────── created only when the agent module is enabled
  ├─ ToolRegistry + ConfirmBridge
  ├─ MCPToolManager ──────── optional; start() runs immediately
  ├─ SessionTodoList ─────── SQLite-backed per-session todo list
  ├─ ReActAgent ──────────── modules.optional("agent")
  ├─ register_all_tools() ── 9 providers + MCP + todo
  ├─ MemoryManager + ConversationVersionManager
  ├─ SkillRegistry + SkillService
  ├─ CapabilityRuntime ───── hot reload for tools / skills / MCP
  ├─ ChatService ─────────── sessions, events, run lifecycle
  └─ ExitStack ───────────── closes MCP / memory, then ModuleHost, on failure
```

## Core Class

**File**: `agentnexus/app/runtime.py`

```python
@dataclass
class AppRuntime:
    settings: Settings
    llm: AgentLLM | None
    executor: ToolRegistry
    agent: Any
    memory_manager: MemoryManager | None
    version_manager: ConversationVersionManager
    mcp_manager: MCPManager | None
    capability_runtime: CapabilityRuntime
    chat: ChatService
    skill: SkillService
    subagent_confirm: ConfirmBridge
    session_id: str
    wiki_service: WikiService | None = None
    modules: ModuleHost | None = None
```

`wiki_service` is reserved: the server resolves the Wiki implementation on demand through `ModuleHost` (`deps.get_wiki_service()`); the builder does not create it.

## Core Method: build()

`AppRuntime.build()` is a classmethod that assembles components in this order:

| Step | Operation | Description |
|------|-----------|-------------|
| 1 | Resolve `ModuleHost` | Use the supplied host, or create one from `settings` / `module_factories` |
| 2 | Activate and fire `BEFORE_APP_BUILD` | Bind module selection for the assembly scope |
| 3 | Create core dependencies | `AgentLLM` (when agent is enabled), `ToolRegistry`, `ConfirmBridge` |
| 4 | Create the MCP manager | `create_mcp_manager_from_settings()` calls `start()` immediately; registered for failure cleanup |
| 5 | Generate `session_id` | `{profile}_{uuid12}` unless supplied |
| 6 | Create `SessionTodoList` | SQLite-backed, bound to the current session |
| 7 | Create the build-time agent | `modules.optional("agent", ModuleContext(...))`; custom factories supported |
| 8 | Register tools | `register_all_tools()`: 9 providers + MCP + session-scoped `todo_*` |
| 9 | Normalize the workspace | Falls back to `Path.cwd()` when `workspace_path` is omitted |
| 10 | Create memory and version management | `MemoryManager` (registered for cleanup) + `ConversationVersionManager` |
| 11 | Restore short-term memory | Reads the head STM snapshot when `restore_session=True` |
| 12 | Install the MCP context provider | Resolves `auto_context()` at prompt-build time |
| 13 | Create per-session factories | Each session gets its own Agent / MemoryManager |
| 14 | Discover skills | `SkillRegistry.discover()` + `SkillService` |
| 15 | Create the capability runtime | `CapabilityRuntime` reloads tools / skills / MCP at runtime |
| 16 | Fire `AFTER_APP_BUILD` | Allows hooks to observe the assembled runtime |
| 17 | Create the service layer | `ChatService`, with the initial session attached |
| 18 | Adopt historical sessions | Loads handles for the 50 most recent sessions; STM is restored lazily by `ensure_session_restored()` |
| 19 | Return the runtime | `ExitStack.pop_all()` transfers resource ownership to the caller |

On failure:

1. The `ExitStack` closes MCP managers, MemoryManagers, and other created resources in reverse order;
2. `ModuleHost` closes module implementations;
3. The original exception is re-raised; cleanup errors are logged only.

## Module Boundaries

`ModuleHost` manages six modules. Defaults come from `Settings.modules`:

| Module | Default | Description |
|--------|---------|-------------|
| `agent` | enabled | `ReActAgent`; when disabled, read-only services still run but sessions cannot execute tasks |
| `short_term` | enabled | Per-session short-term memory; falls back to `TurnMemory` when disabled |
| `long_term` | enabled | SQLite + vector long-term memory |
| `wiki` | disabled | Hybrid Wiki + RAG service |
| `evaluation` | enabled | Evaluation service and evaluators |
| `observability` | enabled | Trace, audit, and alerting backend |

Replace an implementation in two ways:

```python
from agentnexus.core.modules import ModuleFactories

factories = ModuleFactories(agent=my_agent_factory)
runtime = AppRuntime.build(module_factories=factories)
```

Or set `modules.<name>.factory` to `package.module:factory` in `config.yaml`. `ModuleFactories.disabled()` builds a runtime with no optional implementations.

## Sessions and Memory

**Build-time restore**: with `restore_session=True`, `_restore_memory_from_version()` injects the head STM snapshot from `ConversationVersionManager` into `MemoryManager.short_term`.

**Historical session adoption**: `build()` puts the 50 most recent `SessionHandle` objects into `ChatService` (the desktop per-session workspace model lists sessions across all workspaces). These handles carry no STM; context is injected when a WebSocket connects or the restore flow calls `ChatService.ensure_session_restored()`.

## Lifecycle

```python
def close(self) -> None:
    chat.close()        # cancel active runs, close every session MemoryManager
    mcp_manager.close() # stop the MCP event loop and connections
    modules.close()     # close ModuleHost instances in reverse order
```

- `close()` is idempotent and guarded by `_closed`.
- `with AppRuntime.build(...) as runtime:` re-activates `ModuleHost` for the scope and calls `close()` on exit.
- Without `with`, callers must call `runtime.close()` on every exit path.

## Usage

### CLI / TUI

```python
from agentnexus.app import AppRuntime

runtime = AppRuntime.build(profile="tui")
try:
    result = runtime.chat.send_message(runtime.session_id, "Hello")
finally:
    runtime.close()
```

### Context Manager

```python
with AppRuntime.build(
    profile="tui",
    session_id="my_session_123",
    restore_session=True,
) as runtime:
    result = runtime.chat.send_message(runtime.session_id, "Continue our conversation")
```

### Server Mode

```python
runtime = AppRuntime.build(profile="server")
```

With `profile="server"`:

- `llm.silent = True`;
- the agent's streaming output callback becomes a no-op;
- `RuntimeContextMiddleware` activates `runtime.modules` inside every HTTP/WebSocket request.

### Custom Modules

```python
from agentnexus.app import AppRuntime
from agentnexus.core.modules import ModuleFactories

with AppRuntime.build(module_factories=ModuleFactories.disabled()) as runtime:
    assert runtime.llm is None
    assert runtime.agent is None
```

## Module Relationships

| Module | Relationship |
|--------|--------------|
| `core/modules` | `ModuleHost`, `ModuleContext`, `ModuleFactories`, six module boundaries |
| `core` | `Settings`, `AgentLLM`, hooks, telemetry facade |
| `agents` | Build-time agent and per-session agent factory |
| `tools` | `ToolRegistry`, 9 `ToolProvider`s, MCP, `SessionTodoList` |
| `memory` | `MemoryManager`, `ConversationVersionManager`, STM restore |
| `skills` | `SkillRegistry`, `SkillService` |
| `capabilities` | `CapabilityRuntime`: hot reload for tools / skills / MCP |
| `services` | `ChatService`, `SkillService`, and other service modules |
| `server` | `deps.get_*` resolves services through `runtime.modules` / runtime fields |
| `core/hooks` | `BEFORE_APP_BUILD` / `AFTER_APP_BUILD` |
