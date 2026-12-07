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
    chroma_id TEXT,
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

const catalogSchema = `
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS knowledge_bases (
    kb_id TEXT PRIMARY KEY,
    namespace TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    collection_name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    metadata_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_knowledge_bases_collection_name ON knowledge_bases(collection_name);

CREATE TABLE IF NOT EXISTS source_documents (
    document_id TEXT PRIMARY KEY,
    kb_id TEXT NOT NULL,
    source_id TEXT NOT NULL,
    source_uri TEXT NOT NULL,
    document_version TEXT NOT NULL,
    content TEXT NOT NULL,
    raw_text TEXT NOT NULL DEFAULT '',
    indexed_text TEXT NOT NULL DEFAULT '',
    sparse_text TEXT NOT NULL DEFAULT '',
    sections_json TEXT NOT NULL DEFAULT '[]',
    metadata_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (kb_id) REFERENCES knowledge_bases(kb_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_source_documents_kb_id ON source_documents(kb_id);
CREATE INDEX IF NOT EXISTS idx_source_documents_source_id ON source_documents(source_id);
CREATE INDEX IF NOT EXISTS idx_source_documents_document_version ON source_documents(document_version);

CREATE TABLE IF NOT EXISTS document_chunks (
    chunk_id TEXT PRIMARY KEY,
    kb_id TEXT NOT NULL,
    document_id TEXT NOT NULL,
    document_version TEXT NOT NULL,
    chunk_index INTEGER NOT NULL,
    text TEXT NOT NULL,
    raw_text TEXT NOT NULL DEFAULT '',
    indexed_text TEXT NOT NULL DEFAULT '',
    sparse_text TEXT NOT NULL DEFAULT '',
    section_index INTEGER,
    page_number INTEGER,
    metadata_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (kb_id) REFERENCES knowledge_bases(kb_id) ON DELETE CASCADE,
    FOREIGN KEY (document_id) REFERENCES source_documents(document_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_document_chunks_document_id ON document_chunks(document_id);
CREATE INDEX IF NOT EXISTS idx_document_chunks_kb_id ON document_chunks(kb_id);
CREATE INDEX IF NOT EXISTS idx_document_chunks_document_version ON document_chunks(document_version);

CREATE TABLE IF NOT EXISTS kb_content_revisions (
    kb_id TEXT PRIMARY KEY,
    revision INTEGER NOT NULL DEFAULT 0
);
CREATE TRIGGER IF NOT EXISTS kb_chunks_insert_revision AFTER INSERT ON document_chunks BEGIN
    INSERT INTO kb_content_revisions (kb_id, revision) VALUES (NEW.kb_id, 1)
    ON CONFLICT(kb_id) DO UPDATE SET revision = revision + 1;
END;
CREATE TRIGGER IF NOT EXISTS kb_chunks_delete_revision AFTER DELETE ON document_chunks BEGIN
    INSERT INTO kb_content_revisions (kb_id, revision) VALUES (OLD.kb_id, 1)
    ON CONFLICT(kb_id) DO UPDATE SET revision = revision + 1;
END;
CREATE TRIGGER IF NOT EXISTS kb_chunks_update_revision AFTER UPDATE ON document_chunks BEGIN
    INSERT INTO kb_content_revisions (kb_id, revision) VALUES (OLD.kb_id, 1)
    ON CONFLICT(kb_id) DO UPDATE SET revision = revision + 1;
    INSERT INTO kb_content_revisions (kb_id, revision)
    SELECT NEW.kb_id, 1 WHERE NEW.kb_id != OLD.kb_id
    ON CONFLICT(kb_id) DO UPDATE SET revision = revision + 1;
END;

CREATE TABLE IF NOT EXISTS ingestion_runs (
    run_id TEXT PRIMARY KEY,
    kb_id TEXT NOT NULL,
    source_uri TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    error_message TEXT NOT NULL DEFAULT '',
    documents_seen INTEGER NOT NULL DEFAULT 0,
    chunks_written INTEGER NOT NULL DEFAULT 0,
    metadata_json TEXT NOT NULL DEFAULT '{}',
    started_at TEXT NOT NULL,
    finished_at TEXT,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (kb_id) REFERENCES knowledge_bases(kb_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_ingestion_runs_kb_id ON ingestion_runs(kb_id);
CREATE INDEX IF NOT EXISTS idx_ingestion_runs_status ON ingestion_runs(status);

CREATE TABLE IF NOT EXISTS kb_deletion_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    namespace TEXT NOT NULL,
    document_id TEXT NOT NULL,
    chunk_ids_json TEXT NOT NULL DEFAULT '[]',
    status TEXT NOT NULL DEFAULT 'failed',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_kb_deletion_log_status ON kb_deletion_log(status);

CREATE TABLE IF NOT EXISTS schema_versions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    version INTEGER NOT NULL,
    applied_at TEXT DEFAULT (datetime('now'))
);
`

