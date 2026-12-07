> **[中文](CLI-TUI-Detailed.md) | [English](CLI-TUI-Detailed.en.md)**

# 🖥 CLI and TUI Modules (Detailed)

## Overview

- **CLI** uses **Cobra**. The root command is `nexus`; the command tree lives in `go/internal/cli/root.go` and the sibling command files. See the [Commands Reference](Commands.en.md) for every command and flag.
- **TUI** uses **Bubble Tea** and **Lip Gloss**, implemented in `go/internal/cli/tui.go`, `tui_bubble.go`, `tui_ui.go` and `tui_commands.go`. An interactive terminal launches the full-screen TUI; when stdin is not a terminal, `nexus tui` falls back to line mode.

## CLI Command Structure

The Cobra tree combines 10 direct commands, 8 subcommand groups, plus the built-in `completion` and `help`.

```
nexus
├── init / config / version
├── sessions [-n N] [-r ID]
├── tui
├── --continue[=<session_id>]
├── serve [--host H] [--port N] [--no-auth]
├── stats [-d N]
├── audit [-n N] [-t TOOL]
├── health
├── alerts [-d N] [-s SEVERITY]
├── completion bash|zsh|fish|powershell
├── kb        add | list | search | reconcile | prepare
├── wiki      init | ingest | query | lint | stats | backfill | full-check | calibrate | review
├── memory    list | clear | project | pending | approve | reject | stats | reflect
├── logs      list | view
├── skill     list | get | validate | use | reset | status | init
├── hooks     list | journal | trust approve|revoke
├── mcp       status | tools | resources | prompts | retry | reload | enable | disable
└── eval      tasks | validate | run | suites | suite-run | compare | reports | stats | rag |
              agent | ci | trajectory | transcript | tool-selection | coherence | memory |
              component | code-bench | humaneval | swe-bench | fine-grained | memory-bench |
              hallucination | calibrate | fg | task | suite | baseline | benchmark
```

`eval` keeps both flat entry points (`eval baseline save`, `eval suite-run`) and nested ones (`eval suite baseline save`). Both use the same `EvalService`.

## TUI Architecture

### Layout

```
┌──────────────────────────────────────────────────────────┐
│ Header: AgentNexus · model · workspace · PLAN/effort/ctx  │
├─────────────────────────────────────────┬────────────────┤
│                                         │  Sidebar       │
│  Transcript                             │  Session       │
│  (user / assistant / tool / result /    │  Model         │
│   thinking / error)                     │  Context       │
│                                         │  Activity      │
│                                         │  todo/subagent │
├─────────────────────────────────────────┴────────────────┤
│ Composer: ❯ input                                         │
│           hints                                           │
├──────────────────────────────────────────────────────────┤
│ Footer: activity (Ready / Thinking / action) · hints      │
└──────────────────────────────────────────────────────────┘
```

Width breakpoints live in `View()`:

- At `>= 110` columns, a 30-column sidebar is rendered on the right and the main area shrinks
- Below 110 columns the TUI uses a single column and hides the sidebar
- Below 60 columns the footer hint is shortened; below 58 columns help entries switch to a compact two-line format
- Width below 40 is clamped to 40; height below 10 is clamped to 10

### Rendering Components

| Component | File | Description |
|------|------|------|
| `bubbleModel` | `go/internal/cli/tui_bubble.go` | Bubble Tea model: keys, session, events and confirmations |
| `View` / layout | `go/internal/cli/tui_ui.go` | Header, transcript, composer, footer, sidebar, help and confirmation dialog |
| Slash commands | `go/internal/cli/tui_bubble.go`, `tui_commands.go` | Core and extended command implementations |
| Line mode | `go/internal/cli/tui.go` | Reduced REPL when stdin is not interactive |

Agent events reach Bubble Tea through a buffered channel: `token`, `tool_call`, `tool_result`, `thinking`/`reasoning`, `confirm_request`, `answer`, `error`, `turn_done`.

### Keybindings

