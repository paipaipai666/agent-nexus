> **[中文](Observability.md) | [English](Observability.en.md)**

# 📈 Observability

AgentNexus observability is built around **seven observable objects**: goals, plans, context, tools, state, cost, and evaluation. The implementation lives in `go/internal/trace` (collection and storage) and `go/internal/observability` (stats, audit, alerts, drift), exposed through the CLI, HTTP API, desktop app, and TUI.

## Architecture Overview

| Layer | Implementation | Description |
| --- | --- | --- |
| Trace collection | `trace.Manager` | `task` / `llm` / `tool` spans, written when each span ends |
| Event storage | `~/.agentnexus/traces/*.jsonl` + SQLite | Trace JSONL; session events and context snapshots in `memory.db` |
| Metrics | `observability.ComputeStats` / `GET /api/stats` | Tokens, cost, latency, success rate, tool failure rate, prompt cache |
| Audit | `tools.Registry` in-memory audit + trace `tool` spans | `GET /api/audit`, `nexus audit`, TUI |
| Alerting | `observability.AlertManager` + `~/.agentnexus/alerts/*.jsonl` | Rule engine and alert history |
| Health | `Runtime.Health()` / `GET /health` | Six subsystem readiness checks |
| Session timeline | `session_events` / `context_snapshots` | Per-session steps and model context |

## Trace System

- **Storage**: `~/.agentnexus/traces/{YYYY-MM-DD}.jsonl`, one file per day; a file over 100MB rolls to `{date}_{n}.jsonl`.
- **Write timing**: every span is appended as one JSON line when `EndSpan` runs; there is no exit-time batch flush.
- **Retention**: config `trace_retention_days` defaults to 30; `trace.Manager` stores the value but does not currently delete old files.
- **Lifecycle**: `Tracer.Start(task, metadata)` creates the root `task` span → `StartSpan` / `EndSpan` record children → `End` closes remaining spans.

### Span Types

| Span | Source | Recorded data |
| --- | --- | --- |
| `task` | Root span | `input.task` (truncated to 5000 chars), metadata from the caller |
| `llm` | Each model call | Input `model`, `messages_count`, `strategy`; output `text_preview` (500 chars), `tool_count`; metadata `status`, `model`, `input_tokens`, `output_tokens`, `cache_hit_tokens`, `cache_miss_tokens`, `tools` |
| `tool` | Each tool call | Input `tool_name`, `caller`; output `result_summary` (500 chars); metadata `status` (ok/error) |

### JSONL Fields

One span per line:

| Field | Type | Description |
| --- | --- | --- |
| `trace_id` / `span_id` / `parent_span_id` | string | Trace and span identity |
| `name` | string | `task` / `llm` / `tool` |
| `start_time` / `end_time` | float | Unix seconds |
| `latency_ms` | float | End minus start |
| `input` / `output` / `metadata` | object | See above |

## Drift Detection

`observability.DriftDetector` implements five drift signals with fixed thresholds:

| Signal | Detection logic | Severity |
| --- | --- | --- |
| `goal_drift` | Keyword Jaccard overlap with the original goal below 0.15 (below 0.05 is critical) | warning / critical |
| `repeated_steps` | 3 consecutive identical tool calls, or a dominant single-tool ratio | warning |
| `subtask_overrun` | Steps used exceed 50% of `MaxSteps` | warning |
| `goal_rewrite` | Goal rewritten with overlap below 0.3 | warning |
| `unused_evidence` | Tool output carried anomaly signals that later steps ignored | warning |

`DriftDetector` is a standalone component driven by `NewDriftDetector(goal, maxSteps)`, `RecordStep`, and `Check`, producing a `DriftReport`. The default agent loop does not call it, so it does not inject corrective prompts automatically.

## Cost and Stats

`observability.ComputeStats(tracesDir, days)` scans JSONL and aggregates; `GET /api/stats` and `nexus stats` implement similar aggregation.

| Metric | Description |
| --- | --- |
| Tasks / successes / success rate | `task` span count; `metadata.status != "error"` counts as success |
| Input / output tokens | Sum over `llm` spans |
| Cost (CNY) | Flat ¥10 per million input tokens, ¥30 per million output tokens; no per-model pricing |
| Avg / P95 / P99 / max latency | From `task` span `latency_ms` |
| Tool calls / failure rate | `tool` spans; `status=error` counts as failure |
| Prompt cache hit rate | `cache_hit_tokens / (cache_hit_tokens + cache_miss_tokens)` |
| By model | `by_model` token and cost aggregation; `GET /api/stats` also returns date-based `by_date` |

