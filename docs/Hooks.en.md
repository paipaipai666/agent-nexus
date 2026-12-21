# 🪝 Hooks

AgentNexus's deterministic rule layer: user-declared commands run at fixed lifecycle points. The Go runtime implements **command hooks only**. There are no in-process hooks, decorator callbacks, or plugin callbacks.

## Command Hooks

```yaml
# config.yaml hooks: section (managed layer, trusted)
# ${AGENTNEXUS_HOME}/hooks.yaml (user-global, trusted)
# hooks.yaml under <workspace>/.agentnexus (project, fingerprint trust required)
hooks:
  - event: before_tool_call
    matcher: "file_write|shell_exec"    # optional regex over payload["name"]
    command: "./scripts/protect.sh"
    timeout: 30                         # seconds, default 10, max 600
    async: false                        # execution is currently synchronous
    enabled: true
    on_failure: warn                    # warn | block (interceptable events only)
```

Sources are discovered in order `config.yaml` → `${AGENTNEXUS_HOME}/hooks.yaml` → `hooks.yaml` under `<workspace>/.agentnexus`. Every matching hook runs; a blocking hook stops the rest of the chain.

`matcher` checks only `payload["name"]`, so it is meant for tool events. An invalid regex skips that hook.

## Execution Contract

- Subprocess: `sh -c` on Unix, `cmd /c` on Windows; working directory is the workspace
- **stdin**: JSON `{"hook_event", "session_id", "workspace", "payload", "abort_supported"}`
- **exit 0**: success; stdout may be JSON with `{"payload": {...}, "context": "text"}`
- **exit 2**: recorded as `blocked`; only interceptable events (`before_*`, `user_prompt_submit`, `agent_stop`, `permission_request`) actually block; stderr is the reason
- **other non-zero / timeout / spawn failure**: recorded as `error` or `timeout`; does not block

Fields returned under `payload` merge into `Result.Payload`. The current agent consumes `payload["arguments"]` from `before_tool_call` to replace tool arguments; `context` is parsed into `Result.Context` but existing call sites do not inject it into the model context.

`on_failure` is validated (`block` is allowed only for interceptable events), but runtime blocking depends solely on exit 2 from an interceptable event.

### Environment Isolation

Hooks inherit only an allowlist: `PATH`, `HOME`, `USERPROFILE`, `TEMP`, `TMP`, `SYSTEMROOT`, `COMSPEC`, `LANG`, `LC_ALL`, `APPDATA`, `LOCALAPPDATA`, plus all `AGENTNEXUS_*` variables. LLM API keys and other secrets never propagate.

### Timeout

Each hook gets its own limit: `timeout` defaults to 10 seconds and is capped at 600. On timeout Windows terminates the tree with `taskkill /F /T`; Unix kills the child process.

## Events

Config validation accepts the events below. **The current Go agent actually fires only 7**:

| Event | Payload keys | Blocking effect |
| --- | --- | --- |
| `user_prompt_submit` | `question`, `session_id` | Blocking aborts the run before it starts |
| `agent_start` | `question`, `session_id` | Blocking result ignored |
| `agent_stop` | `answer`, `session_id` | Runs before finalization. A block requests a revision, up to two vetoes. A persistent block replaces the rejected text and sets `blocked`. |
| `agent_end` | `answer`, `steps`, `agent_id`, `session_id` | Blocking result ignored |
| `before_tool_call` | `name`, `arguments`, `session_id` | Blocking skips the tool; `payload.arguments` may replace arguments |
| `after_tool_call` | `name`, `arguments`, `result`, `session_id`, `error` | Observe only |
| `on_tool_error` | `name`, `arguments`, `result`, `session_id`, `error` | Observe only |

The following events pass config validation but have no fire site today:

`permission_request`, `notification`, `before_model_call`, `after_model_call`, `before_memory_op`, `after_memory_op`, `before_llm_call`, `after_llm_call`, `before_ltm_save`, `after_ltm_save`, `before_ltm_search`, `after_ltm_search`, `before_shell_exec`, `after_shell_exec`, `before_registry_invoke`, `after_registry_invoke`, `before_mcp_connect`, `after_mcp_connect`, `before_mcp_call_tool`, `after_mcp_call_tool`, `before_subagent_run`, `after_subagent_run`, `before_rag_search`, `after_rag_search`, `before_kb_ingest`, `after_kb_ingest`, `before_checkpoint`, `after_checkpoint`, `before_plugin_load`, `after_plugin_load`, `before_app_build`, `after_app_build`, `before_compact`, `after_compact`, `before_workflow_step`, `after_workflow_step`, `before_eval_run`, `after_eval_run`.

## Trust

Project hooks are fingerprinted with `sha256(source path + event + command)` and stored in `${AGENTNEXUS_HOME}/hook_trust.json` (`{"trusted": ["..."]}`). Untrusted project hooks do not run but remain visible in `nexus hooks list` and `GET /api/hooks`.

- `nexus hooks trust approve <fingerprint>`
- `nexus hooks trust revoke <fingerprint>`
- `POST /api/hooks/trust {"fingerprint": "...", "action": "approve" | "revoke"}`
- `hook_trust: bypass` skips the project trust check

Hooks in `config.yaml` and the user-level `hooks.yaml` are trusted by default.

## Journal

With `hooks_journal: true`, each hook result is appended to `${TRACES_DIR}/hooks.jsonl`:

```json
{"event":"before_tool_call","hook":"...","kind":"command","outcome":"ok","duration_ms":12,"exit_code":0,"stderr":"","timestamp":"...","ts":...}
```

`outcome` is `ok`, `blocked`, `error`, or `timeout`. The in-memory journal keeps the last 200 entries; `nexus hooks journal` and `GET /api/hooks` return the last 50.

## Management

```text
nexus hooks list
nexus hooks trust approve FINGERPRINT
nexus hooks trust revoke FINGERPRINT
nexus hooks journal
```

```text
GET  /api/hooks
POST /api/hooks/trust
```

With `hooks_enabled: false`, no hook is discovered. `hook_schema_check` and `plugins_allow_code` are retained configuration without a corresponding runtime check or code loader.
