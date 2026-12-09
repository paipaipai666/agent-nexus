> **[中文](README.zh.md) | [English](README.md)**

# AgentNexus

<img src="desktop/public/agentnexus-logo.png" alt="AgentNexus" width="480" />

**A production-grade, local-first AI agent with FSM-driven safety, 574 Go tests and 291 desktop tests.**

[![License: MIT](https://img.shields.io/badge/License-MIT-00C853)](LICENSE)
[![CI](https://img.shields.io/github/actions/workflow/status/paipaipai666/agent-nexus/ci.yml?branch=main&label=CI&logo=github)](https://github.com/paipaipai666/agent-nexus/actions)
[![Tests](https://img.shields.io/badge/Tests-574%20Go%20%7C%20291%20desktop-00C853)](go/)
[![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey)](https://github.com/paipaipai666/agent-nexus)

AgentNexus is a **ReAct (Thought→Action→Observe) single-agent** CLI tool. Memory and trace logs stay on your machine. Model requests go only to the provider you configure.

Unlike prompt-only agents, AgentNexus uses a **formal finite state machine** (6 states, 14 transition rules) to govern every reasoning loop — making agent behavior deterministic and auditable.

```text
User → CLI/TUI/Desktop → ReAct Agent (FSM + 3-tier LLM Strategy)
       → Tool Gateway (7 Security Gates) → 19 Built-in Tools + MCP
       → Local Storage: SQLite | JSONL
```

## Why AgentNexus?

| Dimension | AgentNexus | Typical Agent Tools |
| --- | --- | --- |
| **Data Privacy** | 100% local — memory and traces on-device | Cloud-dependent, data leaves your machine |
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
| 🗣️ **Conversation & Tasks** | TUI interface with ReAct loop: plan→execute→observe |
| 🧠 **Local Memory** | STM compression pyramid + LTM (SQLite, score-based eviction) |
| 🔒 **Security Sandbox** | Workspace-scoped path checks and hard failures for out-of-bounds paths; shell chain: bubblewrap/Seatbelt/Low-IL → Docker → local fallback |
| 🛡️ **Tool Audit** | 7 security gates (RBAC/Enabled/Schema/Rate-limit/HITL/Timeout/Audit) |
| 📈 **Observability** | JSONL traces, token and latency stats, drift detection, alert rules, health checks and audit logs |
| 📊 **Evaluation** | Evaluators (Agent/Trajectory/Hallucination/Code/Memory, etc.) |
| 🎭 **Persona System** | Agent identity, behavioral principles (stance/autonomy/accountability), and user-defined mission map |
| 🎯 **Skill System** | Reusable workflow templates, term-matching routing |
| 🔌 **MCP Integration** | Import external tools via stdio/HTTP with full governance; browser automation requires an external MCP server providing tools such as Playwright/CDP |
| 🤖 **Sub-agent Delegation** | Agent-in-Agent isolated subtask execution |

## Quick Start

The backend, CLI and TUI are Go. The desktop app remains Electron/React.

```bash
cd go
go build -o nexus ./cmd/nexus

# Initialize (interactive setup)
./nexus init

# Start chatting
./nexus tui
```

Desktop development and packaging:

```bash
cd desktop
npm ci
npm run electron:dev   # development
npm run build          # Go backend + Electron installer
```

Configure an OpenAI-compatible or Anthropic Messages provider during `nexus init`.

### More Commands

```bash
nexus serve                      # Start HTTP/WebSocket API server for desktop GUI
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
