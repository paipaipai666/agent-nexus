> **[中文](App-Runtime.md) | [English](App-Runtime.en.md)**

# 🧩 应用运行时 (App Runtime)

## 概述

`AppRuntime` 是 AgentNexus 的**统一组装层**，负责把 LLM、工具、Agent、记忆、技能、Wiki、评估与可观测性组装成一个应用实例。它是 CLI、TUI、Server 三个入口共享的依赖注入容器。

组装建立在**六个可替换模块**之上（`agentnexus/core/modules.py`）：`agent`、`short_term`、`long_term`、`wiki`、`evaluation`、`observability`。未启用的模块不会被 import；选择结果可以来自 `Settings.modules`，也可以由 `ModuleFactories` 直接注入实现。

**设计原则**：

- 依赖显式传递：模块实现通过 `ModuleContext` 接收 `settings`、`llm`、`tools`、`session_id`、`workspace_path` 等依赖。
- 构建期资源记账：`build()` 使用 `ExitStack` 登记 MCP 与记忆等重量级资源；构建失败时逆序释放，成功时 `pop_all()` 把所有权交给 runtime。
- 入口层负责激活作用域：`build()` 只在组装期间激活 `ModuleHost`；CLI 由 `ModuleCommandGroup` 包裹整次调用，Server 由 `RuntimeContextMiddleware` 按请求激活。

## 组装流程

```text
AppRuntime.build()
  │
  ├─ ModuleHost (agent / short_term / long_term / wiki / evaluation / observability)
  ├─ Settings
  ├─ AgentLLM ─────────────── 仅 agent 模块启用时创建
  ├─ ToolRegistry + ConfirmBridge
  ├─ MCPToolManager ──────── 可选；创建后立即 start()
  ├─ SessionTodoList ─────── SQLite 会话级待办
  ├─ ReActAgent ──────────── modules.optional("agent")
  ├─ register_all_tools() ── 9 个提供者 + MCP + todo
  ├─ MemoryManager + ConversationVersionManager
  ├─ SkillRegistry + SkillService
  ├─ CapabilityRuntime ───── tools / skills / MCP 热重载
  ├─ ChatService ─────────── 会话、事件、运行生命周期
  └─ ExitStack ───────────── 失败时关闭 MCP / Memory，再关闭 ModuleHost
```

## 核心类

**文件**：`agentnexus/app/runtime.py`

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

`wiki_service` 是预留字段：Server 端的 `deps.get_wiki_service()` 通过 `ModuleHost` 按需解析 Wiki 实现，构建器本身不创建它。

## 核心方法：build()

`AppRuntime.build()` 是类方法，按以下顺序组装：

| 步骤 | 操作 | 说明 |
|------|------|------|
| 1 | 解析 `ModuleHost` | 使用调用方传入的 host，或按 `settings` / `module_factories` 新建 |
| 2 | 激活并触发 `BEFORE_APP_BUILD` | 组装期间绑定模块选择 |
| 3 | 创建核心依赖 | `AgentLLM`（agent 启用时）、`ToolRegistry`、`ConfirmBridge` |
| 4 | 创建 MCP 管理器 | `create_mcp_manager_from_settings()` 内部立即 `start()`；登记失败清理 |
| 5 | 生成 `session_id` | 格式 `{profile}_{uuid12}`；调用方也可显式传入 |
| 6 | 创建 `SessionTodoList` | SQLite 持久化，绑定当前会话 |
| 7 | 创建构建期 Agent | `modules.optional("agent", ModuleContext(...))`，支持自定义 factory |
| 8 | 注册工具 | `register_all_tools()`：9 个提供者 + MCP + 会话级 `todo_*` |
| 9 | 规整工作区 | 未传 `workspace_path` 时回退到 `Path.cwd()` |
| 10 | 创建记忆与版本管理 | `MemoryManager`（登记失败清理）+ `ConversationVersionManager` |
| 11 | 恢复短期记忆 | `restore_session=True` 时读取 head STM 快照 |
| 12 | 注入 MCP 上下文 | 注册实时 provider，prompt 构建时再读取 `auto_context()` |
| 13 | 创建会话工厂 | 每个会话独立创建 Agent / MemoryManager 的闭包 |
| 14 | 发现技能 | `SkillRegistry.discover()` + `SkillService` |
| 15 | 创建能力运行时 | `CapabilityRuntime` 负责 tools / skills / MCP 的运行时重载 |
| 16 | 触发 `AFTER_APP_BUILD` | 允许钩子观察组装结果 |
| 17 | 创建服务层 | `ChatService`，并附加初始会话 |
| 18 | 采纳历史会话 | 读取最近 50 个会话的 handle；STM 由 `ensure_session_restored()` 按需恢复 |
| 19 | 返回 runtime | `ExitStack.pop_all()`，资源所有权移交调用方 |

