> **[中文](Getting-Started.md) | [English](Getting-Started.en.md)**

# 🚀 Getting Started

## Installation

Go 1.26 or newer is required.

```bash
cd go
go build -o nexus ./cmd/nexus
```

Optional runtimes:
- `bubblewrap` — Linux native sandbox
- Docker — strong cross-platform isolation
- `sandbox-exec` — macOS built-in sandbox

## Initialization

```bash
./nexus init
```

Interactive input (all three are required):
- **LLM API Key**
- **Model ID** (for example `deepseek-v4-flash`)
- **Base URL** (must start with `http://` or `https://`)

Config is written to `~/.agentnexus/config.yaml`.

## Launch TUI

```bash
./nexus tui
```

Shortcuts: `Enter` send, `Ctrl+C`/`Ctrl+Q` quit (cancels a running turn first), `Ctrl+N` new session, `Ctrl+P` toggle plan mode, `Ctrl+E` cycle thinking effort, `Ctrl+L` clear display, `PgUp`/`PgDn`/`Home`/`End` scroll; while waiting for confirmation press `y` to approve, `n` or `Esc` to deny. A sidebar appears when the terminal is at least 110 columns wide.

Resume a previous session:

```bash
./nexus --continue                    # Resume most recent TUI session
./nexus --continue=<session_id>       # Resume a specific session
```

## Start API Server

```bash
./nexus serve                      # Default port 18765
./nexus serve --port 3000          # Custom port
./nexus serve --no-auth            # Disable WebSocket token auth
```

Starts the HTTP/WebSocket API server on `127.0.0.1:18765` for desktop GUI clients. When ready it prints a JSON line with the port and auth token to stdout.

## Wiki Quick Start

```bash
./nexus wiki init my-project         # Initialize wiki namespace
./nexus wiki ingest ./docs -n my-project  # Ingest documents
./nexus wiki query "your question" -n my-project  # Query wiki
./nexus wiki stats -n my-project     # View health statistics
```

Wiki provides confidence-based RAG queries, document ingestion, health checks, and a review workflow. See the `./nexus wiki` section in the [Commands Reference](Commands.en.md) for details.

## Basic Workflow

```bash
./nexus tui                           # TUI chat
./nexus kb add ./docs                 # Add to knowledge base
./nexus kb search "query" --top-k 5   # Search knowledge base
./nexus stats --days 7                # View costs
./nexus eval agent --days 1           # Evaluate Agent quality
./nexus audit -n 10                   # Audit recent tool calls
```

## View Configuration

```bash
./nexus config                        # List all config
./nexus config --set max_agent_steps --value 10
```

## Next Steps

- [⌨ Commands](Commands.en.md)
- [⚙ Configuration](Configuration.en.md)
- [🤖 Agent Engine](ReAct-Agent.en.md)
