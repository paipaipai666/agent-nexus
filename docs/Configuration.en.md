> **[中文](Configuration.md) | [English](Configuration.en.md)**

# ⚙ Configuration Reference

## Load Order

```
Built-in defaults  <  Environment variables (only keys absent from YAML)  <  config.yaml
```

Environment variables fill only top-level keys **absent from YAML**, so an explicitly written YAML key is never overridden by the environment. `nexus config` labels each row with its source (`default` / `config.yaml` / `env`).

- Config file: `${AGENTNEXUS_HOME}/config.yaml`; the root defaults to `~/.agentnexus`
- Data root: `AGENTNEXUS_HOME` (default `~/.agentnexus`)
- Variable name: `AGENTNEXUS_` + upper-case key, e.g. `AGENTNEXUS_LLM_MODEL_ID`, `AGENTNEXUS_MCP_ENABLED`
- Top-level keys only; no `__` nesting. Lists, maps, and structs are parsed as YAML text, e.g. `AGENTNEXUS_HOOKS='[{event: agent_end, command: notify}]'`
- When legacy `llm_model_id` / `llm_base_url` / `llm_api_key` and `llm_providers` coexist, model resolution prefers `llm_providers`; the legacy fields are a fallback

## Key Paths

In this table `${HOME}` means the data root `${AGENTNEXUS_HOME}`.

| Data | Default Path | Environment Variable |
|------|----------|----------|
| Config file | `${HOME}/config.yaml` | — |
| Skills | `${HOME}/skills/` | — |
| User hooks | `${HOME}/hooks.yaml` | — |
| Project hooks | `hooks.yaml` under `<workspace>/.agentnexus` | — |
| Hook trust | `${HOME}/hook_trust.json` | — |
| Vector store | `go_vectors` table in `${HOME}/rag_catalog.db` | - |
| Memory database | `${HOME}/memory.db` | `AGENTNEXUS_MEMORY_DB_PATH` |
| Traces | `${HOME}/traces/` | `AGENTNEXUS_TRACES_DIR` |
| Knowledge base catalog | `${HOME}/rag_catalog.db` | `AGENTNEXUS_RAG_CATALOG_DB_PATH` |
| Hook journal | `${TRACES_DIR}/hooks.jsonl` | — |
| Model capability cache | `${HOME}/capability-cache/` | — |

## LLM and Models

| Field | Default | Description |
|------|--------|------|
| `llm_api_key` | — | API key for the legacy single-provider mode |
| `llm_model_id` | — | Model ID for the legacy single-provider mode (provider prefix allowed) |
| `llm_base_url` | — | Base URL for the legacy mode; must start with `http://` or `https://` |
| `llm_timeout` | `60` | Request timeout (seconds) |
| `model_tool_calling` | `null` | Override tool-calling capability detection |
| `model_json_mode` | `null` | Override JSON-mode detection |
| `model_thinking` | `null` | Override thinking detection |
| `model_thinking_effort` | `medium` | `none` / `low` / `medium` / `high` |
| `llm_providers` | `[]` | Multi-provider list, see below |
| `active_provider` | `""` | Selected provider |
| `active_model` | `""` | Selected model as `provider/model_id` |
| `judge_model` | `""` | Judge model as `provider/model_id`; outranks legacy Judge fields |
| `judge_model_id` | `""` | Legacy judge model ID |
| `judge_api_key` | `""` | Legacy judge key; falls back to the active model key |
| `judge_base_url` | `""` | Legacy judge base URL |

### `llm_providers[]`

| Field | Default | Description |
|------|--------|------|
| `name` | — | Provider name used as the `active_model` prefix |
| `base_url` | — | Must start with `http://` or `https://` |
| `api_key` | — | |
| `timeout` | `60` | Seconds; must be greater than 0 |
| `models` | `[]` | Each entry has `model_id` plus optional `override` |
| `model_id` | `""` | Legacy single-model form, converted into one `models` entry |

