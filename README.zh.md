> **[中文](README.zh.md) | [English](README.md)**

# AgentNexus

<img src="desktop/public/agentnexus-logo.png" alt="AgentNexus" width="480" />

**生产级、本地优先 AI Agent — FSM 驱动安全循环 + 1070 个 Go 测试和 300 个桌面端测试。**

[![License: MIT](https://img.shields.io/badge/License-MIT-00C853)](LICENSE)
[![CI](https://img.shields.io/github/actions/workflow/status/paipaipai666/agent-nexus/ci.yml?branch=main&label=CI&logo=github)](https://github.com/paipaipai666/agent-nexus/actions)
[![Tests](https://img.shields.io/badge/Tests-1070%20Go%20%7C%20300%20desktop-00C853)](go/)
[![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey)](https://github.com/paipaipai666/agent-nexus)

AgentNexus 是一个 **ReAct（Thought→Action→Observe）单智能体** CLI 工具。向量、记忆和 Trace 日志保存在本机。模型请求只发送到你配置的提供商。

与纯 Prompt 驱动的 Agent 不同，AgentNexus 使用**有限状态机**（6 个状态、14 条转移规则）管控每个推理循环 —— 让 Agent 行为可确定、可审计。

```text
用户 → CLI/TUI/桌面端 → ReAct Agent (FSM + 三级 LLM 策略)
       → 工具网关 (7 道安全关卡) → 21 种内置工具 + MCP
       → 本地存储: Go vectors | SQLite | JSONL
```

## 为什么选择 AgentNexus？

| 维度 | AgentNexus | 典型 Agent 工具 |
| --- | --- | --- |
| **数据隐私** | 100% 本地 — 向量、记忆、Trace 全部在设备上 | 依赖云端，数据离开本机 |
| **安全模型** | 7 层工具治理（RBAC、启用状态、Schema、限流、HITL、超时、审计） | 基础或无工具级安全 |
| **Agent 控制** | FSM 驱动循环 — 6 状态、14 条确定性转移 | Prompt 驱动，行为不可预测 |
| **代码沙箱** | 分级降级：bubblewrap/Seatbelt/Low-IL → Docker → 本地兜底 | 单一沙箱或无沙箱 |
| **安全测试** | `go/security` 66 项测试，覆盖路径、Shell、MCP、记忆、RAG 与服务端边界 | 临时或无安全测试 |
| **可观测性** | Trace、Token 与延迟统计、漂移检测、告警规则、健康检查、审计日志 | 基础日志 |
| **评估体系** | 9 个内置评估器（Agent、轨迹、幻觉、RAG、代码、记忆...） | 手动或无评估 |
| **交互方式** | TUI + 桌面端 (Electron) + API Server | 单一界面 |

## 功能

| 能力 | 说明 |
| --- | --- |
| 🗣️ **对话与任务执行** | TUI 交互界面，ReAct 循环自动规划→执行→观察 |
| 🧠 **本地记忆** | 短期（STM 压缩金字塔）+ 长期（SQLite + Go vectors，评分驱逐） |
| 📚 **知识库 RAG** | 混合检索（稠密+稀疏+RRF+重排序），支持 PDF/DOCX/XLSX/HTML/JSON 与文本/源码文件 |
| 📖 **Wiki 系统** | 混合 Wiki + RAG 知识管理，Karpathy 的 LLM Wiki 模式，机械验证，置信度路由 |
| 🔒 **安全沙箱** | 工作区范围的路径检查，越界直接失败；Shell 链：bubblewrap/Seatbelt/Low-IL → Docker → 本地兜底 |
| 🛡️ **工具审计** | 7 道关卡（RBAC/启用状态/Schema/限流/HITL/超时/审计） |
| 📈 **可观测性** | JSONL Trace、Token 与延迟统计、漂移检测、告警规则、健康检查、审计日志 |
| 📊 **评估体系** | 9 个评估器（Agent/Trajectory/幻觉/RAG/代码/记忆等） |
| 🎭 **Persona 系统** | Agent 身份、行为原则（立场/自主权/问责）、用户任务地图 |
| 🎯 **技能系统** | 可复用工作流模板，词项匹配路由 |
| 🔌 **MCP 集成** | stdio/HTTP 导入外部工具，全量治理；浏览器自动化需接入提供 Playwright/CDP 等工具的外部 MCP 服务器 |
| 🤖 **子代理委派** | Agent-in-Agent 隔离执行子任务 |

## 快速开始

后端、CLI 和 TUI 均为 Go。桌面端继续使用 Electron/React。

```bash
cd go
go build -o nexus ./cmd/nexus

# 初始化（交互式配置）
./nexus init

# 开始对话
./nexus tui
```

桌面端开发与打包：

```bash
cd desktop
npm ci
npm run electron:dev   # 开发模式
npm run build          # Go 后端 + Electron 安装包
```

`nexus init` 时配置 OpenAI 兼容或 Anthropic Messages 提供商。

### 更多命令

```bash
nexus kb add ./docs              # 添加文档到知识库
nexus kb prepare                 # 提前准备本地嵌入模型，供离线使用
nexus wiki init default          # 为 RAG 命名空间初始化 Wiki
nexus wiki ingest ./doc.md       # 将源文档导入 Wiki
nexus wiki query "什么是 X？"     # 置信度路由查询 Wiki
nexus serve                      # 启动 HTTP/WebSocket API 服务器（桌面端 GUI）
nexus stats --days 7             # 查看 Token 成本和任务指标
nexus health                     # 运行系统健康检查
nexus alerts --days 7            # 查看告警历史
nexus audit --limit 20           # 查看工具审计日志
nexus eval agent --days 1        # 运行 Agent 质量评估
```

## 文档

模型下载体积、重试和离线准备步骤见[准备知识库模型](docs/Model-Downloads.md)。

| 文档 | 内容 |
| --- | --- |
| 🚀 [快速开始](docs/Getting-Started.md) | 安装、首次运行、快速导览 |
| 🏠 [Wiki 首页](docs/Home.md) | 架构图、核心能力表格 |
| 🏗️ [系统架构](docs/Architecture.md) | 系统架构、模块边界、数据流 |
| 🤖 [ReAct Agent](docs/ReAct-Agent.md) | FSM 状态机、三级 LLM 策略、JSON 容错 |
| 🔧 [工具治理](docs/Tool-Governance.md) | 7 道关卡、工具参数表 |
| 🧠 [记忆系统](docs/Memory-System.md) | STM/LTM 架构、压缩金字塔、评分驱逐 |
| 📚 [RAG 检索](docs/RAG-System.md) | 混合检索管线、原生 Go 向量存储 |
| 📖 [Wiki 系统](docs/Wiki-System.md) | 混合 Wiki + RAG、Karpathy 模式、置信度路由 |
| 📖 [Wiki 系统（详细）](docs/Wiki-System-Detailed.md) | Wiki 内部机制、验证管线、路由逻辑 |
| 🎭 [Persona 系统](docs/Persona.md) | Agent 身份、行为原则、任务地图 |
| ⌨️ [CLI & TUI](docs/CLI-TUI-Detailed.md) | CLI 命令、TUI 界面、快捷键 |
| 🖥️ [应用运行时](docs/App-Runtime.md) | 桌面应用运行时、Electron 集成 |
| ⚙️ [配置参考](docs/Configuration.md) | 全部配置项速查 |
| ⌨️ [命令参考](docs/Commands.md) | 命令树、参数与子命令 |
| 📊 [评估体系](docs/Evaluation.md) | 9 个评估器、RAG 指标 |
| 🔒 [安全模型](docs/Security.md) | PII 脱敏、沙箱逃逸防护 |
| 🎯 [技能系统](docs/Skill-System.md) | Skill 发现、路由、工作流执行 |
| 🔌 [MCP 集成](docs/MCP-Integration.md) | 外部工具导入、治理融合 |
| 📈 [可观测性](docs/Observability.md) | Trace、统计、漂移检测、告警、健康检查、审计日志 |
| 📝 [提示词系统](docs/Prompt-System.md) | 模板分类、变量注入 |
| 🛠 [开发指南](docs/Development.md) | 环境搭建、测试、CI 流程 |
| 🤝 [贡献指南](docs/Contributing.md) | Issue/PR 规范、测试要求 |

## 架构

```text
┌─────────────────────────────────────────────────────────────────┐
│                        AgentNexus                                │
├──────────────┬──────────────┬──────────────┬────────────────────┤
│  CLI/TUI     │  桌面端       │  API Server  │  MCP Client        │
│  (Cobra)     │  (Electron)  │  (net/http)   │  (stdio/HTTP)      │
├──────────────┴──────────────┴──────────────┴────────────────────┤
│                    ReAct Agent 核心                              │
│  ┌──────────┐  ┌──────────────┐  ┌────────────────────┐        │
│  │ FSM      │  │ LLM Strategy │  │ Prompt Builder     │        │
│  │ (6→14)   │  │ (三级)       │  │ (模板)             │        │
│  └──────────┘  └──────────────┘  └────────────────────┘        │
├─────────────────────────────────────────────────────────────────┤
│               工具网关 (7 道安全关卡)                            │
│  RBAC → 启用 → Schema → 限流 → HITL → 超时 → 审计               │
├─────────────────────────────────────────────────────────────────┤
│                     工具执行层                                   │
│  file_read · file_list · file_write · grep_search · shell_exec  │
│  kb_search · web_search · web_fetch · history_search            │
│  memory_search · memory_save · memory_project_status            │
│  todo_add · todo_update · todo_list                             │
│  subagent_run · subagent_start · subagent_wait · subagent_send  │
│  express_reaction · exit_plan_mode · MCP                        │
├──────────┬──────────────┬───────────────────────────────────────┤
│ Go 向量   │  SQLite      │  JSONL Trace 日志                     │
│ (向量)   │  (关系型)    │  (可观测性)                           │
└──────────┴──────────────┴───────────────────────────────────────┘
```

## 技术栈

**后端**: Go 1.26 · OpenAI 兼容 + Anthropic Messages 编解码 · Cobra · Bubble Tea · net/http · SQLite · 原生向量存储

**桌面端**: Electron · React 19 · TypeScript · Vite · TailwindCSS · Zustand

**测试**: Go · 29 个包 1070 个测试；桌面端 · 257 个 Vitest 测试和 43 个 Playwright 测试

## 贡献

参见 [CONTRIBUTING.md](CONTRIBUTING.md) 了解贡献指南。欢迎提交 Bug 报告、功能请求和 Pull Request。

## 许可

[MIT](LICENSE) © 2026 AgentNexus
