package store

const timelineSchema = `
CREATE TABLE IF NOT EXISTS session_events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id TEXT NOT NULL,
    run_id     TEXT NOT NULL,
    seq        INTEGER NOT NULL,
    ts         REAL NOT NULL,
    event_type TEXT NOT NULL,
    step_id    INTEGER NOT NULL DEFAULT 0,
    payload    TEXT NOT NULL DEFAULT '{}',
    UNIQUE (session_id, run_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_session_events_session ON session_events(session_id, id);

CREATE TABLE IF NOT EXISTS context_snapshots (
    session_id    TEXT NOT NULL,
    run_id        TEXT NOT NULL,
    step_id       INTEGER NOT NULL,
    ts            REAL NOT NULL,
    message_count INTEGER NOT NULL,
    char_count    INTEGER NOT NULL,
    messages      TEXT NOT NULL,
    PRIMARY KEY (session_id, run_id, step_id)
);
CREATE TABLE IF NOT EXISTS collaboration_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id TEXT NOT NULL,
    run_id TEXT NOT NULL,
    request_id TEXT NOT NULL,
    subagent_id TEXT NOT NULL,
    child_run_id TEXT NOT NULL,
    envelope TEXT NOT NULL,
    delivery TEXT NOT NULL DEFAULT 'queued',
    step_id INTEGER NOT NULL DEFAULT 0,
    question_state TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    revision INTEGER NOT NULL DEFAULT 1,
    ts REAL NOT NULL,
    UNIQUE(session_id, run_id, request_id)
);
CREATE INDEX IF NOT EXISTS idx_collaboration_session ON collaboration_messages(session_id, id);
`

const longTermSchema = `
CREATE TABLE IF NOT EXISTS long_term_memories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id TEXT NOT NULL,
    category TEXT DEFAULT 'general',
    content TEXT NOT NULL,
    importance REAL DEFAULT 0.5,
    metadata_json TEXT DEFAULT '{}',
    last_accessed_at TEXT,
    superseded_by INTEGER,
    created_at TEXT DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_ltm_session ON long_term_memories(session_id);
CREATE INDEX IF NOT EXISTS idx_ltm_category ON long_term_memories(category);

CREATE TABLE IF NOT EXISTS schema_versions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    version INTEGER NOT NULL,
    applied_at TEXT DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS pending_memories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    scope TEXT NOT NULL DEFAULT 'user',
    workspace_path TEXT DEFAULT '',
    kind TEXT DEFAULT '',
    category TEXT DEFAULT 'fact',
    content TEXT NOT NULL,
    context TEXT DEFAULT '',
    importance REAL DEFAULT 0.8,
    source TEXT DEFAULT 'curator',
    source_ids TEXT DEFAULT '[]',
    status TEXT DEFAULT 'pending',
    created_at TEXT DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_pending_status ON pending_memories(status);

CREATE TABLE IF NOT EXISTS active_preferences (
    workspace_path TEXT NOT NULL,
    pref_key TEXT NOT NULL,
    body TEXT NOT NULL,
    revision TEXT NOT NULL,
    source_id INTEGER,
    confirmed_at TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY(workspace_path, pref_key)
) WITHOUT ROWID;

CREATE TRIGGER IF NOT EXISTS forget_preference_source AFTER DELETE ON long_term_memories
BEGIN
    DELETE FROM active_preferences WHERE source_id = OLD.id;
    UPDATE pending_memories SET status='rejected' WHERE status='pending' AND source='preference' AND source_ids='[' || OLD.id || ']';
END;
`

const todoSchema = `
CREATE TABLE IF NOT EXISTS session_todos (
    id         INTEGER NOT NULL,
    session_id TEXT    NOT NULL,
    description TEXT   NOT NULL,
    status     TEXT    NOT NULL DEFAULT 'pending',
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    PRIMARY KEY (session_id, id)
);
`

const versionedSchema = `
CREATE TABLE IF NOT EXISTS conversation_checkpoints (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    parent_id TEXT,
    stm_snapshot TEXT NOT NULL DEFAULT '',
    question TEXT,
    answer TEXT,
    created_at TEXT DEFAULT (datetime('now')),
    message_count INTEGER
);

CREATE TABLE IF NOT EXISTS conversation_sessions (
    session_id TEXT PRIMARY KEY,
    workspace_path TEXT NOT NULL,
    profile TEXT,
    head_checkpoint_id TEXT,
    preview TEXT NOT NULL DEFAULT '',
    created_at TEXT DEFAULT (datetime('now')),
    updated_at TEXT DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS conversation_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id TEXT NOT NULL,
    role TEXT NOT NULL,
    content TEXT NOT NULL,
    ts REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS conversation_redo (
    session_id TEXT NOT NULL,
    position INTEGER NOT NULL,
    checkpoint_id TEXT NOT NULL,
    PRIMARY KEY (session_id, position)
);

CREATE INDEX IF NOT EXISTS idx_cp_session ON conversation_checkpoints(session_id, created_at);
CREATE INDEX IF NOT EXISTS idx_sessions_workspace ON conversation_sessions(workspace_path, updated_at);
CREATE INDEX IF NOT EXISTS idx_msg_session ON conversation_messages(session_id, id);
`
