> **[中文](Architecture.md) | [English](Architecture.en.md)**

# 🏗 整体架构

## 分层架构

```
┌───────────────────────────────────────────────────────────┐
│              入口层                                          │
│  CLI / TUI (Cobra + Bubble Tea)                             │
│  nexus init / config / tui / stats / audit / serve ...      │
│  HTTP/WebSocket Server (net/http)                           │
│  Desktop backend (go/cmd/agentnexus)                        │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│           app.Runtime 依赖组装                               │
│  Config · MemoryStore · Skills · Hooks · MCP · Eval           │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│           agent.Agent (FSM 驱动)                             │
│  6 状态 × 14 转移规则 (go/internal/agents)                   │
│  CallingStrategy 三级: Native → JSON → Prompt JSON          │
│  agent.LLMClient (OpenAI/Anthropic 流式, 3 次重试)           │
│  工具按批顺序执行；max_steps 到达后以答案收尾                 │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│         tools.Registry 治理网关 (7 道关卡)                   │
│  RBAC → Enabled → Schema → 限流 → HITL → 超时 → 审计         │
│  内置文件/搜索/执行/记忆/待办/Web/子代理/计划工具 + MCP        │
└──────────────────┬────────────────────────────────────────┘
                   │
┌──────────────────▼────────────────────────────────────────┐
│              本地基础设施层                                  │
│  SQLite (memory.db) · JSONL (traces)                          │
│  shell 原生沙箱 / Docker 后端 · MCP 外部工具                 │
└───────────────────────────────────────────────────────────┘
```

## 项目结构

```text
go/
├── cmd/nexus                ── CLI 入口
├── cmd/agentnexus           ── 桌面端后端入口
├── internal/agent           ── ReAct 执行循环、LLM 客户端、工具调用
├── internal/agents          ── FSM、转移表、决策函数、能力追踪
├── internal/app             ── Runtime 依赖组装与会话生命周期
├── internal/capabilities    ── 能力探测缓存与运行时状态
├── internal/cli             ── Cobra CLI 与 Bubble Tea TUI
├── internal/config          ── 配置加载、环境变量覆盖与校验
├── internal/domain          ── 消息、工具调用等共享类型
├── internal/eval            ── 评估器、数据集与基准
├── internal/hooks           ── 命令钩子的发现、信任与执行
├── internal/jsonx           ── 容错 JSON 解析与修复
├── internal/llm             ── OpenAI / Anthropic 传输层
├── internal/mcp             ── MCP 服务器、工具与提示词
├── internal/memory          ── STM/LTM/压缩/反射/投影
├── internal/observability   ── 统计、告警、审计日志、漂移检测
├── internal/pii             ── PII 检测与脱敏
├── internal/prompts         ── 系统提示词、片段与评估模板
├── internal/property        ── 属性测试
├── internal/server          ── HTTP/WebSocket 服务
├── internal/skills          ── Skill 发现与路由
├── internal/store           ── SQLite 存储与版本管理
├── internal/tools           ── 工具注册表与原生 shell 沙箱
├── internal/trace           ── 运行 Span 采集
├── integration/             ── 跨组件集成测试
├── security/                ── 安全与沙箱测试
└── regression/              ── 回归测试
```

## 工具分组

工具由 `tools.RegisterCoreTools`、`tools.RegisterWebTools` 以及 Runtime/会话注册函数写入同一个 `tools.Registry`：

| 分组 | 工具 | 说明 |
| --- | --- | --- |
| 文件与搜索 | `file_read`, `file_list`, `file_write`, `grep_search`, `shell_exec` | 文件读写、ripgrep 搜索、沙箱命令执行 |
| 长期记忆 | `memory_save`, `history_search`, `memory_project_status` | 长期记忆保存、归档原文检索、项目记忆状态 |
| 待办 | `todo_add`, `todo_update`, `todo_list` | SQLite 会话级待办 |
| Web | `web_search`, `web_fetch`, `express_reaction` | 搜索、URL 抓取、表情反馈 |
| 子代理 | `subagent_run`, `subagent_start`, `subagent_wait`, `subagent_send` | 同步委派、后台启动、等待与追加指令；子代理内部还有 `subagent_report` / `subagent_ask` |
| 计划模式 | `exit_plan_mode` | 提交计划文档供用户审批 |
| MCP | 动态导入 | 外部服务器工具，按配置注册 |

