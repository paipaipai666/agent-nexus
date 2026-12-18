> **[中文](Security.md) | [English](Security.en.md)**

# 🔒 Security Model

## Tool Governance

The agent calls `tools.Registry.InvokeContext` in `go/internal/tools/registry.go`. The registry applies the following checks in order.

1. **RBAC**: `AllowedAgents` restricts callers; `nil` means unrestricted;
2. **Enabled**: `Enabled=false` is rejected;
3. **Schema validation**: invalid parameters against `ParamSchema` are rejected;
4. **Rate limit**: `RateLimitPerMin` counts calls per tool per minute;
5. **HITL** requires explicit approval when `RequireHITL` is enabled. Denial, timeout, a missing channel or cancellation before dispatch prevents execution.
6. **Execution and timeout**: `TimeoutSec` cancels the call;
7. **Audit**: an `AuditEntry` is recorded when `AuditEnabled` is set.

`RiskLevel` (low / medium / high) is governance metadata used by HITL, the UI, and traces; the Registry does not block on it as a separate gate.

## Code Execution Security (shell_exec)

- The backend is selected by `shell_execution_backend`: `native`, `docker`, `auto` (default), `local_unsafe`, or `disabled`.
- `auto` degrades native sandbox → Docker (daemon probe first; failure keeps degrading) → warned local execution. Explicit `native` or `docker` returns an error instead of silently falling back.
- Shell blacklist has three layers: general, platform (Windows/Unix), and user `shell_blacklist`. Commands are NFKC-normalized before matching to reduce Unicode bypasses.
- Native sandbox environment filtering drops any variable whose name contains `KEY`, `TOKEN`, `SECRET`, `PASSWORD`, `PASSWD`, `CREDENTIAL`, `AUTH`, `COOKIE`, `SESSION`, or `PRIVATE`.

### Native Sandboxes

| Platform | Isolation | Network | Files |
| --- | --- | --- | --- |
| Linux | `bwrap --unshare-all --die-with-parent --new-session` | Separate network namespace, offline by default | System directories read-only; workspace bound as writable `/workspace`; `/tmp` is tmpfs |
| macOS | Seatbelt `sandbox-exec` with `(deny default)` plus the `bsd.sb` baseline | `(deny network*)` | `(deny file-read*)`, then allow workspace, system directories, and `/dev`; `(deny file-write*)`, then allow workspace, `/tmp`, `/private/tmp`, and standard output devices |
| Windows | Restricted token strips all privileges and disables the current user SID, then lowers integrity to Low; a Job Object contains the process tree | Job network rate-limited to 1 byte/s (not disconnected) | Workspace recursively labeled Low IL and granted `BUILTIN\Users` read/write; user profile directories are unreadable because the user SID is disabled |

### Platform Limitations

Windows:

- The restricted token disables the current user SID and `BUILTIN\Administrators`, then retains `BUILTIN\Users`; the workspace is recursively granted Users read/write. Files that grant only the user SID are denied; files or directories that also grant Users remain readable. This is not complete read isolation, so use the Docker backend for sensitive data.
- `HOME`, `USERPROFILE`, `APPDATA`, and `LOCALAPPDATA` are redirected into sandbox directories under the workspace so tools do not fail on unreadable profiles. Commands that require the current user identity or profile data may fail; use Docker when strict identity semantics matter.
- The workspace is persistently labeled Low Integrity, and files created by the sandbox keep that label. Reset with `icacls "C:\path\to\workspace" /setintegritylevel Medium /T`.
- The Job Object sets `KILL_ON_JOB_CLOSE`, a 64-process limit, and desktop/clipboard UI restrictions; timeout terminates the whole job.
- Network is throttled, not blocked. 1 byte/s makes network use impractical but does not forbid it; use the Docker backend when strict isolation matters.

macOS:

- Apple marks `sandbox-exec` deprecated, though it remains available as the Seatbelt entry point for command-line processes.
- The profile uses `(deny default)` plus the `bsd.sb` baseline, then denies read, write, and network, and allows the workspace, system directories, `/dev`, `/tmp`, and `/private/tmp`. Reads of user files outside the workspace are denied; metadata reads remain globally allowed.
- `file-map-executable` is globally allowed so system dylibs can load. This does not grant content reads.