const wikiSchema = `
CREATE TABLE IF NOT EXISTS wiki_pages (
    page_id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    page_type TEXT NOT NULL DEFAULT 'concept',
    content TEXT NOT NULL DEFAULT '',
    confidence TEXT NOT NULL DEFAULT 'high',
    flags_json TEXT NOT NULL DEFAULT '[]',
    source_namespace TEXT NOT NULL DEFAULT '',
    metadata_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wiki_pages_source_namespace ON wiki_pages(source_namespace);
CREATE INDEX IF NOT EXISTS idx_wiki_pages_confidence ON wiki_pages(confidence);

CREATE TABLE IF NOT EXISTS wiki_statements (
    statement_id TEXT PRIMARY KEY,
    page_id TEXT NOT NULL,
    text TEXT NOT NULL,
    synthesis_level TEXT NOT NULL DEFAULT 'synthesis',
    source_chunk_ids_json TEXT NOT NULL DEFAULT '[]',
    canonical_term TEXT,
    verified_synthesis_level TEXT,
    metadata_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (page_id) REFERENCES wiki_pages(page_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_wiki_statements_page_id ON wiki_statements(page_id);
CREATE INDEX IF NOT EXISTS idx_wiki_statements_canonical_term ON wiki_statements(canonical_term);

CREATE TABLE IF NOT EXISTS wiki_canonical_definitions (
    page_id TEXT NOT NULL,
    term TEXT NOT NULL,
    definitions_json TEXT NOT NULL DEFAULT '[]',
    consensus TEXT,
    divergence REAL NOT NULL DEFAULT 0.0,
    last_recalculated TEXT NOT NULL,
    PRIMARY KEY (page_id, term),
    FOREIGN KEY (page_id) REFERENCES wiki_pages(page_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS wiki_dependency_graph (
    source_page_id TEXT NOT NULL,
    dependent_page_id TEXT NOT NULL,
    relation_type TEXT NOT NULL DEFAULT 'references',
    created_at TEXT NOT NULL,
    PRIMARY KEY (source_page_id, dependent_page_id)
);
CREATE INDEX IF NOT EXISTS idx_wiki_dep_source ON wiki_dependency_graph(source_page_id);
CREATE INDEX IF NOT EXISTS idx_wiki_dep_dependent ON wiki_dependency_graph(dependent_page_id);

CREATE TABLE IF NOT EXISTS wiki_review_queue (
    item_id TEXT PRIMARY KEY,
    priority INTEGER NOT NULL DEFAULT 3,
    page_id TEXT NOT NULL,
    statement_id TEXT,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    deadline TEXT NOT NULL,
    resolved_at TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wiki_review_status ON wiki_review_queue(status);
CREATE INDEX IF NOT EXISTS idx_wiki_review_priority ON wiki_review_queue(priority);

CREATE TABLE IF NOT EXISTS wiki_dependency_graph (
    source_page_id TEXT NOT NULL,
    dependent_page_id TEXT NOT NULL,
    relation_type TEXT NOT NULL DEFAULT 'references',
    created_at TEXT NOT NULL,
    PRIMARY KEY (source_page_id, dependent_page_id)
);
CREATE INDEX IF NOT EXISTS idx_wiki_dep_source ON wiki_dependency_graph(source_page_id);
CREATE INDEX IF NOT EXISTS idx_wiki_dep_dependent ON wiki_dependency_graph(dependent_page_id);

CREATE TABLE IF NOT EXISTS wiki_calibration (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    thresholds_json TEXT NOT NULL,
    confusion_matrix_json TEXT NOT NULL DEFAULT '{}',
    sample_size INTEGER NOT NULL DEFAULT 0,
    calibrated_at TEXT NOT NULL
);
`