## 运行时组装顺序

`app.NewRuntime(cfg)`：

1. `store.OpenMemory(cfg.MemoryDBPath)` 打开会话/记忆数据库
2. `skills.FromConfig` + `skills.NewService` 扫描并管理 Skill
3. `hooks.NewManager` 加载用户/项目命令钩子
4. `mcp.NewManager` 准备 MCP 服务器
5. `eval.NewService` 并绑定 Runtime 的评估执行器
6. 返回 `*app.Runtime`，持有数据库、服务与 `Sessions` 映射

`Runtime.CreateSession` 再按会话组装 Agent、工具注册表、记忆与版本管理；详见 [应用运行时](App-Runtime.md)。

关闭时 `Runtime.Close()` 关闭所有会话的 `memory.Manager`、MCP 管理器，最后关闭 `MemoryStore`。

> 见 [ReAct Agent](ReAct-Agent.md) 了解 FSM 细节，[工具治理](Tool-Governance.md) 了解 7 道关卡，[MCP 集成](MCP-Integration.md) 了解外部工具接入，[应用运行时](App-Runtime.md) 了解完整组装流程。

## 模块详细文档

| 模块 | 文档 | 说明 |
| --- | --- | --- |
| Core 核心 | [Core-Detailed.md](Core-Detailed.md) | 配置、LLM、能力检测、钩子、PII、可观测性 |
| App Runtime | [App-Runtime.md](App-Runtime.md) | 统一组装层、依赖注入、生命周期管理 |
| Agents 代理 | [Agents-Detailed.md](Agents-Detailed.md) | FSM 状态机、6 状态 × 14 转移、三级策略 |
| Tools 工具 | [Tools-Detailed.md](Tools-Detailed.md) | 7 道关卡、内置工具、MCP |
| Skills 技能 | [Skills-Detailed.md](Skills-Detailed.md) | 发现、路由、运行时、SKILL.md 格式 |
| Prompts 提示词 | [Prompts-Detailed.md](Prompts-Detailed.md) | 模板加载、片段组合 |
| Evaluation 评估 | [Evaluation-Detailed.md](Evaluation-Detailed.md) | 评估器与任务系统 |
| Observability | [Observability-Detailed.md](Observability-Detailed.md) | Trace/Token 统计/审计/告警 |
| Extensions 扩展 | [Extensions-Detailed.md](Extensions-Detailed.md) | 能力状态、扩展边界与插件缺口 |
| Server + Services | [Server-Services-Detailed.md](Server-Services-Detailed.md) | net/http 服务器、路由与 WebSocket |
| Storage | [Storage-Detailed.md](Storage-Detailed.md) | SQLite 存储与版本管理 |
| CLI + TUI | [CLI-TUI-Detailed.md](CLI-TUI-Detailed.md) | Cobra 命令、Bubble Tea TUI |
| MCP 集成 | [MCP-Integration.md](MCP-Integration.md) | 动态工具导入 |


## API 路由

服务器提供以下路由（net/http，前缀 `/api`）：

| 路由前缀 | 实现文件 | 说明 |
| --- | --- | --- |
| `/api/session*`, `/api/chat*`, `/api/ws/agent` | `server.go`, `ws.go` | 会话、聊天、取消/确认、WebSocket |
| `/api/memory` | `server.go`, `routes_misc.go` | 记忆管理 |
| `/api/skills` | `skill_routes.go` | Skill 管理 |
| `/api/stats`, `/api/logs`, `/api/audit`, `/api/alerts` | `routes_misc.go` | 统计、日志、审计、告警 |
| `/api/config` | `server.go`, `config_extra.go` | 配置与 LLM Provider 管理 |
| `/api/eval` | `eval_routes.go` | 评估任务与套件 |
| `/api/mcp` | `mcp_routes.go` | MCP 状态与工具管理 |
| `/api/hooks` | `hook_routes.go` | 钩子列表与信任管理 |
| `/api/runtime` | `routes_misc.go` | 运行时状态与关闭 |
| `/api/session/{sid}/subagents` | `subagent_routes.go` | 子代理消息与取消 |
