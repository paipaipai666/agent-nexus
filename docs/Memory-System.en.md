> **[中文](Memory-System.md) | [English](Memory-System.en.md)**

# 🧠 Memory System

## Preferences across sessions

Open the preferences tab on the desktop memory page or use the CLI from the workspace root. Personal preferences apply across workspaces using the same data directory. A private workspace preference overrides a personal preference with the same key. Explicit instructions for the current turn take priority. Use the latest revision in the third column of `list` when editing or revoking a preference.

```bash
nexus memory preferences set user reply.language "Reply in English by default"
nexus memory preferences set workspace reply.language "Use French for this project"
nexus memory preferences list
nexus memory preferences set workspace reply.language "Use Spanish for this project" REVISION
nexus memory preferences remove workspace reply.language NEW_REVISION
```

- Old notes, extracted memories and compaction records stay in SQLite. Only manual settings and confirmed proposals become active preferences.
- `memory_save` can propose a preference using `category=preference`, `scope=user` or `scope=workspace`, and a stable `key`. Review the scope, content and previous value before approval. Approved shared project entries go into `.agentnexus/` files that may be committed. Local work logs are written separately.
- Each scope holds six single-line preferences of up to 128 UTF-8 bytes each. Keys start with a lowercase letter and accept lowercase letters, digits, dots, underscores and hyphens, up to 40 characters.
- Selected preferences go to the configured model with normal requests. Keep secrets out of memory. The timeline replaces the private message with a length marker. User messages, tool results and model responses may still contain the same text.

Use `/memory read off` or `/memory write off` to pause automatic reading or writing in the current live session. Use `on` to resume. These controls leave manual management and conversation storage available. Revocation takes effect next turn. Deleting a source note revokes the associated preference. `nexus memory clear` clears records, preferences and proposals across all workspaces while preserving conversations and project files.

## Turn preparation

The main agent queries `active_preferences` once per turn with a 20 ms context deadline. It also reads up to 32 KiB from the end of `MEMORY.md` and 8 KiB from the start of `state.md`. The combined budget is 4 KiB and 1,024 estimated tokens. The agent skips entries that do not fit, continues with available sources, and reuses the result across tool steps. Reading memory requires no extra model call. Subagents do not automatically inherit private preferences.

`history_search` checks the first 2,000 characters of each of the latest 100 visible messages in the current session. It excludes undone messages and other workspaces.

## Turn completion and background extraction

The agent queues long-term memory extraction after generating the final answer. The runtime persists the conversation separately. `ConcludeAsync(question, answer, allowMemory)` returns an `*ExtractionFuture`; chat does not wait for it, while tests or batch callers can call `Wait()`. A single worker runs extraction serially per session in submission order. `Close()` cancels queued work and prevents late results from being saved. This optional work is held in process memory, so shutdown or a crash may discard pending extraction; the chat result is persisted separately.

## STM Compression Pyramid

`MaybeCompact()` triggers bottom-up:

| Layer | Trigger Condition | Operation |
|----|----------|------|
| 1 Circuit Breaker | 3 consecutive compression failures | Skip compression with backoff (30s to 120s); half-open probe recovery |
| 2 Snip | More than 14 STM entries | Keep latest 10 |
| 3 Time Micro-Compact | > `time_microcompact_interval` (default 300s) since last API call | Clear recoverable tool results |
| 3b Message Micro-Compact | Immediately before LLM segment summary | Clear old recoverable tool results (keep latest 5) |
| 4 Read-Time Projection | Token usage ≥ 90% ctx | See "Read-Time Projection" below |
| 5 Segment Index | Token count reaches compaction threshold | Write transcript → drain high-importance messages to LTM → replace old messages with LLM segment summaries |

**Circuit Breaker State Machine**: `closed -> open (backoff) -> half-open (probe) -> closed/open`

**LTM Drain**: Before segment summarization, non-tool messages with importance ≥ 0.7 and at least 20 characters are saved to LTM (truncated to 2000 chars) so critical information survives compaction.

**Recoverable tools**: `file_read`, `file_list`, `file_write`, `grep_search`, `shell_exec`, `web_search`, `web_fetch`, `history_search`. After compaction, recently read files can be restored under `post_compact_max_files` / `post_compact_token_per_file`.

## Read-Time Projection (projection.go)

Non-destructive read-time compression that selects a strategy based on token usage before each LLM call:

