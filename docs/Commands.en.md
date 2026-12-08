> **[中文](Commands.md) | [English](Commands.en.md)**

# ⌨ Commands Reference

The Cobra command tree has 20 top-level commands: 10 direct commands, 8 subcommand groups, plus the built-in `completion` and `help`. Every command and flag below comes from `go/internal/cli`.

## Global Behavior

- Auto-loads `~/.agentnexus/config.yaml`; `AGENTNEXUS_<KEY>` environment variables are applied only when the key is absent from the file
- Errors go to stderr with exit code 0/1; invalid `--continue` arguments exit 2
- There is no global `-n` switch to skip confirmations. Tools that require HITL are blocked when no confirmation channel exists; `nexus tui` and `nexus serve` provide one

## Top-Level Commands

| Command | Description |
|------|------|
| `nexus init` | First-time interactive setup (LLM API Key / Model / Base URL, all required) |
| `nexus config [key] [value]` | View or set config; `-s/--set <key> -v/--value <val>` also work |
| `nexus version` | Show version |
| `nexus sessions [-n N] [-r ID]` | List recent sessions or restore by ID |
| `nexus tui` | Launch the terminal chat UI |
| `nexus --continue[=<session_id>]` | Resume the latest or a specific TUI session in this directory |
| `nexus serve [--host H] [--port N] [--no-auth]` | Start the HTTP/WebSocket API server; defaults to `127.0.0.1:18765`; `--no-auth` disables WebSocket token validation |
| `nexus stats [-d N]` | Token cost statistics; default last 7 days |
| `nexus audit [-n N] [-t TOOL]` | Tool audit log; default 20 entries |
| `nexus health` | System health checks (LLM/MCP/Memory/Disk) |
| `nexus alerts [-d N] [-s SEVERITY]` | Alert history; default last 7 days |
| `nexus completion bash\|zsh\|fish\|powershell` | Generate a shell completion script |

## Knowledge Base `nexus kb`

| Command | Description |
|------|------|
| `kb add <path>` | Add a file or directory (PDF/MD/TXT/HTML/JSON/DOCX/XLSX and source text) |
| `kb list` | Knowledge base status and chunk count |
| `kb search <query> [--top-k N] [--view V] [--source S] [--format F] [--section S] [--page N] [--block-type T] [--has-code/--no-code] [--has-list/--no-list] [--heading-depth N]` | Hybrid search; defaults `--top-k 5 --view section` |
| `kb reconcile [--dry-run]` | Reconcile catalog with the vector store; `--dry-run` only reports mismatches |
| `kb prepare [--reranker]` | Download and verify local models and rebuild legacy indexes; `--reranker` also prepares the reranker |

## Memory `nexus memory`

| Command | Description |
|------|------|
| `memory list [--limit N]` | View long-term memory; default 10 |
| `memory clear` | Clear long-term memory |
| `memory project` | Show the current project's `.agentnexus/` memory index and status |
| `memory pending [--limit N]` | List pending memory proposals; default 20 |
| `memory approve <id>` | Approve a pending memory |
| `memory reject <id>` | Reject a pending memory |
| `memory stats` | Memory health metrics |
| `memory reflect [-d N] [--max-memories N]` | Summarize recent notes into pending proposals |

## Logs `nexus logs`

| Command | Description |
|------|------|
| `logs list [-d N]` | List historical traces; default last 7 days |
| `logs view [-t <trace_id>]` | Show a trace's span tree |

## Evaluation `nexus eval`

Direct commands:

| Command | Description |
|------|------|
| `eval tasks [--category C] [--difficulty D] [--type T]` | List evaluation tasks |
| `eval validate` | Validate dataset integrity |
| `eval run <task_id> [--trials N]` | Run one task |
| `eval suites` | List evaluation suites |
| `eval suite-run <name> [--trials N] [--concurrency N]` | Run a suite; default concurrency 4 |
| `eval compare <suite>` | Run a suite and compare against its baseline |
| `eval reports` | List evaluation reports |
| `eval stats` | Evaluation system statistics |
| `eval rag [--top-k N]` | RAG retrieval evaluation; default top-k 3 |
| `eval agent [-d N] [--json]` | Single-agent execution quality |
| `eval ci [-d N]` | CI mode; exits 1 on failure |
| `eval trajectory [-d N] [-t <trace_id>]` | Trajectory quality (deterministic rules) |
| `eval tool-selection [-d N]` | Tool selection and invocation quality |
| `eval coherence [-d N]` | Answer coherence and completeness |
| `eval component [-d N]` | Component evaluation (Coder/Researcher/Executor/Analyst) |
| `eval hallucination [-d N] [-t <trace_id>] [--json]` | Unsupported-claim detection |
| `eval memory` | Long-term memory health metrics |
| `eval code-bench [-n N] [-j N]` | Coding evaluation suite; default concurrency 2 |
| `eval humaneval [-D <dataset>] [-t <trace_id>]` | HumanEval code generation |
| `eval swe-bench [-D <dataset>]` | SWE-bench issue resolution |
| `eval fine-grained [-s <suite>] [-n N] [-j N]` | Per-task, per-grader results; default suite `coding` |
| `eval memory-bench [-n N]` | Long-term memory self-retrieval benchmark; default 20 |
| `eval calibrate [-o <path>] [-s <score_file>] [--top-k N]` | Export RAG judge calibration samples |
| `eval fg [--judge] [--json <path>] [-s <scope>]` | Per-module quality, cost and performance metrics |

