> **[中文](README.zh.md) | [English](README.md)**

# AgentNexus

<img src="desktop/public/agentnexus-logo.png" alt="AgentNexus" width="480" />

**A production-grade, fully local AI agent with FSM-driven safety and 384 test files.**

[![Python 3.11+](https://img.shields.io/badge/Python-3.11%2B-3776AB?logo=python&logoColor=white)](https://www.python.org/)
[![License: MIT](https://img.shields.io/badge/License-MIT-00C853)](LICENSE)
[![CI](https://img.shields.io/github/actions/workflow/status/AgentNexus/AgentNexus/ci.yml?label=CI&logo=github)](https://github.com/AgentNexus/AgentNexus/actions)
[![Tests](https://img.shields.io/badge/Tests-384%20files-00C853)](tests/)
[![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey)](https://github.com/AgentNexus/AgentNexus)

AgentNexus is a **ReAct (Thought→Action→Observe) single-agent** CLI tool that runs entirely on your machine. No cloud dependency. No data leakage. Your vectors, memory, and trace logs never leave your device.

Unlike prompt-only agents, AgentNexus uses a **formal finite state machine** (6 states, 14 transition rules) to govern every reasoning loop — making agent behavior deterministic and auditable.

```text
User → CLI/TUI/Desktop → ReAct Agent (FSM + 3-tier LLM Strategy)
       → Tool Gateway (7 Security Gates) → 15 Built-in Tools + MCP
       → Local Storage: ChromaDB | SQLite | JSONL
```

## Why AgentNexus?

| Dimension | AgentNexus | Typical Agent Tools |
| --- | --- | --- |
| **Data Privacy** | 100% local — vectors, memory, traces on-device | Cloud-dependent, data leaves your machine |
| **Security Model** | 7-layer tool governance (RBAC, schema, rate-limit, timeout, risk, HITL, audit) | Basic or no tool-level security |
| **Agent Control** | FSM-driven loop — 6 states, 14 deterministic transitions | Prompt-driven, unpredictable behavior |
| **Code Sandbox** | tiered degradation: bubblewrap/Seatbelt/Low-IL → Docker → local | Single sandbox or none |
| **Security Tests** | 229 tests across 13 attack surfaces | Ad-hoc or no security testing |
| **Observability** | 6-layer system: trace + drift detection + fault attribution + alerting + health checks + improvement loop | Basic logging |
| **Evaluation** | 9 built-in evaluators (agent, trajectory, hallucination, RAG, code, memory...) | Manual or none |
| **Interface** | TUI + Desktop (Electron) + API server | Single interface |

## Features

| Capability | Description |
| --- | --- |
| 🗣️ **Conversation & Tasks** | TUI interface with ReAct loop: plan→execute→observe |
| 🧠 **Local Memory** | STM compression pyramid + LTM (SQLite+ChromaDB, score-based eviction) |
| 📚 **Knowledge Base RAG** | Hybrid retrieval (dense+sparse+RRF+rerank), 8 file formats |
| 📖 **Wiki System** | Hybrid Wiki + RAG knowledge management, Karpathy's LLM Wiki pattern, mechanical verification, confidence-based routing |
| 🔒 **Security Sandbox** | Workspace path sandbox with one-click out-of-bounds approval; shell chain: bubblewrap/Seatbelt/Low-IL → Docker → local fallback |
| 🛡️ **Tool Audit** | 7 security gates (RBAC/Schema/Rate-limit/Timeout/Risk/HITL/Audit) |
| 📈 **Observability** | 6-layer system: JSONL Trace + drift detection + tool fault attribution + alerting + health checks + improvement loop |
| 📊 **Evaluation** | 9 evaluators (Agent/Trajectory/Hallucination/RAG/Code/Memory, etc.) |
| 🎭 **Persona System** | Agent identity, behavioral principles (stance/autonomy/accountability), and user-defined mission map |
| 🎯 **Skill System** | Reusable workflow templates, TF-IDF + learned reranker routing |
| 🔌 **MCP Integration** | Import external tools via stdio/HTTP with full governance; browser automation requires an external MCP server providing tools such as Playwright/CDP |
| 🤖 **Sub-agent Delegation** | Agent-in-Agent isolated subtask execution |

## Quick Start

The release backend is Go. Python remains available as the parity oracle.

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

No API keys are required for local models. Configure your LLM provider during `nexus init`.

### More Commands

```bash
nexus kb add ./docs              # Add documents to knowledge base
nexus kb prepare                 # Prepare the local embedding model for offline use
nexus wiki init default          # Initialize wiki for a RAG namespace
nexus wiki ingest ./doc.md       # Ingest source document into wiki
nexus wiki query "what is X?"    # Query wiki with confidence-based routing
nexus serve                      # Start HTTP/WebSocket API server for desktop GUI
nexus stats --days 7             # View token cost & task metrics
nexus health                     # Run system health checks
nexus alerts --days 7            # View alert history
nexus audit --limit 20           # View tool audit log
nexus eval agent --days 1        # Run agent quality evaluation
```

## Documentation

For model download sizes, retries, and offline preparation, see [Prepare knowledge base models](docs/Model-Downloads.en.md).

| Document | Content |
| --- | --- |
| 🚀 [Getting Started](docs/Getting-Started.en.md) | Installation, first run, quick tour |
| 🏠 [Wiki Home](docs/Home.en.md) | Architecture diagram, core capabilities |
| 🏗️ [Architecture](docs/Architecture.en.md) | System architecture, module boundaries, data flow |
| 🤖 [ReAct Agent](docs/ReAct-Agent.en.md) | FSM state machine, 3-tier LLM strategy, JSON fault tolerance |
| 🔧 [Tool Governance](docs/Tool-Governance.en.md) | 7 security gates, 18 tool parameter tables |
| 🧠 [Memory System](docs/Memory-System.en.md) | STM/LTM architecture, compression pyramid, score eviction |
| 📚 [RAG System](docs/RAG-System.en.md) | Hybrid retrieval pipeline, dual ChromaDB clients |
| 📖 [Wiki System](docs/Wiki-System.en.md) | Hybrid Wiki + RAG, Karpathy pattern, confidence routing |
| 📖 [Wiki System (Detailed)](docs/Wiki-System-Detailed.en.md) | Wiki internals, verification pipeline, routing logic |
| 🎭 [Persona System](docs/Persona.en.md) | Agent identity, behavioral principles, mission map |
| ⌨️ [CLI & TUI](docs/CLI-TUI-Detailed.en.md) | CLI commands, TUI interface, keybindings |
| 🖥️ [App Runtime](docs/App-Runtime.en.md) | Desktop app runtime, Electron integration |
| ⚙️ [Configuration](docs/Configuration.en.md) | All configuration items reference |
| ⌨️ [Commands](docs/Commands.en.md) | 83 commands reference |
| 📊 [Evaluation](docs/Evaluation.en.md) | 9 evaluators, RAG metrics |
| 🔒 [Security](docs/Security.en.md) | PII masking, sandbox escape protection |
| 🎯 [Skill System](docs/Skill-System.en.md) | Skill discovery, routing, workflow execution |
| 🔌 [MCP Integration](docs/MCP-Integration.en.md) | External tool import, governance fusion |
| 📈 [Observability](docs/Observability.en.md) | 6-layer observability: trace, drift detection, fault attribution, alerting, health checks, improvement loop |
| 📝 [Prompt System](docs/Prompt-System.en.md) | Template categories, variable injection |
| 🛠 [Development](docs/Development.en.md) | Environment setup, testing, CI pipeline |
| 🤝 [Contributing](docs/Contributing.en.md) | Issue/PR guidelines, testing requirements |

## Architecture

```text
┌─────────────────────────────────────────────────────────────────┐
│                        AgentNexus                                │
├──────────────┬──────────────┬──────────────┬────────────────────┤
│  CLI/TUI     │  Desktop     │  API Server  │  MCP Client        │
│  (Typer)     │  (Electron)  │  (FastAPI)   │  (stdio/HTTP)      │
├──────────────┴──────────────┴──────────────┴────────────────────┤
│                    ReAct Agent Core                              │
│  ┌──────────┐  ┌──────────────┐  ┌────────────────────┐        │
│  │ FSM      │  │ LLM Strategy │  │ Prompt Builder     │        │
│  │ (6→14)   │  │ (3-tier)     │  │ (templates)        │        │
│  └──────────┘  └──────────────┘  └────────────────────┘        │
├─────────────────────────────────────────────────────────────────┤
│               Tool Gateway (7 Security Gates)                   │
│  RBAC → Schema → Rate-limit → Timeout → Risk → HITL → Audit    │
├─────────────────────────────────────────────────────────────────┤
│                     Tool Execution Layer                         │
│  file_read · file_write · file_list · shell_exec                │
│  grep_search · web_search · web_fetch · kb_search               │
│  memory_search · memory_save · history_search                   │
│  memory_project_status · todo_*                                 │
│  subagent_run · express_reaction · exit_plan_mode · MCP         │
├──────────┬──────────────┬───────────────────────────────────────┤
│ ChromaDB │   SQLite     │  JSONL Trace Logs                     │
│ (vectors)│  (relational)│  (observability)                      │
└──────────┴──────────────┴───────────────────────────────────────┘
```

## Tech Stack

**Backend**: Python 3.11+ · OpenAI-compatible + Anthropic Messages codecs · Pydantic · Typer+Rich · FastAPI · ChromaDB · sentence-transformers

**Desktop**: Electron · React 19 · TypeScript · Vite · TailwindCSS · Zustand

**Testing**: pytest · 384 test files — 299 unit · 40 performance · 16 integration · 13 security (229 cases) · 9 regression · 4 eval · 3 misc

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines. We welcome bug reports, feature requests, and pull requests.

## License

[MIT](LICENSE) © 2026 AgentNexus