| Usage | Strategy | Operation |
|------|------|------|
| < 90% | None | No processing |
| 90%-95% | `ProjectMild` | Truncate assistant/tool messages >1000 chars (keep first 500 + last 500); protect latest 4 messages |
| ≥ 95% | `ProjectAggressive` | Clear recoverable tool results, truncate assistant messages, insert a `[上下文投影]` boundary marker |

**Importance Protection**: Messages with importance ≥ 0.7 are exempt from truncation.

## LTM Writes & Eviction

**Write behavior**:
- For identical content and category in the same session, importance boosted by 0.05 (capped at 1.0), refreshes `last_accessed_at` (does NOT modify `created_at`)
- `MarkSuperseded()` is idempotent: `WHERE superseded_by IS NULL`, already-superseded memories are not overwritten

**Eviction strategy** (exceeds `max_memories`):
1. `compactLowScoreLocked()` — merge low-score entries within the same session and category, excluding preferences (importance 0.3-0.6; when >5 entries, older ones become one `[合并记忆]` row)
2. Delete by `(importance + 0.1 × min(2, log(1+access_count))) × 0.6 + decay × 0.4 ASC`
3. Clean TTL-expired entries (note default 90 days; fact/preference never expire)

**Importance categories** (3-category system):

| Category | Default Weight | Description |
|------|------|------|
| `fact` | 0.85 | Facts: entity facts + conclusions (permanent, high importance) |
| `preference` | 0.9 | Preferences: user preferences + tool preferences (permanent, high importance) |
| `note` | 0.7 | Notes: task progress + error patterns + conversation context (temporary, medium importance) |

> **Migration mapping**: `entity_fact`/`conclusion` -> `fact`, `user_preference`/`tool_preference` -> `preference`, `task_progress`/`error_pattern`/`conversation` -> `note`

The `memory_save` tool accepts an explicit importance (0.0-1.0); automatic extraction uses category defaults.

## Conversation Version Control

`store.VersionManager` (`go/internal/store/version.go`) implements a linear checkpoint system:

- `Commit()` / `CommitWithWatermark()` at the end of each user turn records question/answer/message count
- SQLite 3 tables: `conversation_checkpoints` (linear chain), `conversation_sessions` (workspace session + head pointer), `conversation_messages` (message journal)
- Workspace session management: `NewVersionManager(store, sessionID, workspace, profile)` associates sessions with workspaces
- Message journal: `AppendMessage(role, content)` records full conversation history
- Supports undo/redo (`conversation_redo` is cleared on a new commit)

## Large Result Offloading (manager.go)

When a tool result exceeds `large_result_threshold` (default 10240 bytes), the full content is written under `<data-root>/offload/` and a short stub is returned:

```text
[工具结果已缓存] 文件: /path/to/offload/{session_id}_{timestamp}.txt
预览(前500字符): {preview}
```

- Auto-cleanup: stale offload files older than 24 hours are deleted on each offload
- Triggered by `MemoryManager.Append()` before appending to STM; disable with `offload_enabled=false`

## Manual reflection (app/reflection.go)

`nexus memory reflect` considers recent notes from the current workspace. The default is seven days and up to 50 notes, with a hard cap of 200. It calls the model when at least five notes are available. Each proposal must cite notes supplied to the model. Approval checks those references again and writes a shared project entry while preserving the source notes.

## Project Memory (project.go)

The workspace `.agentnexus/` directory stores long-lived project knowledge:

| File | Purpose |
|------|------|
| `MEMORY.md` | Index (one entry per line, capped at 200 lines) |
| `memo.md` | Non-obvious commands, conventions, landmines |
| `decisions.md` | Decisions + rationale + rejected alternatives |
| `lessons.md` | Pitfalls with #tags |
| `state.md` | Current state |
| `worklog/` | Dated work logs, rotated automatically |
| `archive/` | Archive |

`nexus memory project` shows the current workspace index and state.

## Monitoring and Operations

`StatsDetailed()` reports `total`, `by_category`, `never_accessed`, `never_accessed_rate`, `superseded`, and `pending`. CLI:

```bash
nexus memory list
nexus memory stats
nexus memory pending
nexus memory approve <id>
nexus memory reject <id>
nexus memory reflect --days 7 --max-memories 50
nexus eval memory
```

`nexus eval memory` prints the same `StatsDetailed()` metrics.
