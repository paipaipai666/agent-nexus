> 中文版（暂无英文版）

# 🌐 Server + Services 模块（详细版）

## 概述

- **Server**：基于 FastAPI 的 HTTP/WebSocket API，供桌面端与外部客户端使用。
- **Services**：CLI、TUI、Server 共享的服务接口。当前没有聚合所有服务的 `AppServices` 数据类；服务以独立模块和 `ChatService` / `SkillService` 的形式存在。

## Server 模块

### 架构

```
┌─────────────────────────────────────────────────────────────┐
│                    FastAPI Application                        │
│  RuntimeContextMiddleware → 每个请求激活 runtime.modules      │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐     │
│  │ Routes   │  │ Auth     │  │WebSocket │  │ Health   │     │
│  │ REST API │  │ 认证     │  │ 实时通信 │  │ 健康检查 │     │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘     │
└─────────────────────────────────────────────────────────────┘
```

应用生命周期由 `create_app()` 的 `lifespan` 管理：启动时构建 `AppRuntime`（或使用注入的 runtime），关闭时取消运行中的任务、关闭 ChatService 与 ModuleHost。

### API 路由

| 路由前缀 | 模块 | 说明 |
| --- | --- | --- |
| `/api` | chat, alerts | 聊天接口、告警 |
| `/api/kb` | knowledge | 知识库管理 |
| `/api/memory` | memory | 记忆管理 |
| `/api/skills` | skills | Skill 管理 |
| `/api/stats` | stats | 统计信息 |
| `/api/config` | config | 配置管理 |
| `/api/audit` | audit | 审计日志 |
| `/api/eval` | eval_routes | 评估与基准 |
| `/api/mcp` | mcp | MCP 工具管理 |
| `/api/hooks` | hooks | 钩子 journal 与信任管理 |
| `/api/version` | version | 版本信息 |
| `/api/runtime` | runtime | 运行时状态、关闭 |
| `/api/wiki` | wiki | 混合 Wiki + RAG 知识管理 |

### 依赖注入

`agentnexus/server/deps.py` 提供 FastAPI `Depends` 工厂：

| 工厂 | 来源 |
| --- | --- |
| `get_runtime()` | 当前请求绑定的 `AppRuntime` |
| `get_ltm()` | `runtime.modules` 选中的 `long_term` |
| `get_wiki_service()` | `runtime.modules` 选中的 `wiki` |
| `get_mcp_manager()` | `runtime.mcp_manager`，缺失时返回 404 |
| `get_mcp_manager_optional()` | `runtime.mcp_manager`，允许为 `None` |

### 核心文件

| 文件 | 职责 |
| --- | --- |
| `app.py` | FastAPI 应用创建、lifespan、中间件 |
| `auth.py` | 认证 |
| `deps.py` | 请求级依赖工厂 |
| `error_handlers.py` | `APIError` → HTTP 状态码 |
| `health_checks.py` | 系统健康检查 |
| `routes/` | 各领域 REST/WebSocket 路由 |

## Services 模块

### 导出接口

`agentnexus/services/__init__.py`：

```python
from agentnexus.services.chat import AgentEvent, ChatService, RunHandle, SessionHandle
from agentnexus.services.skill import SkillService, SkillStatus
from agentnexus.services.turn import TurnRecord, TurnRuntime
```

### ChatService

```python
class ChatService:
    def __init__(
        self,
        agent_factory,              # (session_id) -> agent
        memory_factory_builder,     # (session_id) -> () -> MemoryManager
        version_manager,
        skill_service=None,
        tool_executor=None,
        capability_runtime=None,
        modules=None,
    ): ...

    def send_message(self, session_id, text, on_run_started=None, *,
                     attachments=None, client_message_id=None) -> RunHandle: ...
```

职责：

- 会话注册与切换（`start_session` / `attach_session` / `ensure_session_restored` / `delete_session`）；
- 每个会话独立创建 Agent 与 MemoryManager；
- 运行生命周期（`begin_turn`、取消、恢复、事件队列、timeline 持久化）；
- 技能、计划模式、推理强度、子代理注册表的会话级状态；
- `close()` 取消所有运行并关闭各会话的 MemoryManager。

`send_message()` 返回 `RunHandle`；答案与工具事件通过 `AgentEvent` 队列（同步与异步两套）消费，WebSocket 路由负责转发。

### 其他服务模块

| 模块 | 职责 |
| --- | --- |
| `chat.py` | 会话、运行、事件、恢复、计划模式、子代理编排 |
| `skill.py` | 技能发现结果的会话级路由与前置上下文 |
| `eval.py` | `EvalService`：任务/套件/基线/报告管理 |
| `configuration.py` | 配置读写、LLM Provider 管理、扩展状态如实上报 |
| `memories.py` | 终端与 HTTP 共用的记忆查询 |
| `subagents.py` | 子代理注册表与运行上下文 |
| `wiki.py` | Wiki 服务按 ModuleHost 解析 |
| `turn.py` | 回合运行时与持久化记录 |
| `collaboration.py` | 子代理协作消息 |
| `inspection.py` | 运行时检查辅助 |

## 依赖关系

```
FastAPI Server (server/)
    ├── Routes (server/routes/)
    │       ├── chat → ChatService
    │       ├── knowledge → RAG / KB 服务
    │       ├── skills → SkillService
    │       ├── eval → EvalService
    │       └── config → configuration 模块
    ├── deps → AppRuntime / ModuleHost
    ├── Auth (server/auth.py)
    └── Health (server/health_checks.py)

AppRuntime (app/runtime.py)
    ├── ChatService (services/chat.py)
    │       ├── agent_factory → ReActAgent (agents/)
    │       ├── memory_factory → MemoryManager (memory/)
    │       ├── ConversationVersionManager (memory/)
    │       ├── SkillService (services/skill.py)
    │       ├── ToolRegistry (tools/)
    │       └── CapabilityRuntime (capabilities/)
    ├── SkillService
    │       └── SkillRegistry (skills/)
    └── ModuleHost (core/modules.py)
            ├── agent / short_term / long_term
            └── wiki / evaluation / observability
```