`models[].override` can set `context_length`, `max_output_tokens`, `supports_vision`, `supports_tool_calling`, `supports_json_mode`, `supports_json_schema`, `supports_thinking`, `supports_parallel_tool_calls`, `input_price_cny_per_mtok`, `output_price_cny_per_mtok`.

Judge resolution: `judge_model` → legacy Judge fields (if any is set) → active model.

## Agent and Subagents

| Field | Default | Description |
|------|--------|------|
| `max_agent_steps` | `50` | Max ReAct steps, range 1–200 |
| `append_system_prompt` | `""` | Appended to the end of the system context; never overrides safety constraints |
| `subagent_max_concurrent` | `3` | Maximum concurrent subagents, range 1–8; the runtime semaphore uses this value |
| `subagent_timeout_sec` | `1800` | Subagent timeout (seconds), must be greater than 0 |
| `subagent_collaboration_enabled` | `true` | When `false`, `subagent_start`, `subagent_wait`, and `subagent_send` plus child `report`/`ask` tools are not registered, and message posts are rejected; `subagent_run` remains available |

## Memory, Context, and Compaction

| Field | Default | Description |
|------|--------|------|
| `memory_db_path` | `${HOME}/memory.db` | Filled with the default path during finalization when empty |
| `traces_dir` | `${HOME}/traces` | Same |
| `max_memories` | `1000` | Long-term memory cap, range 100–100000 |
| `memory_ttl_days` | `90` | Expiry in days, range 7–365 |
| `memory_llm_gate` | `false` | Run an LLM gate before saving |
| `trace_retention_days` | `30` | Range 1–365 |
| `transcript_enabled` | `true` | Session transcript archiving |
| `autocompact_buffer_tokens` | `8000` | Range 1000–100000 |
| `memory_index_segment_size` | `20` | Range 5–100 |
| `memory_index_max_tokens` | `4000` | Range 500–100000 |
| `large_result_threshold` | `10240` | Large-result folding threshold (bytes), range 1024–1048576 |
| `offload_enabled` | `true` | Offload large results to disk |
| `snip_enabled` | `true` | Trim history fragments |
| `time_microcompact_interval` | `300` | Seconds, range 60–3600 |
| `post_compact_max_files` | `5` | Range 1–100 |
| `post_compact_token_per_file` | `5000` | Range 500–50000 |
| `post_compact_token_budget` | `50000` | Range 1000–200000 |

## RAG and Embeddings

| Field | Default | Description |
|------|--------|------|
| `enable_contextual_retrieval` | `false` | Reserved; the Go ingestion path does not consume it yet |
| `enable_query_rewrite` | `true` | Query rewrite |
| `enable_multi_query` | `true` | Multi-variant retrieval |
| `enable_hyde` | `false` | HyDE |
| `hyde_question_only` | `true` | Generate only questions for HyDE |
| `enable_context_expansion` | `true` | Reserved; the Go retrieval path does not consume it yet |
| `rag_multi_query_count` | `3` | Range 1–5 |
| `rag_context_window` | `1` | Reserved; range 0–3 |
| `rag_context_max_chunks` | `6` | Reserved; range 1–12 |
| `embedding_model` | `BAAI/bge-small-zh-v1.5` | Local embedding model |
| `reranker_model` | `BAAI/bge-reranker-v2-m3` | Local reranker |
| `chroma_persist_dir` | `${HOME}/chroma` | Compatibility key; only used to derive the parent directory for offload/history files |
| `rag_catalog_db_path` | `${HOME}/rag_catalog.db` | Knowledge base catalog database |
| `rag_default_namespace` | `default` | |
| `rag_collection_prefix` | `kb_` | |

## Wiki