构建失败时：

1. `ExitStack` 逆序关闭已创建的 MCP manager、MemoryManager 等；
2. 关闭 `ModuleHost`（释放模块实现）；
3. 重新抛出原始异常，清理阶段的异常只记录日志。

## 模块边界

`ModuleHost` 管理六个模块，默认选择来自 `Settings.modules`：

| 模块 | 默认 | 说明 |
|------|------|------|
| `agent` | 启用 | `ReActAgent`；禁用后 runtime 仍可运行只读服务，但会话无法执行任务 |
| `short_term` | 启用 | 会话短期记忆；禁用时回退到 `TurnMemory` |
| `long_term` | 启用 | SQLite + 向量长期记忆 |
| `wiki` | 关闭 | 混合 Wiki + RAG 服务 |
| `evaluation` | 启用 | 评估服务与评估器 |
| `observability` | 启用 | Trace、审计、告警后端 |

替换实现有两种方式：

```python
from agentnexus.core.modules import ModuleFactories

factories = ModuleFactories(agent=my_agent_factory)
runtime = AppRuntime.build(module_factories=factories)
```

或在 `config.yaml` 的 `modules.<name>.factory` 中写 `package.module:factory`。`ModuleFactories.disabled()` 可构造无任何可选实现的运行时。

## 会话与记忆

**构建期恢复**：`restore_session=True` 调用 `_restore_memory_from_version()`，把 `ConversationVersionManager` 的 head STM 快照注入 `MemoryManager.short_term`。

**历史会话采纳**：`build()` 会把数据库中最近 50 个会话的 `SessionHandle` 放入 `ChatService`（桌面端按会话工作区模型查询，不限制工作区）。这些 handle 不加载 STM；WebSocket 连接或恢复流程调用 `ChatService.ensure_session_restored()` 时才注入上下文。

## 生命周期

```python
def close(self) -> None:
    chat.close()        # 取消运行中的任务，关闭每个会话的 MemoryManager
    mcp_manager.close() # 停止 MCP 事件循环与连接
    modules.close()     # 逆序关闭 ModuleHost 创建的实例
```

- `close()` 幂等，由 `_closed` 标记保护。
- `with AppRuntime.build(...) as runtime:` 会在作用域内重新激活 `ModuleHost`，退出时调用 `close()`。
- 不使用 `with` 时，调用方必须在退出路径显式 `runtime.close()`。

## 使用方式

### CLI / TUI

```python
from agentnexus.app import AppRuntime

runtime = AppRuntime.build(profile="tui")
try:
    result = runtime.chat.send_message(runtime.session_id, "你好")
finally:
    runtime.close()
```

### 上下文管理器

```python
with AppRuntime.build(
    profile="tui",
    session_id="my_session_123",
    restore_session=True,
) as runtime:
    result = runtime.chat.send_message(runtime.session_id, "继续上次的对话")
```

### Server 模式

```python
runtime = AppRuntime.build(profile="server")
```

`profile="server"` 会：

- 设置 `llm.silent = True`；
- 把 agent 的流式输出回调置为空操作；
- 由 `RuntimeContextMiddleware` 在每个 HTTP/WebSocket 请求内激活 `runtime.modules`。

### 自定义模块

```python
from agentnexus.app import AppRuntime
from agentnexus.core.modules import ModuleFactories

with AppRuntime.build(module_factories=ModuleFactories.disabled()) as runtime:
    assert runtime.llm is None
    assert runtime.agent is None
```

## 与其他模块的关系

| 模块 | 关系 |
|------|------|
| `core/modules` | `ModuleHost`、`ModuleContext`、`ModuleFactories`、六个模块边界 |
| `core` | `Settings`、`AgentLLM`、钩子与遥测门面 |
| `agents` | 构建期 Agent 与会话级 Agent 工厂 |
| `tools` | `ToolRegistry`、9 个 `ToolProvider`、MCP、`SessionTodoList` |
| `memory` | `MemoryManager`、`ConversationVersionManager`、STM 恢复 |
| `skills` | `SkillRegistry`、`SkillService` |
| `capabilities` | `CapabilityRuntime`：tools / skills / MCP 热重载 |
| `services` | `ChatService`、`SkillService` 及其他服务模块 |
| `server` | `deps.get_*` 通过 `runtime.modules` / runtime 字段解析服务 |
| `core/hooks` | `BEFORE_APP_BUILD` / `AFTER_APP_BUILD` |