Linux:

- The native backend requires `bubblewrap` (`bwrap` or `bubblewrap`) on the host. When missing, `auto` tries Docker next and then falls back to local execution with a warning; the `shell_sandbox` check in `nexus health` reports degraded.

The Docker backend uses `--network none`, `--cap-drop ALL`, `no-new-privileges`, `--pids-limit 64`, CPU and memory limits, and runs as the current user on non-Windows hosts.

## Path Sandbox (file tools)

Paths passed to `file_read` / `file_write` / `file_list` all go through `Toolkit.ResolvePath`:

1. Relative paths join the session workspace; `filepath.Abs` + `filepath.Clean` removes `..`;
2. `resolveExistingPath` resolves symlinks on existing ancestors;
3. `withinAny` checks the path is under an allowed root;
4. `filepath.EvalSymlinks` resolves again and rechecks, blocking symlink escapes.

Allowed roots = session workspace + `~/.agentnexus` + per-run attachment paths (`ExtraPaths`, valid only during the run) + config `allowed_paths`.

An escape returns `PathEscapeError` and the tool fails; there is no interactive “allow once” channel. `shell_exec`'s `cwd` also passes `ResolvePath`, and escapes are hard errors.

`allowed_paths` is a regular config field and can be changed through `PUT /api/config`. `shell_blacklist` is explicitly rejected by the server (403) and stays local to `config.yaml`.

## PII Masking

`go/internal/pii` performs partial masking for emails, phone numbers, `sk-` API keys, and card numbers:

| Type | Original | Masked |
| --- | --- | --- |
| Email | `user@example.com` | `u***@*******.com` |
| Phone | `13812345678` | `138****5678` |
| API Key | `sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx` | `sk-********...` (up to 8 stars, `...` when longer) |
| Card | `1234567890123456` | `1234****3456` |

Masking is currently applied in `memory.SaveExtractedMemories` to extracted memory content and its `context`; not every write to LTM is masked automatically.

## Secret Handling

- Secrets are plain string config fields (`llm_api_key`, `judge_api_key`, `tavily_api_key`, `llm_providers[].api_key`); there is no dedicated secret type.
- `GET /api/config` and `GET /api/config/llm/providers` return non-empty `api_key` values as `****`.
- Audit parameters pass through `redactSensitive`: values whose keys contain `apikey`, `token`, `secret`, `password`, `authorization`, `credential`, `auth`, `private`, `accesskey`, `sessionkey`, or `signingkey` are replaced, and the serialized parameters are truncated to 300 chars.
- The root task input is truncated to 5000 chars; `llm` text previews and `tool` result summaries are truncated to 500 chars.

## MCP Security

- Per-server connection state, last error, and reconnect count are exposed by `GET /api/mcp/status` and `GET /api/mcp/failures`.
- `POST /api/mcp/retry` and `POST /api/mcp/reload` provide manual reconnect/reload; there is no exponential-backoff automatic reconnect loop.
- `allowed_agents` restricts which agents may call MCP tools.
- Imported MCP tools register in `tools.Registry` and pass the same RBAC, schema, rate-limit, HITL, timeout, and audit path; risk level comes from config, defaulting to medium.

## Sub-agent Isolation

`subagent_run` provides role-based default tool sets:

| Role | Default tools |
| --- | --- |
| explorer | `grep_search`, `web_search`, `web_fetch`, `file_read`, `file_list` |
| executor | `shell_exec`, `file_read`, `file_list`, `file_write`, `grep_search` |

The caller may override the defaults with `allowed_tools`; once overridden, the role preset no longer narrows the set, so the caller must preserve least privilege. Sub-agent concurrency is capped at 4.

## Related Tests

`go/security/` covers: path traversal, file-tool escape, shell blacklist and native sandboxes, hook trust, MCP tools, memory, registry governance, and server helpers.