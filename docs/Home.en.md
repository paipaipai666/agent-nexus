> **[中文](Home.md) | [English](Home.en.md)**

# 🏠 AgentNexus

**ReAct Single-Agent Task Collaboration CLI** — local persistence, production ready.

[![License](https://img.shields.io/badge/License-MIT-green)](https://github.com/agentnexus/agentnexus/blob/main/LICENSE)

AgentNexus combines LLM reasoning with 21 built-in tools and an FSM-driven safety loop. Vectors, memory, and trace logs stay on-device; model requests go only to the provider you configure.

```mermaid
graph TD
    User["User (CLI/TUI/Desktop)"] --> CLI["CLI Layer (Cobra + Bubble Tea)"]
    CLI --> ReAct["ReAct Agent (FSM 6 states × 14 rules)<br>3-tier LLM strategy degradation"]
    ReAct --> Gate["tools.Registry Governance Gateway<br>①RBAC②Enabled③Schema④Rate-limit⑤HITL⑥Timeout⑦Audit"]
    Gate --> Tools["Tool Execution Layer<br>21 Built-in Tools + MCP Extensions"]
    Tools --> Local["Local Infrastructure<br>Go Vectors | SQLite Relational | JSONL Traces"]
```

## Core Capabilities

| Capability | Description |
| --- | --- |
| **Conversation & Tasks** | TUI interface with ReAct loop: plan→execute→observe |
| **Local Memory** | STM compression pyramid + LTM dual storage (embedding+structured), score-based eviction |
| **Knowledge Base RAG** | Dense+sparse+RRF+rerank hybrid retrieval; PDF/DOCX/XLSX/HTML/JSON and text/source files |
| **Browser Automation** | Via external MCP server — bring your own browser toolset (e.g. Playwright/CDP) |
| **Security Sandbox** | bubblewrap/Seatbelt/Low-IL → Docker → local fallback |
| **Tool Audit** | 7 security gates, fully traceable |
| **Observability** | Trace tree + Token costs + Audit logs |
| **Evaluation** | 9 evaluators, CI mode gating |
| **Skill Workflow** | Reusable templates, term-matching auto-routing |
| **MCP Integration** | External tools with full governance |
| **Sub-agents** | Agent-in-Agent isolated delegation |
| **Wiki Knowledge System** | Hybrid Wiki + RAG, confidence routing, calibration, propagation, review queue |

## Quick Links

- [🚀 Getting Started](Getting-Started.en.md)
- [⌨ Commands](Commands.en.md)
- [⚙ Configuration](Configuration.en.md)
- [🏗 Architecture](Architecture.en.md)