`config.yaml` contains `budget_simple_max_tokens`, `budget_complex_max_tokens`, `budget_high_value_max_tokens`, and `budget_exceed_strategy`; the runtime does not currently use them to set `Run.TokenBudget`. Budget reminders come from the `TokenBudget` present in the run context.

## Alerting System

`observability.AlertManager` provides `AlertRule.Check(metrics)`, `AlertChannel.Send(alert)`, and `Evaluate` / `Emit` / `History` / `GetHistory`.

### Built-in Rules (`SetupDefaultAlerts`)

| Rule | Trigger | Severity |
| --- | --- | --- |
| `CostExceedRule` | `total_cost_cny` above 10 | warning |
| `ToolFailureSpikeRule` | Tool failure rate above 30% with at least 5 calls | warning |
| `TaskSuccessRateRule` | Success rate below 70% with at least 3 tasks | critical |
| `DriftCriticalRule` | `drift_critical_count` > 0 | critical |

### Channels and Storage

| Channel | Description |
| --- | --- |
| `ConsoleAlertChannel` | Prints to stdout |
| `LogAlertChannel` | Appends JSONL to the directory given at construction |

`GET /api/alerts` and `nexus alerts` read `~/.agentnexus/alerts/alerts_{date}.jsonl`. The default runtime does not create and wire an `AlertManager`; alerts appear only when a caller explicitly runs `SetupDefaultAlerts` and `Evaluate` periodically.

## Health Checks

`GET /health` calls `Runtime.Health()` and returns:

```json
{
  "status": "ok",
  "checks": {
    "llm": { "status": "ok", "model": "deepseek-v4-flash" },
    "memory": { "status": "ok", "memory_count": 42 },
    "traces_dir": { "status": "ok", "path": "~/.agentnexus/traces" },
    "disk_space": { "status": "ok", "free_gb": 120.5, "total_gb": 500.0, "used_pct": 45.2 },
    "mcp": { "status": "ok", "total": 3, "healthy": 3, "degraded": 0, "failed": 0 },
    "shell_sandbox": { "status": "ok", "backend": "bubblewrap" }
  },
  "uptime_seconds": 3600,
  "timestamp": 1760000000.0
}
```

With no model configured, `llm` is `degraded`, the overall status degrades, and HTTP returns 503. `GET /alive` always returns 200 for liveness probes.

## Audit Log

### Registry Audit

`tools.Registry` records an `AuditEntry` for tools with `AuditEnabled`:

| Field | Description |
| --- | --- |
| `tool_name` / `caller` | Tool and caller |
| `params` / `result_summary` | Session audits replace parameters and successful result text with `[REDACTED]`. Failed calls have an empty result. |
| `duration_ms` | Execution time |
| `hitl_triggered` / `hitl_decision` | Whether HITL fired and its result (`user_allowed` / `user_denied` / `no_channel` / `cancelled` / `timeout`) |
| `error` | `[REDACTED]` for errors or `null` otherwise |
| `status` / `gate` | `ok`/`blocked`/`error` and the gate that rejected or failed the call (`rbac`/`enabled`/`schema`/`rate_limit`/`hitl`/`timeout`/`panic`) |
| `risk_level` / `schema_validation` | Risk level; `schema_validation` covers parameter validation only (`passed`/`failed`/empty when never checked) |
| `timestamp` | Unix seconds |

### Read Paths

| Entry | Source |
| --- | --- |
| TUI `/audit` | Latest 20 entries from the current session, newest first |
| `GET /api/audit?session_id=…` | Recent entries for one session in completion order |
| `nexus audit` | Scans `tool` spans and prints tool, caller, result summary, and duration, newest first |

Each loaded session keeps its latest 256 entries in memory, shared by the main agent and its children. Only calls reaching the registry with auditing enabled are recorded. Restarting clears this history. Traces are stored separately and may contain tool output.