| Field | Default | Description |
|------|--------|------|
| `wiki_enabled` | `false` | Kept in sync with `modules.wiki.enabled` |
| `wiki_namespace` | `wiki` | |
| `wiki_review_sla_p1_days` | `7` | Range 1–90 |
| `wiki_review_sla_p2_days` | `14` | Range 1–90 |
| `wiki_review_sla_p3_days` | `30` | Range 1–180 |
| `wiki_propagation_max_depth` | `3` | Range 1–10 |
| `wiki_calibration_retrigger_pct` | `0.5` | Range 0.1–2.0 |
| `wiki_jaccard_direct_quote` | `0.6` | Range 0–1 |
| `wiki_jaccard_paraphrase` | `0.4` | Range 0–1 |
| `wiki_cosine_paraphrase` | `0.7` | Range 0–1 |
| `wiki_cosine_source` | `0.35` | Range 0–1 |
| `wiki_drift_threshold` | `0.5` | Range 0–1 |

## Shell and Files

| Field | Default | Description |
|------|--------|------|
| `shell_enabled` | `true` | |
| `shell_confirm` | `true` | Retained field; HITL is controlled by tool `RequireHITL` |
| `shell_timeout` | `30` | Seconds, range 1–300 |
| `shell_execution_backend` | `auto` | `auto` / `native` / `docker` / `disabled` / `local_unsafe` |
| `shell_execution_memory_mb` | `256` | Range 64–8192 |
| `shell_execution_docker_image` | `python:3.11-slim` | Docker backend image |
| `file_read_max_mb` | `10.0` | Range 1–100 |
| `allowed_paths` | `[]` | Extra roots beyond the workspace and `${HOME}` |
| `shell_blacklist` | `[]` | Additional regex blacklist; built-in dangerous patterns always apply |

## MCP

| Field | Default | Description |
|------|--------|------|
| `mcp_enabled` | `false` | Connect MCP servers at startup |
| `mcp_startup_timeout` | `15` | Declared and validated; connection timeout currently comes from each server's `timeout_sec` |
| `mcp_servers` | `[]` | Server list, see [MCP Integration](MCP-Integration.en.md) |

### `mcp_servers[]`

| Field | Default | Description |
|------|--------|------|
| `name` | — | Required; used for tool prefix and status lookup |
| `enabled` | `true` | |
| `transport` | `stdio` | `stdio` / `streamable_http`; `http` normalizes to `streamable_http` |
| `command` | `null` | Required for stdio |
| `args` / `env` / `cwd` | `[]` / `{}` / `null` | stdio launch options |
| `url` / `headers` | `null` / `{}` | URL required for streamable_http |
| `tool_prefix` | `null` | Tool-name prefix; defaults to `name` |
| `include_tools` / `exclude_tools` | `[]` | Filter by remote or local name |
| `import_tools` | `true` | Do not import tools when false |
| `import_resources` / `import_prompts` | `true` | Parsed and retained; bridge tools follow what the server actually returns |
| `auto_context` | `true` | Inject resource/prompt summaries into context |
| `auto_context_max_items` | `20` | Range 0–200 |
| `auto_context_max_chars` | `4000` | Range 0–50000 |
| `health_check_interval_sec` | `30` | Declared and validated; no background health loop runs |
| `reconnect_initial_delay_sec` / `reconnect_max_delay_sec` | `1` / `60` | Declared and validated; reconnect is manual via retry/reload |
| `reconnect_max_attempts` | `0` | Declared and validated |
| `max_concurrency_per_server` | `4` | Declared and validated |
| `allowed_agents` | `[react_agent, subagent_explorer, subagent_executor]` | Tool RBAC allowlist |
| `risk_level` | `medium` | `low` / `medium` / `high` |
| `require_hitl` | `false` | Require confirmation for every call |
| `timeout_sec` | `60` | Connect and call timeout, range 1–600 |
| `rate_limit_per_min` | `10` | Per-tool calls per minute; 0 disables the limit |

## Hooks

| Field | Default | Description |
|------|--------|------|
| `hooks` | `[]` | Inline command hooks |
| `hooks_enabled` | `true` | When false, no hook is discovered |
| `hook_trust` | `strict` | `strict` gates project hooks; `bypass` skips the gate |
| `hitl_hooks_may_approve` | `false` | Retained field; no hook-approval path exists |
| `hook_schema_check` | `true` | Retained field; the event allowlist is enforced during config validation |
| `hooks_journal` | `true` | Write `${TRACES_DIR}/hooks.jsonl` |
| `plugins_allow_code` | `false` | Retained field; no plugin code loader exists |

