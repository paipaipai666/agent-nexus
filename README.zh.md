> **[中文](README.zh.md) | [English](README.md)**

# AgentNexus

<img src="desktop/public/agentnexus-logo.png" alt="AgentNexus" width="480" />

**在本地项目中与 AI 代理协作。了解代码、交办任务，并查看代理的执行过程。**

[![License: MIT](https://img.shields.io/badge/License-MIT-00C853)](LICENSE)
[![CI](https://img.shields.io/github/actions/workflow/status/paipaipai666/agent-nexus/ci.yml?branch=main&label=CI&logo=github)](https://github.com/paipaipai666/agent-nexus/actions)
[![Tests](https://img.shields.io/badge/Tests-574%20Go%20%7C%20291%20desktop-00C853)](go/)
[![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey)](https://github.com/paipaipai666/agent-nexus)

AgentNexus 提供桌面应用和终端界面。会话、记忆与执行日志保存在本机，模型请求由你连接的模型服务处理。

## 快速开始

1. 从[发布页](https://github.com/paipaipai666/agent-nexus/releases)选择对应系统的桌面安装包。安装包内置本地后端，打开应用时会自动启动。
2. 在聊天界面按提示连接模型。准备好模型服务地址、模型 ID，以及服务要求的 API 密钥。
3. 打开项目文件夹，先请代理介绍项目结构，并在任务里明确要求不修改文件。

[首次使用指南](docs/Getting-Started.md)列出了各系统的安装包类型和可直接发送的示例任务。也可以查看[终端界面](docs/Getting-Started.md#终端界面tui)和[从源码构建桌面端](docs/Getting-Started.md#从源码构建桌面端)。

## 为什么选择 AgentNexus？

| 维度 | AgentNexus | 典型 Agent 工具 |
| --- | --- | --- |
| **数据存储** | 会话、记忆与执行日志保存在设备上 | 依赖云端，数据离开本机 |
| **安全模型** | 7 层工具治理（RBAC、启用状态、Schema、限流、HITL、超时、审计） | 基础或无工具级安全 |
| **Agent 控制** | FSM 驱动循环 — 6 状态、14 条确定性转移 | Prompt 驱动，行为不可预测 |
| **代码沙箱** | 分级降级：bubblewrap/Seatbelt/Low-IL → Docker → 本地兜底 | 单一沙箱或无沙箱 |
| **安全测试** | `go/security` 62 项测试，覆盖路径、Shell、MCP、记忆与服务端边界 | 临时或无安全测试 |
| **可观测性** | Trace、Token 与延迟统计、漂移检测、告警规则、健康检查、审计日志 | 基础日志 |
| **评估体系** | 内置评估器（Agent、轨迹、幻觉、代码、记忆...） | 手动或无评估 |
| **交互方式** | TUI + 桌面端 (Electron) + API Server | 单一界面 |

## 功能

| 能力 | 说明 |
| --- | --- |
| 🗣️ **对话与任务执行** | 在桌面或终端了解项目、交办任务 |
| 🧠 **本地记忆** | 短期（STM 压缩金字塔）+ 长期（SQLite，评分驱逐） |
| 🔒 **安全沙箱** | 工作区范围的路径检查，越界直接失败；Shell 链：bubblewrap/Seatbelt/Low-IL → Docker → 本地兜底 |
| 🛡️ **工具审计** | 7 道关卡（RBAC/启用状态/Schema/限流/HITL/超时/审计） |
| 📈 **可观测性** | JSONL Trace、Token 与延迟统计、漂移检测、告警规则、健康检查、审计日志 |
| 📊 **评估体系** | 评估器（Agent/Trajectory/幻觉/代码/记忆等） |
| 🎭 **Persona 系统** | Agent 身份、行为原则（立场/自主权/问责）、用户任务地图 |
| 🎯 **技能系统** | 可复用工作流模板，词项匹配路由 |
| 🔌 **MCP 集成** | stdio/HTTP 导入外部工具，全量治理；浏览器自动化需接入提供 Playwright/CDP 等工具的外部 MCP 服务器 |
| 🤖 **子代理委派** | Agent-in-Agent 隔离执行子任务 |

## 终端命令

```bash
nexus serve                      # 单独启动 HTTP/WebSocket API 服务
nexus stats --days 7             # 查看 Token 成本和任务指标
nexus health                     # 运行系统健康检查
nexus alerts --days 7            # 查看告警历史
nexus audit --limit 20           # 查看工具审计日志
nexus eval agent --days 1        # 运行 Agent 质量评估
```

## 文档

| 文档 | 内容 |
| --- | --- |
| 🚀 [快速开始](docs/Getting-Started.md) | 安装、首次运行、快速导览 |
| 🏠 [文档首页](docs/Home.md) | 架构图、核心能力表格 |
| 🏗️ [系统架构](docs/Architecture.md) | 系统架构、模块边界、数据流 |
| 🤖 [ReAct Agent](docs/ReAct-Agent.md) | FSM 状态机、三级 LLM 策略、JSON 容错 |
| 🔧 [工具治理](docs/Tool-Governance.md) | 7 道关卡、工具参数表 |
| 🧠 [记忆系统](docs/Memory-System.md) | STM/LTM 架构、压缩金字塔、评分驱逐 |
| 🎭 [Persona 系统](docs/Persona.md) | Agent 身份、行为原则、任务地图 |
| ⌨️ [CLI & TUI](docs/CLI-TUI-Detailed.md) | CLI 命令、TUI 界面、快捷键 |
| 🖥️ [应用运行时](docs/App-Runtime.md) | 桌面应用运行时、Electron 集成 |
| ⚙️ [配置参考](docs/Configuration.md) | 全部配置项速查 |
| ⌨️ [命令参考](docs/Commands.md) | 命令树、参数与子命令 |
| 📊 [评估体系](docs/Evaluation.md) | 评估器、套件与指标 |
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
│  web_search · web_fetch · history_search                        │
│  memory_save · memory_project_status                            │
│  todo_add · todo_update · todo_list                             │
│  subagent_run · subagent_start · subagent_wait · subagent_send  │
│  express_reaction · exit_plan_mode · MCP                        │
├──────────────────────────┬──────────────────────────────────────┤
│  SQLite                  │  JSONL Trace 日志                    │
│  (记忆、会话)            │  (可观测性)                          │
└──────────────────────────┴──────────────────────────────────────┘
```

## 技术栈

**后端**: Go 1.26 · OpenAI 兼容 + Anthropic Messages 编解码 · Cobra · Bubble Tea · net/http · SQLite

**桌面端**: Electron · React 19 · TypeScript · Vite · TailwindCSS · Zustand

**测试**: Go · 28 个包 574 个测试；桌面端 · 249 个 Vitest 测试和 42 个 Playwright 测试

## 贡献

参见 [CONTRIBUTING.md](CONTRIBUTING.md) 了解贡献指南。欢迎提交 Bug 报告、功能请求和 Pull Request。

## 许可

[MIT](LICENSE) © 2026 AgentNexus
