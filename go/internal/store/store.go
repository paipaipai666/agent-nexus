package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

type MemoryStore struct {
	DB *sql.DB
}

type CatalogStore struct {
	DB *sql.DB
}

func OpenMemory(path string) (*MemoryStore, error) {
	db, err := open(path, false)
	if err != nil {
		return nil, err
	}
	store := &MemoryStore{DB: db}
	if err := store.init(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func OpenCatalog(path string) (*CatalogStore, error) {
	db, err := open(path, true)
	if err != nil {
		return nil, err
	}
	store := &CatalogStore{DB: db}
	if err := store.init(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func open(path string, foreignKeys bool) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		db.Close()
		return nil, err
	}
	if foreignKeys {
		if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
			db.Close()
			return nil, err
		}
	}
	return db, nil
}

func (s *MemoryStore) init() error {
	if err := execScript(s.DB, timelineSchema); err != nil {
		return err
	}
	if err := execScript(s.DB, longTermSchema); err != nil {
		return err
	}
	if err := s.migrateLongTerm(); err != nil {
		return err
	}
	if err := execScript(s.DB, todoSchema); err != nil {
		return err
	}
	if err := execScript(s.DB, versionedSchema); err != nil {
		return err
	}
	return s.migrateVersioned()
}

func (s *MemoryStore) migrateLongTerm() error {
	version, err := maxSchemaVersion(s.DB)
	if err != nil {
		return err
	}
	if version < 1 {
		columns, err := tableColumns(s.DB, "long_term_memories")
		if err != nil {
			return err
		}
		if !columns["chroma_id"] {
			if err := execScript(s.DB, "ALTER TABLE long_term_memories ADD COLUMN chroma_id TEXT"); err != nil {
				return err
			}
			if err := execScript(s.DB, "CREATE INDEX IF NOT EXISTS idx_ltm_chroma_id ON long_term_memories(chroma_id)"); err != nil {
				return err
			}
		}
		if !columns["metadata_json"] {
			if err := execScript(s.DB, "ALTER TABLE long_term_memories ADD COLUMN metadata_json TEXT DEFAULT '{}'"); err != nil {
				return err
			}
		}
		if !columns["last_accessed_at"] {
			if err := execScript(s.DB, "ALTER TABLE long_term_memories ADD COLUMN last_accessed_at TEXT"); err != nil {
				return err
			}
		}
		if err := setSchemaVersion(s.DB, 1); err != nil {
			return err
		}
	}
	if version < 2 {
		columns, err := tableColumns(s.DB, "long_term_memories")
		if err != nil {
			return err
		}
		if !columns["access_count"] {
			if err := execScript(s.DB, "ALTER TABLE long_term_memories ADD COLUMN access_count INTEGER DEFAULT 0"); err != nil {
				return err
			}
		}
		if !columns["superseded_by"] {
			if err := execScript(s.DB, "ALTER TABLE long_term_memories ADD COLUMN superseded_by INTEGER"); err != nil {
				return err
			}
		}
		if err := setSchemaVersion(s.DB, 2); err != nil {
			return err
		}
	}
	if version < 3 {
		columns, err := tableColumns(s.DB, "long_term_memories")
		if err != nil {
			return err
		}
		if !columns["embedding_synced"] {
			if err := execScript(s.DB, "ALTER TABLE long_term_memories ADD COLUMN embedding_synced INTEGER DEFAULT 1"); err != nil {
				return err
			}
		}
		if err := setSchemaVersion(s.DB, 3); err != nil {
			return err
		}
	}
	return nil
}

func (s *MemoryStore) migrateVersioned() error {
	for _, statement := range []string{
		"ALTER TABLE conversation_sessions ADD COLUMN head_checkpoint_id TEXT",
		"ALTER TABLE conversation_checkpoints ADD COLUMN message_count INTEGER",
		"ALTER TABLE conversation_sessions ADD COLUMN preview TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE conversation_sessions ADD COLUMN total_input_tokens INTEGER DEFAULT 0",
		"ALTER TABLE conversation_sessions ADD COLUMN total_output_tokens INTEGER DEFAULT 0",
		"ALTER TABLE conversation_sessions ADD COLUMN step_count INTEGER DEFAULT 0",
	} {
		_, _ = s.DB.Exec(statement)
	}
	return nil
}

func (s *CatalogStore) init() error {
	if err := execScript(s.DB, catalogSchema); err != nil {
		return err
	}
	if err := s.migrateCatalog(); err != nil {
		return err
	}
	return execScript(s.DB, wikiSchema)
}

func (s *CatalogStore) migrateCatalog() error {
	version, err := maxSchemaVersion(s.DB)
	if err != nil {
		return err
	}
	if version < 1 {
		if err := s.migrateCatalogV1(); err != nil {
			return err
		}
		if err := setSchemaVersion(s.DB, 1); err != nil {
			return err
		}
	}
	if version < 2 {
		if err := s.migrateCatalogV2(); err != nil {
			return err
		}
		if err := setSchemaVersion(s.DB, 2); err != nil {
			return err
		}
	}
	return nil
}

func (s *CatalogStore) migrateCatalogV1() error {
	sourceColumns, err := tableColumns(s.DB, "source_documents")
	if err != nil {
		return err
	}
	for column, statement := range map[string]string{
		"raw_text":      "ALTER TABLE source_documents ADD COLUMN raw_text TEXT NOT NULL DEFAULT ''",
		"indexed_text":  "ALTER TABLE source_documents ADD COLUMN indexed_text TEXT NOT NULL DEFAULT ''",
		"sparse_text":   "ALTER TABLE source_documents ADD COLUMN sparse_text TEXT NOT NULL DEFAULT ''",
		"sections_json": "ALTER TABLE source_documents ADD COLUMN sections_json TEXT NOT NULL DEFAULT '[]'",
	} {
		if !sourceColumns[column] {
			if err := execScript(s.DB, statement); err != nil {
				return err
			}
		}
	}
	chunkColumns, err := tableColumns(s.DB, "document_chunks")
	if err != nil {
		return err
	}
	for column, statement := range map[string]string{
		"raw_text":      "ALTER TABLE document_chunks ADD COLUMN raw_text TEXT NOT NULL DEFAULT ''",
		"indexed_text":  "ALTER TABLE document_chunks ADD COLUMN indexed_text TEXT NOT NULL DEFAULT ''",
		"sparse_text":   "ALTER TABLE document_chunks ADD COLUMN sparse_text TEXT NOT NULL DEFAULT ''",
		"section_index": "ALTER TABLE document_chunks ADD COLUMN section_index INTEGER",
		"page_number":   "ALTER TABLE document_chunks ADD COLUMN page_number INTEGER",
	} {
		if !chunkColumns[column] {
			if err := execScript(s.DB, statement); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *CatalogStore) migrateCatalogV2() error {
	if err := execScript(s.DB, `
CREATE TABLE IF NOT EXISTS kb_deletion_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    namespace TEXT NOT NULL,
    document_id TEXT NOT NULL,
    chunk_ids_json TEXT NOT NULL DEFAULT '[]',
    status TEXT NOT NULL DEFAULT 'failed',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
)`); err != nil {
		return err
	}
	return execScript(s.DB, "CREATE INDEX IF NOT EXISTS idx_kb_deletion_log_status ON kb_deletion_log(status)")
}

func execScript(db *sql.DB, script string) error {
	for _, statement := range splitStatements(script) {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("exec %q: %w", firstLine(statement), err)
		}
	}
	return nil
}

func splitStatements(script string) []string {
	var statements []string
	var current strings.Builder
	inTrigger := false
	for _, line := range strings.Split(script, "\n") {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "CREATE TRIGGER") {
			inTrigger = true
		}
		current.WriteString(line)
		current.WriteString("\n")
		if inTrigger {
			if upper == "END;" {
				statements = append(statements, strings.TrimSpace(current.String()))
				current.Reset()
				inTrigger = false
			}
			continue
		}
		if strings.HasSuffix(trimmed, ";") {
			statement := strings.TrimSpace(current.String())
			if statement != "" && !strings.HasPrefix(strings.ToUpper(statement), "PRAGMA") {
				statements = append(statements, statement)
			}
			current.Reset()
		}
	}
	if remainder := strings.TrimSpace(current.String()); remainder != "" {
		statements = append(statements, remainder)
	}
	return statements
}

func firstLine(statement string) string {
	if index := strings.IndexByte(statement, '\n'); index >= 0 {
		return statement[:index]
	}
	return statement
}

func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

func maxSchemaVersion(db *sql.DB) (int, error) {
	var version sql.NullInt64
	if err := db.QueryRow("SELECT MAX(version) FROM schema_versions").Scan(&version); err != nil {
		return 0, err
	}
	if !version.Valid {
		return 0, nil
	}
	return int(version.Int64), nil
}

func setSchemaVersion(db *sql.DB, version int) error {
	_, err := db.Exec("INSERT INTO schema_versions (version) VALUES (?)", version)
	return err
}

func (s *MemoryStore) Close() error {
	return s.DB.Close()
}

func (s *CatalogStore) Close() error {
	return s.DB.Close()
}
