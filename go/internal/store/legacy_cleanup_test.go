package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenMemoryDropsLegacyRetrievalSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	initial, err := OpenMemory(path)
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	legacy := []string{
		"ALTER TABLE long_term_memories ADD COLUMN chroma_id TEXT",
		"CREATE INDEX idx_ltm_chroma_id ON long_term_memories(chroma_id)",
		"ALTER TABLE long_term_memories ADD COLUMN embedding_synced INTEGER DEFAULT 1",
		"CREATE TABLE memory_embeddings (memory_id INTEGER PRIMARY KEY, vector BLOB NOT NULL)",
		"DELETE FROM schema_versions WHERE version >= 3",
	}
	for _, statement := range legacy {
		if _, err := initial.DB.Exec(statement); err != nil {
			t.Fatalf("seed legacy schema %q: %v", statement, err)
		}
	}
	if err := initial.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := OpenMemory(path)
	if err != nil {
		t.Fatalf("reopen memory: %v", err)
	}
	defer reopened.Close()

	columns, err := tableColumns(reopened.DB, "long_term_memories")
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	for _, column := range legacyRetrievalColumns {
		if columns[column] {
			t.Errorf("column %s still present", column)
		}
	}
	var embeddings int
	if err := reopened.DB.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='memory_embeddings'").Scan(&embeddings); err != nil {
		t.Fatalf("table lookup: %v", err)
	}
	if embeddings != 0 {
		t.Error("memory_embeddings table still present")
	}
	var indexes int
	if err := reopened.DB.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_ltm_chroma_id'").Scan(&indexes); err != nil {
		t.Fatalf("index lookup: %v", err)
	}
	if indexes != 0 {
		t.Error("idx_ltm_chroma_id index still present")
	}
	version, err := maxSchemaVersion(reopened.DB)
	if err != nil {
		t.Fatalf("schema version: %v", err)
	}
	if version != 4 {
		t.Errorf("schema version = %d, want 4", version)
	}
}

func TestOpenMemoryDropsLegacySchemaIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	for attempt := range 2 {
		memory, err := OpenMemory(path)
		if err != nil {
			t.Fatalf("open attempt %d: %v", attempt, err)
		}
		if err := memory.Close(); err != nil {
			t.Fatalf("close attempt %d: %v", attempt, err)
		}
	}
}

func TestRemoveLegacyRetrievalFiles(t *testing.T) {
	home := t.TempDir()
	for _, name := range legacyRetrievalFiles {
		if err := os.WriteFile(filepath.Join(home, name), []byte("legacy"), 0o600); err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, legacyRetrievalDirs[0]), 0o755); err != nil {
		t.Fatalf("seed legacy dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, legacyRetrievalDirs[0], "segment.bin"), []byte("legacy"), 0o600); err != nil {
		t.Fatalf("seed legacy dir: %v", err)
	}
	keep := filepath.Join(home, "memory.db")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatalf("seed memory db: %v", err)
	}

	if err := RemoveLegacyRetrievalFiles(home); err != nil {
		t.Fatalf("remove legacy files: %v", err)
	}
	for _, name := range append(append([]string{}, legacyRetrievalFiles...), legacyRetrievalDirs[0]) {
		if _, err := os.Stat(filepath.Join(home, name)); err == nil {
			t.Errorf("%s still present", name)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("unrelated file removed: %v", err)
	}
	if err := RemoveLegacyRetrievalFiles(home); err != nil {
		t.Fatalf("second removal: %v", err)
	}
	if err := RemoveLegacyRetrievalFiles(""); err != nil {
		t.Fatalf("empty home: %v", err)
	}
}
