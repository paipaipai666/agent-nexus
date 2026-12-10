> **[中文](README.zh.md) | [English](README.md)**

# AgentNexus

<img src="desktop/public/agentnexus-logo.png" alt="AgentNexus" width="480" />

**Work with an AI agent in a local project folder. Ask questions about the project, assign tasks, and see what the agent does.**

[![License: MIT](https://img.shields.io/badge/License-MIT-00C853)](LICENSE)
[![CI](https://img.shields.io/github/actions/workflow/status/paipaipai666/agent-nexus/ci.yml?branch=main&label=CI&logo=github)](https://github.com/paipaipai666/agent-nexus/actions)
[![Tests](https://img.shields.io/badge/Tests-574%20Go%20%7C%20291%20desktop-00C853)](go/)
[![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey)](https://github.com/paipaipai666/agent-nexus)

AgentNexus has a desktop app and a terminal interface. Sessions, memory, and trace logs are stored on your machine. The model provider you connect processes your model requests.

## Quick Start

1. Choose the desktop package for your system from the [release downloads](https://github.com/paipaipai666/agent-nexus/releases). The package includes the local backend and starts it when you open the app.
2. Connect a model using the setup prompt in the chat window. Have your provider's service URL, model ID, and API key if required ready.
3. Open your project folder and ask the agent to explain its structure without changing any files.

See the [first-run guide](docs/Getting-Started.en.md) for platform-specific packages and a sample task. To work from a terminal or build the app yourself, see the [terminal guide](docs/Getting-Started.en.md#terminal-interface-tui) and [desktop build instructions](docs/Getting-Started.en.md#build-the-desktop-app-from-source).

## Why AgentNexus?

| Dimension | AgentNexus | Typical Agent Tools |
| --- | --- | --- |
| **Data Storage** | Sessions, memory, and traces stored on-device | Cloud-dependent, data leaves your machine |
| **Security Model** | 7-layer tool governance (RBAC, enabled, schema, rate limit, HITL, timeout, audit) | Basic or no tool-level security |
| **Agent Control** | FSM-driven loop — 6 states, 14 deterministic transitions | Prompt-driven, unpredictable behavior |
| **Code Sandbox** | tiered degradation: bubblewrap/Seatbelt/Low-IL → Docker → local | Single sandbox or none |
| **Security Tests** | 62 tests in `go/security` covering path, shell, MCP, memory and server boundaries | Ad-hoc or no security testing |
| **Observability** | Trace, token and latency stats, drift detection, alert rules, health checks and audit logs | Basic logging |
| **Evaluation** | Built-in evaluators (agent, trajectory, hallucination, code, memory...) | Manual or none |
| **Interface** | TUI + Desktop (Electron) + API server | Single interface |

## Features

| Capability | Description |
| --- | --- |
| 🗣️ **Conversation & Tasks** | Desktop and terminal chat for project questions and agent tasks |
| 🧠 **Local Memory** | STM compression pyramid + LTM (SQLite, score-based eviction) |
| 🔒 **Security Sandbox** | Workspace-scoped path checks and hard failures for out-of-bounds paths; shell chain: bubblewrap/Seatbelt/Low-IL → Docker → local fallback |
| 🛡️ **Tool Audit** | 7 security gates (RBAC/Enabled/Schema/Rate-limit/HITL/Timeout/Audit) |
| 📈 **Observability** | JSONL traces, token and latency stats, drift detection, alert rules, health checks and audit logs |
| 📊 **Evaluation** | Evaluators (Agent/Trajectory/Hallucination/Code/Memory, etc.) |
| 🎭 **Persona System** | Agent identity, behavioral principles (stance/autonomy/accountability), and user-defined mission map |
| 🎯 **Skill System** | Reusable workflow templates, term-matching routing |
| 🔌 **MCP Integration** | Import external tools via stdio/HTTP with full governance; browser automation requires an external MCP server providing tools such as Playwright/CDP |
| 🤖 **Sub-agent Delegation** | Agent-in-Agent isolated subtask execution |

## Terminal Commands

```bash
nexus serve                      # Run the HTTP/WebSocket API separately
nexus stats --days 7             # View token cost & task metrics
nexus health                     # Run system health checks
nexus alerts --days 7            # View alert history
nexus audit --limit 20           # View tool audit log
nexus eval agent --days 1        # Run agent quality evaluation
```

## Documentation

| Document | Content |
| --- | --- |
| 🚀 [Getting Started](docs/Getting-Started.en.md) | Installation, first run, quick tour |
| 🏠 [Docs Home](docs/Home.en.md) | Architecture diagram, core capabilities |
| 🏗️ [Architecture](docs/Architecture.en.md) | System architecture, module boundaries, data flow |
| 🤖 [ReAct Agent](docs/ReAct-Agent.en.md) | FSM state machine, 3-tier LLM strategy, JSON fault tolerance |
| 🔧 [Tool Governance](docs/Tool-Governance.en.md) | 7 security gates and tool parameter tables |
| 🧠 [Memory System](docs/Memory-System.en.md) | STM/LTM architecture, compression pyramid, score eviction |
| 🎭 [Persona System](docs/Persona.en.md) | Agent identity, behavioral principles, mission map |
| ⌨️ [CLI & TUI](docs/CLI-TUI-Detailed.en.md) | CLI commands, TUI interface, keybindings |
| 🖥️ [App Runtime](docs/App-Runtime.en.md) | Desktop app runtime, Electron integration |
| ⚙️ [Configuration](docs/Configuration.en.md) | All configuration items reference |
| ⌨️ [Commands](docs/Commands.en.md) | Command tree, flags and subcommands |
| 📊 [Evaluation](docs/Evaluation.en.md) | Evaluators, suites and metrics |
| 🔒 [Security](docs/Security.en.md) | PII masking, sandbox escape protection |
| 🎯 [Skill System](docs/Skill-System.en.md) | Skill discovery, routing, workflow execution |
| 🔌 [MCP Integration](docs/MCP-Integration.en.md) | External tool import, governance fusion |
| 📈 [Observability](docs/Observability.en.md) | Traces, stats, drift detection, alerts, health checks, audit logs |
| 📝 [Prompt System](docs/Prompt-System.en.md) | Template categories, variable injection |
| 🛠 [Development](docs/Development.en.md) | Environment setup, testing, CI pipeline |
| 🤝 [Contributing](docs/Contributing.en.md) | Issue/PR guidelines, testing requirements |

## Architecture

```text
┌─────────────────────────────────────────────────────────────────┐
│                        AgentNexus                                │
├──────────────┬──────────────┬──────────────┬────────────────────┤
│  CLI/TUI     │  Desktop     │  API Server  │  MCP Client        │
│  (Cobra)     │  (Electron)  │  (net/http)   │  (stdio/HTTP)      │
├──────────────┴──────────────┴──────────────┴────────────────────┤
│                    ReAct Agent Core                              │
│  ┌──────────┐  ┌──────────────┐  ┌────────────────────┐        │
│  │ FSM      │  │ LLM Strategy │  │ Prompt Builder     │        │
│  │ (6→14)   │  │ (3-tier)     │  │ (templates)        │        │
│  └──────────┘  └──────────────┘  └────────────────────┘        │
├─────────────────────────────────────────────────────────────────┤
│               Tool Gateway (7 Security Gates)                   │
│  RBAC → Enabled → Schema → Rate-limit → HITL → Timeout → Audit │
├─────────────────────────────────────────────────────────────────┤
│                     Tool Execution Layer                         │
│  file_read · file_list · file_write · grep_search · shell_exec  │
│  web_search · web_fetch · history_search                        │
│  memory_save · memory_project_status                            │
│  todo_add · todo_update · todo_list                             │
│  subagent_run · subagent_start · subagent_wait · subagent_send  │
│  express_reaction · exit_plan_mode · MCP                        │
├──────────────────────────┬──────────────────────────────────────┤
│  SQLite                  │  JSONL Trace Logs                    │
│  (memory, sessions)      │  (observability)                     │
└──────────────────────────┴──────────────────────────────────────┘
```

## Tech Stack

**Backend**: Go 1.26 · OpenAI-compatible + Anthropic Messages codecs · Cobra · Bubble Tea · net/http · SQLite

**Desktop**: Electron · React 19 · TypeScript · Vite · TailwindCSS · Zustand

**Testing**: Go · 574 tests across 28 packages; desktop · 249 Vitest tests and 42 Playwright tests

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines. We welcome bug reports, feature requests, and pull requests.

## License

[MIT](LICENSE) © 2026 AgentNexus
