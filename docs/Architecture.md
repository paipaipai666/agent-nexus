> **[中文](Architecture.md) | [English](Architecture.en.md)**

# 🏗 整体架构

## 分层架构

```
┌───────────────────────────────────────────────────────────┐
│              CLI 层 (Typer + Rich)                          │
│  10 顶层命令 + 7 子命令组 = 83 个叶子命令                   │
│  nexus init / config / tui / stats / audit / serve          │
│  nexus health / alerts / sessions / version                 │
│  nexus kb / wiki / memory / logs / eval / skill / hooks     │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│              服务外观层 (Services)                           │
│  ChatService  │  SkillService  │  其他服务                   │
│  会话管理/事件  │  Skill 路由/前置 │  评测/配置/子代理/记忆查询    │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│           ReActAgent (FSM 驱动)                             │
│  6 状态 × 14 转移规则                                       │
│  CallingStrategy 三级: Native → JSON → Prompt JSON          │
│  AgentLLM (litellm 流式, 3 次指数退避)                       │
│  工具 batch 顺序执行, max_steps 只提示不硬终止               │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│         ToolRegistry 治理网关 (7 道关卡)                     │
│  RBAC → Schema → 限流 → 超时 → 风险 → HITL → 审计           │
│  15 内置工具 + 3 会话级 todo 工具 + MCP + 子代理隔离         │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│              本地基础设施层                                  │
│  ChromaDB(向量)  SQLite(关系型)  JSONL(追踪)                │
│  SentenceTransformers + BM25 + BGE-Reranker                │
│  bubblewrap / Seatbelt / Low-IL / Docker / 本地沙箱         │
│  外部浏览器 MCP 工具                                        │
└───────────────────────────────────────────────────────────┘
```

## 项目结构

```
agentnexus/
├── __main__.py              ── python -m 入口
├── app/runtime.py            ── AppRuntime 依赖组装
├── cli/                      ── Typer CLI 层
├── agents/                   ── ReActAgent + FSM
├── core/                     ── Settings + LLM
├── builtin_extensions/       ── 内置插件发现目录（当前为空）
├── capabilities/             ── 能力运行时（tools/skills/MCP 热重载）
├── eval/                     ── 基准套件与评测数据
├── evaluation/               ── 9 个评估器
├── memory/                   ── STM/LTM/版本控制/压缩/反射/卸载/投影/提取
├── observability/            ── Trace + Token 统计
├── prompts/                  ── 提示词模板
├── rag/                      ── ChromaDB 客户端/检索/分块
├── server/                   ── FastAPI API 服务器
├── services/                 ── 服务外观层
├── skills/                   ── Skill 发现/路由/运行时
├── storage/                  ── 存储抽象层
├── tools/                    ── 注册表/提供者/MCP
├── tui/                      ── Textual 界面
└── wiki/                     ── 混合 Wiki + RAG 知识管理
```

## 工具提供者 (Tool Providers)

系统使用 `ToolProvider` 协议，9 个提供者按顺序注册：

| 提供者 | 工具 | 说明 |
| --- | --- | --- |
| `MemoryToolProvider` | `memory_search`, `memory_save`, `history_search`, `memory_project_status` | 长期记忆检索/保存、历史原文检索、项目记忆状态 |
| `SearchToolProvider` | `grep_search`, `web_search`, `web_fetch`, `kb_search` | 搜索工具集 |
| `FilesystemToolProvider` | `file_read`, `file_list`, `file_write` | 文件操作 |
| `ExecutionToolProvider` | `shell_exec` | 代码执行 (沙箱) |
| `SubagentToolProvider` | `subagent_run` | 子代理委派 |
| `McpBridgeToolProvider` | MCP 动态导入 | 外部工具集成 |
| `TodoToolProvider` | `todo_add`, `todo_update`, `todo_list` | 待办事项管理 |
| `ReactionToolProvider` | `express_reaction` | 表情反馈（默认关闭） |
| `PlanModeToolProvider` | `exit_plan_mode` | 计划模式审批退出 |

## 服务启动顺序

`AppRuntime.build()` 按以下顺序组装所有组件：

1. 解析或创建 `ModuleHost`（六个可替换模块），并在组装期间激活
2. 触发 `BEFORE_APP_BUILD` 钩子
3. 创建 `AgentLLM`（agent 模块启用时）+ `ToolRegistry` + `ConfirmBridge`
4. 初始化 `MCPToolManager`（若启用），登记失败清理
5. 生成 `session_id`，创建 `SessionTodoList`
6. 通过 `modules.optional("agent")` 创建 `ReActAgent`
7. `register_all_tools()` — 注册 9 个提供者 + MCP + 会话级 `todo_*`
8. 创建 `MemoryManager` + `ConversationVersionManager`，按需恢复 STM
9. 创建会话级 Agent/Memory 工厂，并注入实时 MCP 上下文 provider
10. `SkillRegistry.discover()` — 扫描 skill 目录；创建 `SkillService`
11. 创建 `CapabilityRuntime`（tools/skills/MCP 热重载）
12. 触发 `AFTER_APP_BUILD` 钩子
13. 创建 `ChatService`，附加初始会话并采纳最近 50 个历史会话
14. 返回 `AppRuntime`；资源所有权从 `ExitStack` 移交调用方