Subcommand groups:

| Command | Description |
|------|------|
| `eval task list [-c C] [-d D] [-t T] [--json]` | List tasks |
| `eval task show <task_id>` | Task detail |
| `eval task validate` | Validate the dataset |
| `eval task run <task_id> [-n N]` | Run one task |
| `eval suite list` | List suites |
| `eval suite show <name>` | Suite detail |
| `eval suite run <name> [--ci] [-n N] [-j N]` | Run a suite; `--ci` exits 1 on failure |
| `eval suite baseline list` | List baselines |
| `eval suite baseline save <name>` | Run a suite and save its baseline |
| `eval suite baseline compare <name>` | Compare with the baseline |
| `eval baseline save <suite>` | Run a suite and save its baseline |
| `eval baseline show <suite>` | Show a saved baseline |
| `eval transcript list [-d N] [-n N] [-t TOOL] [-k KEYWORD] [--json]` | List trace transcripts |
| `eval transcript show <trace_id>` | Show all spans of one trace |
| `eval transcript failures [-d N] [-n N]` | Show failed traces |
| `eval benchmark list` | List retrieval benchmark suites |
| `eval benchmark run <suite> [--mode dense\|hybrid\|sparse] [--dataset NAME]` | Run a real retrieval benchmark |
| `eval benchmark gate [-s SUITE] [-m METRIC] [--min N] [-r REPORT]` | CI regression gate; defaults `multihop`, `ndcg@10` |

## Skill `nexus skill`

| Command | Description |
|------|------|
| `skill list [-n <namespace>]` | List installed skills |
| `skill get <id>` | Show skill detail |
| `skill validate [<id>]` | Validate a skill definition |
| `skill use <id>` | Set the default skill |
| `skill reset` | Clear the default skill |
| `skill status` | Current skill status |
| `skill init <id> [--name N] [--description D] [--workflow] [--force]` | Create a template under `~/.agentnexus/skills` |

## Hooks `nexus hooks`

| Command | Description |
|------|------|
| `hooks list` | List discovered command hooks |
| `hooks journal` | Show recent hook executions |
| `hooks trust approve <fingerprint>` | Trust a project hook |
| `hooks trust revoke <fingerprint>` | Revoke project-hook trust |

## MCP `nexus mcp`

| Command | Description |
|------|------|
| `mcp status` | Show MCP server status |
| `mcp tools [--server S]` | List MCP tools |
| `mcp resources [--server S]` | List MCP resources |
| `mcp prompts [--server S]` | List MCP prompts |
| `mcp retry [--server S]` | Retry failed servers |
| `mcp reload [--server S]` | Reload servers |
| `mcp enable <server>` / `mcp disable <server>` | Enable or disable a server |

## Wiki `nexus wiki`

Knowledge base management with confidence-based routing for RAG queries and health checks.

| Command | Description |
|------|------|
| `wiki init <namespace>` | Initialize wiki for a RAG namespace |
| `wiki ingest <source> [-n N] [-t T]` | Ingest a source document; defaults namespace `default`, type `concept` |
| `wiki query <question> [-n N] [-r] [-k N]` | Query with confidence routing; `-r` forces RAG fallback, default top-k 5 |
| `wiki lint [-n N]` | Run health checks (consistency, drift, coverage) |
| `wiki stats [-n N]` | Show wiki health statistics |
| `wiki backfill [-n N]` | Rebuild the wiki from scratch |
| `wiki full-check [-n N]` | Run the full check (stats + lint) |
| `wiki calibrate <sample_file>` | Run threshold calibration on labeled samples |

### Wiki Review Subcommands

| Command | Description |
|------|------|
| `wiki review list [-s status] [-l N]` | List review queue items; defaults `pending`, 20 |
| `wiki review resolve <item_id>` | Resolve one review item |
| `wiki review process` | Process overdue review items (automatic downgrade) |