| Key | Action |
|------|------|
| `Enter` | Send the current input |
| `Ctrl+C` / `Ctrl+Q` | Quit when idle; cancel the running turn first when busy |
| `Ctrl+N` | Create a new session |
| `Ctrl+P` | Toggle plan mode |
| `Ctrl+E` | Cycle thinking effort `none → low → medium → high` |
| `Ctrl+L` | Clear the display |
| `PgUp` / `PgDn` | Scroll up/down by 8 lines |
| `Home` / `End` | Jump to the top/bottom of the transcript |
| `Esc` | Close help; deny in a confirmation dialog |
| `y` / `n` | Approve / deny in a confirmation dialog |
| `Backspace`, character keys, space | Edit the input |

`/help` opens the help panel; `Esc` closes it. Typing `/` shows up to six command suggestions.

### Confirmation Flow

Tools that require HITL emit `confirm_request`. The TUI renders a summary dialog; `y` approves and `n` or `Esc` denies. The result is returned to the waiting tool call through `Runtime.ResolveConfirmation`.

### Built-in Slash Commands

| Command | Description |
|------|------|
| `/help` | Toggle command and keybinding help |
| `/status` | Session, plan mode, skill, step and token status |
| `/clear` | Clear display and conversation context |
| `/session` | Show session ID and workspace |
| `/plan on\|off` | Set plan mode |
| `/effort none\|low\|medium\|high`, `/think ...` | Set thinking effort; `default` restores the default |
| `/stop` | Cancel the running task |
| `/todo` | Show the todo list |
| `/subagents [list\|cancel ID\|send ID TEXT]` | Inspect or manage subagents |
| `/timeline` | Recent session events |
| `/context RUN_ID STEP_ID` | Show a context snapshot |
| `/recover [status\|retry\|save]` | Recovery status and save retry |
| `/undo` / `/redo` / `/reset` | Checkpoint operations |
| `/compact [instructions]` | Compact session memory |
| `/new` / `/sessions` / `/resume ID` | Create, list and restore sessions |
| `/skills` / `/skill ID` | List or select a skill |
| `/memory [list\|search\|short\|delete\|clear\|reflect]` | Memory operations |
| `/kb [list\|search\|ingest]` | Knowledge base operations |
| `/wiki [list\|stats\|query\|lint\|reviews\|text]` | Wiki operations |
| `/stats [days]` / `/logs` / `/trace ID` | Runtime statistics and traces |
| `/health` / `/alerts [days]` / `/audit` | Health checks, alerts and audit |
| `/settings` / `/model` / `/providers` / `/persona` | Configuration summary and model info |
| `/plugin` | Skill, hook and MCP discovery |
| `/eval [tasks\|suites\|run SUITE]` | Evaluation entry points |
| `/attach [list\|add PATH\|remove INDEX\|clear]` | Attachments |
| `/draft [show\|load PATH\|clear\|send]` | Drafts |
| `/quit`, `/exit` | Exit |

See [TUI commands](tui-commands.md) for details.

### Line Mode

When stdin is not a character device, `nexus tui` uses `runLineTUI` with a smaller command set: `/help`, `/session`, `/status`, `/config`, `/sessions`, `/new`, `/resume ID`, `/history [N]`, `/search TEXT`, `/clear`, `/plan on|off`, `/skills`, `/skill ID`, `/todos`, `/memory`, `/effort LEVEL`, `/exit`, `/quit`. Tool confirmations are read from the next line with a `[y/N]` prompt.

## Design Patterns

| Pattern | Application |
|------|------|
| **Cobra command tree** | One `newXxxCommand()` per domain, errors returned through `RunE` |
| **Bubble Tea Elm architecture** | `Update` handles keys and events, `View` renders, `Init` subscribes to the event channel |
| **Lip Gloss styling** | `AdaptiveColor` supports light/dark terminals; colors centralized in `tui_ui.go` |
| **Event channel** | Agent callbacks write to a buffered channel so the reasoning loop never blocks |
| **Shared runtime** | CLI, TUI and desktop share `app.Runtime`, sessions, memory and evaluation services |