构建失败时由 `ExitStack` 逆序关闭已创建的 MCP/Memory 资源，再关闭 `ModuleHost`，随后重新抛出原始异常。

> 见 [ReAct Agent](ReAct-Agent.md) 了解 FSM 细节，[工具治理](Tool-Governance.md) 了解 7 道关卡，[MCP 集成](MCP-Integration.md) 了解外部浏览器工具接入，[应用运行时](App-Runtime.md) 了解完整组装流程。

## 模块详细文档

| 模块 | 文档 | 说明 |
| --- | --- | --- |
| Core 核心 | [Core-Detailed.md](Core-Detailed.md) | 配置、LLM、能力检测、钩子、Provider |
| App Runtime | [App-Runtime.md](App-Runtime.md) | 统一组装层、依赖注入、生命周期管理 |
| Agents 代理 | [Agents-Detailed.md](Agents-Detailed.md) | FSM 状态机、6 状态 × 14 转移、三级策略 |
| Tools 工具 | [Tools-Detailed.md](Tools-Detailed.md) | 7 道关卡、9 个提供者、MCP |
| Skills 技能 | [Skills-Detailed.md](Skills-Detailed.md) | 发现、路由、运行时、SKILL.md 格式 |
| Memory + RAG | [Memory-RAG-Detailed.md](Memory-RAG-Detailed.md) | STM/LTM/版本/压缩 + RAG 检索/重排 |
| Wiki 系统 | [Wiki-System-Detailed.md](Wiki-System-Detailed.md) | 混合 Wiki+RAG、机械验证、图传播、校准 |
| Prompts 提示词 | [Prompts-Detailed.md](Prompts-Detailed.md) | 模板加载、片段组合 |
| Evaluation 评估 | [Evaluation-Detailed.md](Evaluation-Detailed.md) | 9 个评估器、任务系统 |
| Observability | [Observability-Detailed.md](Observability-Detailed.md) | Trace/Token 统计/审计/告警 |
| Extensions 扩展 | [Extensions-Detailed.md](Extensions-Detailed.md) | 插件系统、能力运行时 |
| Server + Services | [Server-Services-Detailed.md](Server-Services-Detailed.md) | FastAPI 服务器、服务外观层 |
| Storage | [Storage-Detailed.md](Storage-Detailed.md) | ChromaDB、SQLite 存储抽象 |
| CLI + TUI | [CLI-TUI-Detailed.md](CLI-TUI-Detailed.md) | 83 个 CLI 命令、Textual TUI |
| MCP 集成 | [MCP-Integration.md](MCP-Integration.md) | 动态工具导入 |

## 架构图

交互式 HTML 图（浏览器直接打开，支持明暗主题 + 导出 PNG/SVG/PDF）：

| 图 | 文件 | 说明 |
| --- | --- | --- |
| 运行时架构 | [AgentNexus-Runtime-Architecture.html](AgentNexus-Runtime-Architecture.html) | 分层调用链：CLI/TUI/Desktop → Agent → 工具 → 存储 |
| 子系统架构 | [AgentNexus-Subsystems-Architecture.html](AgentNexus-Subsystems-Architecture.html) | 子系统边界与依赖方向 |
| 记忆数据流 | [AgentNexus-Memory-Dataflow.html](AgentNexus-Memory-Dataflow.html) | STM 压缩金字塔 → LTM 提取/驱逐 |
| 治理与可观测 | [AgentNexus-Governance-Observability.html](AgentNexus-Governance-Observability.html) | 7 道关卡 + Trace/告警/健康检查 |
| Wiki 引擎 | [AgentNexus-Wiki-Engine.html](AgentNexus-Wiki-Engine.html) | Wiki 内部组件交互与验证管道 |

## API 路由

服务器提供以下 REST 路由（FastAPI，前缀 `/api`）：

| 路由前缀 | 模块 | 说明 |
| --- | --- | --- |
| `/api` | chat, alerts | 聊天接口、告警 |
| `/api/kb` | knowledge | 知识库管理 |
| `/api/memory` | memory | 记忆管理 |
| `/api/skills` | skills | Skill 管理 |
| `/api/stats` | stats | 统计信息 |
| `/api/config` | config | 配置管理 |
| `/api/audit` | audit | 审计日志 |
| `/api/eval` | eval_routes | RAG 评估 |
| `/api/mcp` | mcp | MCP 工具管理 |
| `/api/hooks` | hooks | 钩子 journal 与信任管理 |
| `/api/version` | version | 版本信息 |
| `/api/runtime` | runtime | 运行时状态 |
| `/api/wiki` | wiki | 混合 Wiki + RAG 知识管理 |