Supply one `session_id`. A missing or repeated ID returns 400. An unloaded session returns 404. The server matches `tool` by exact name before selecting the latest `limit` entries, default 50, range 1 to 100. Responses include `session_id`, `entries` and the returned `count`. Empty results use `[]`.

## Observation Entry Points

### CLI Commands

```bash
nexus stats --days 7           # Token cost stats
nexus audit --limit 20         # Tool audit (from trace tool spans)
nexus logs list --days 7       # Trace list
nexus logs view --trace-id X   # Trace span tree
nexus health                   # Health checks
nexus alerts --days 7          # Alert history
```

### API Endpoints

| Endpoint | Description |
| --- | --- |
| `GET /health` | Health check (readiness probe) |
| `GET /alive` | Liveness probe |
| `GET /api/stats?days=7` | Token and task stats |
| `GET /api/logs?days=7` | Trace list (latest 50) |
| `GET /api/logs/{traceID}` | Trace detail |
| `GET /api/audit?session_id=…&limit=50&tool=` | Session audit snapshot |
| `GET /api/alerts?days=7&severity=` | Alert history |
| `GET /api/alerts/rules` | Alert rule list |
| `GET /api/runtime/status` | Runtime status |

### Desktop GUI

| Page | Route | Function |
| --- | --- | --- |
| Stats | `/settings/stats` | Stat cards + token chart + trace detail |
| Health | `/settings/health` | Health dashboard (6 subsystems) |
| Alerts | `/settings/alerts` | Alert history + rules |
| Audit | `/settings/audit` | Audit viewer |
| Timeline | `/chat/{sessionId}/timeline` | Per-session steps and model context |
| StatusBar | Bottom bar | Connection, context window, token I/O |
| MCP | `/settings/mcp` | MCP server health dashboard |

## Session Timeline

The desktop timeline groups calls, skills, durations and context by run and step. The waterfall shows cumulative model latency or streamed character counts. Bar length represents the step’s contribution. Tool durations appear separately. Older events without either metric show timestamps. Select a step to inspect its events, output and context. Expand the tree to inspect individual calls, skills and child agents.

`view=timeline` combines consecutive stream fragments within a run and step into `token_summary` events. Page using `last_id` and `has_more`. Detailed view retains tool events. Use `view=raw` for individual stream fragments. `agent_id` defaults to `main`. Supply the child ID for child events and snapshots.

### Event Vocabulary

| Event | Content |
| --- | --- |
| `tool_start` / `tool_done` | Tool call and result: `name`, `arguments`, `result`, `id`, `duration_ms`, `risk_level`, `error` |
| `skill_recommended` / `skill_auto_selected` / `skill_loaded` | Recommendation, injection and on-demand loading |
| `turn_journal` | `LLM_CALL` metrics and `ANSWER_VETOED` reasons |
| `run_finished` | Status, usage and reasons for incomplete work |
| `thinking` | Model thinking text |
| `token` / `reasoning` | Streamed answer and reasoning fragments |
| `run_recovery` | Recovery record: status, answer, error, persistence result, failure advice |

### Data Path

```text
agent.Agent (OnEvent)
  ├─ before model call → ContextRecorder(step, messages) → context_snapshots
  └─ events → Session.RunTurn persist/emit
       ├─ RunJournal → session_events
       └─ emit: WebSocket push
```

- Storage: `memory.db` tables `session_events` (append-only, autoincrement `id` cursor) and `context_snapshots` (full messages JSON per run/step).
- The main run journal batches writes and reports failures through `timeline_error` in the recovery record.
- The event key is `(session_id, run_id, seq)`. Model metrics are stored separately and excluded from WebSocket replay.

### API

| Endpoint | Description |
| --- | --- |
| `GET /api/session/{sid}/events?after={id}&limit=2000` | Incremental event log |
| `GET /api/session/{sid}/context/{runID}/{stepID}` | Full context before that step's model call |
| `GET /api/session/{sid}/context-steps/{runID}` | Steps that have snapshots |

### Typical Troubleshooting Flow

```text
1. nexus stats → spot declining task success rate
2. nexus logs list → find failed trace_id
3. nexus logs view --trace-id X → inspect the span tree and locate the error step
4. Check tool span metadata.status == "error"
5. nexus audit → review tool calls and HITL results
6. nexus alerts → check for related alerts
7. nexus health → confirm subsystem status
```