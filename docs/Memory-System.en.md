> **[中文](Memory-System.md) | [English](Memory-System.en.md)**

# 🧠 Memory System

## Dual-Layer Architecture

```
User interaction → MemoryManager (throughout Agent lifecycle)
    │
    ├── init_session(question)
    │     ├── Project memory → read .agentnexus/MEMORY.md and state.md
    │     ├── STM summary + question encode → SQLite LTM search (top-5, min_similarity=0.5)
    │     ├── Format → inject into system prompt {memory_context}
    │     └── Record write cursor
    │
    ├── append(role, content) — on each Agent message
    │     ├── Tool result > large_result_threshold → offload to disk, return short stub + preview
    │     └── Append to STM (drop oldest once max_messages is exceeded)
    │
    ├── refresh_ltm_context()
    │
    ├── conclude(question, answer, allow_memory)
    │     ├── Two-level pre-filter
    │     │     ├── Level 1: Rule filter (0ms) — fast pass for strong signals, fast reject for obvious noise
    │     │     └── Level 2: LLM gate (boundary cases, can be disabled)
    │     ├── LLM extraction → fact / preference / note
    │     ├── PII masking (internal/pii regexes: email, phone, API key, card number)
    │     ├── Semantic dedup (cosine ≥ 0.90 against an existing memory → skip)
    │     └── Save to LTM (SQLite + vector BLOB)
    │
    └── run_reflection() — periodic consolidation
          ├── Fetch recent note memories (≥ 5 required)
          ├── LLM distills higher-level patterns → write to pending_memories
          └── Only after manual approve do they enter LTM or project memory
```

Long-term memory uses SQLite. `LongTerm` reads and writes the `long_term_memories` table in `memory.db`; vectors are stored as little-endian `[]float32` BLOBs in `memory_embeddings`, and cosine similarity is computed in-process.

## Turn completion and background extraction

The agent confirms completion after the final answer passes stop checks and the round is persisted, then queues long-term memory extraction. `ConcludeAsync(question, answer, allowMemory)` returns an `*ExtractionFuture`; chat does not wait for it, while tests or batch callers can call `Wait()`. A single worker runs extraction serially per session in submission order. `Close()` cancels queued work and prevents late results from being saved. This optional work is held in process memory, so shutdown or a crash may discard pending extraction; the chat result is persisted separately.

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

**Recoverable tools**: `file_read`, `file_list`, `file_write`, `grep_search`, `shell_exec`, `web_search`, `web_fetch`, `kb_search`, `history_search`, `memory_search`. After compaction, recently read files can be restored under `post_compact_max_files` / `post_compact_token_per_file`.

## Read-Time Projection (projection.go)

Non-destructive read-time compression that selects a strategy based on token usage before each LLM call:

| Usage | Strategy | Operation |
|------|------|------|
| < 90% | None | No processing |
| 90%-95% | `ProjectMild` | Truncate assistant/tool messages >1000 chars (keep first 500 + last 500); protect latest 4 messages |
| ≥ 95% | `ProjectAggressive` | Clear recoverable tool results, truncate assistant messages, insert a `[上下文投影]` boundary marker |

**Importance Protection**: Messages with importance ≥ 0.7 are exempt from truncation.

## LTM Scoring & Eviction

**Search scoring**:
```
score = cosine_similarity × 0.55 + effective_importance × 0.25 + time_decay × 0.20

effective_importance = min(1.0, base_importance + 0.1 × min(2.0, log(1 + access_count)))
time_decay = 2^(-age_hours / half_life)
  - fact/preference: no decay, permanent
  - note: half_life = 48 hours
```

When no embedding model is available, `SearchText` falls back to character-bigram lexical retrieval; the scoring formula is unchanged.

**Write behavior**:
- Same content+category already exists: importance boosted by 0.05 (capped at 1.0), refreshes `last_accessed_at` (does NOT modify `created_at`)
- `MarkSuperseded()` is idempotent: `WHERE superseded_by IS NULL`, already-superseded memories are not overwritten
- Every search hit is touched: `last_accessed_at = now`, `access_count += 1`

**Eviction strategy** (exceeds `max_memories`):
1. `compactLowScoreLocked()` — merge low-score entries by category (importance 0.3-0.6; when >5 entries, older ones become one `[合并记忆]` row)
2. Delete by `(importance + 0.1 × min(2, log(1+access_count))) × 0.6 + decay × 0.4 ASC` (also delete `memory_embeddings`)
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

## Periodic Reflection (app/reflection.go)

`ReflectMemory(days, maxMemories)` distills higher-level patterns from recent note memories:

1. Fetches note memories from the last N days (default 7 days, up to 50), minimum 5 required
2. LLM identifies recurring patterns or preferences and returns `{"patterns": [...]}`
3. Each pattern is normalized to category (fact/preference) and kind (memo/decision/lesson); importance is clamped to 0.7-0.95
4. Rows are written to the `pending_memories` quarantine with `source_ids` pointing at the original notes; originals are **not** superseded automatically
5. Reflection proposals are normalized to user scope; after `nexus memory approve <id>` they are written to LTM and all source_ids are `MarkSuperseded`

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

`FormatContext()` injects the index and state at session start; project memory outranks global LTM.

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