### `hooks[]`

| Field | Default | Description |
|------|--------|------|
| `event` | — | Required; must be a supported event |
| `command` | — | Required; run through `sh -c` (`cmd /c` on Windows) |
| `matcher` | `null` | Regex applied to `payload["name"]` |
| `timeout` | `10` | Seconds; greater than 0 and at most 600 |
| `async` | `false` | Parsed and surfaced; execution is currently synchronous |
| `enabled` | `true` | |
| `on_failure` | `warn` | `warn` / `block`; `block` is allowed only for interceptable events |

## Skills and Extensions

| Field | Default | Description |
|------|--------|------|
| `skills_default_namespace` | `default` | Namespace when no subdirectory is present |
| `default_skill` | `""` | Default skill as `namespace/id` |
| `skill_auto_route` | `true` | Auto-select a skill from user input |
| `skill_auto_route_min_score` | `2.0` | Minimum auto-route score, range 0.1–100 |
| `skill_auto_route_margin` | `0.75` | Minimum top-two score gap, range 0–100 |
| `skill_auto_route_llm_fallback` | `true` | Declared and validated; the Go router has no LLM fallback |
| `skill_context_token_ratio` | `0.02` | Declared and validated, range 0.001–0.2 |
| `skill_context_max_tokens` | `4000` | Declared and validated, range 200–50000 |
| `extensions_enabled` | `true` | Reported by `GET /api/config/extensions` |
| `extensions_dirs` | `[]` | Appended to skill discovery roots |
| `plugins_auto_discover` | `true` | Retained field; no plugin discoverer exists |

## Runtime and Budgets

| Field | Default | Description |
|------|--------|------|
| `runtime_profile` | `default` | Runtime profile |
| `budget_simple_max_tokens` | `5000` | Range 1000–100000 |
| `budget_complex_max_tokens` | `50000` | Range 5000–500000 |
| `budget_high_value_max_tokens` | `200000` | Range 10000–2000000 |
| `budget_exceed_strategy` | `compress` | |

## Module Selection

```yaml
modules:
  agent:         { enabled: true }
  short_term:    { enabled: true }
  long_term:     { enabled: true }
  wiki:          { enabled: false }
  evaluation:    { enabled: true }
  observability: { enabled: true }
```

Each entry supports `enabled` and `factory`. The Go runtime assembles fixed components; `factory` is parsed but no factory loader exists. `modules.wiki.enabled` and `wiki_enabled` stay in sync: when `modules.wiki` is omitted it takes `wiki_enabled`, otherwise `modules.wiki` wins. See [Runtime Modules](Runtime-Modules.md).

## Persona

```yaml
persona:
  agent_name: "Nexus"
  identity: "Dev partner"
  tone: "Direct, concise"
  projects:
    - name: "AgentNexus"
      focus: "v0.2.0 release"
```

| Field | Default | Description |
| --- | --- | --- |
| `persona.agent_name` | `""` | Agent name |
| `persona.identity` | `""` | Role definition |
| `persona.tone` | `""` | Communication style |
| `persona.projects` | `[]` | Each with `name`, `focus`; empty `focus` becomes `进行中` |

Also editable in the Desktop Settings page.

## Other

| Field | Default | Description |
| --- | --- | --- |
| `tavily_api_key` | — | Required for `web_search` / `web_fetch` |
| `enable_user_reaction` | `true` | Declared and validated; `express_reaction` is currently always registered |
| `capabilities` | `{}` | Runtime capability state; finalization ensures `states`, `skills`, `mcp_servers` maps exist |

## Serving

`nexus serve` starts the HTTP/WebSocket API used by the desktop app:

| Flag | Default | Description |
|------|--------|------|
| `--host` | `127.0.0.1` | Listen address |
| `--port` | `18765` | Listen port |
| `--no-auth` | off | Do not generate a WebSocket auth token |

The ready line is JSON: `{"status":"ready","port":18765,"auth_token":...}`; a random token is generated unless `--no-auth` is set.