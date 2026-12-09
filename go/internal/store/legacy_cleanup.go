package store

import (
	"os"
	"path/filepath"
)

var legacyRetrievalColumns = []string{"chroma_id", "embedding_synced"}

var legacyRetrievalFiles = []string{"rag_catalog.db", "rag_catalog.db-wal", "rag_catalog.db-shm"}

var legacyRetrievalDirs = []string{"chroma"}

func (s *MemoryStore) dropLegacyRetrievalSchema() error {
	if err := execScript(s.DB, "DROP INDEX IF EXISTS idx_ltm_chroma_id"); err != nil {
		return err
	}
	if err := execScript(s.DB, "DROP TABLE IF EXISTS memory_embeddings"); err != nil {
		return err
	}
	columns, err := tableColumns(s.DB, "long_term_memories")
	if err != nil {
		return err
	}
	for _, column := range legacyRetrievalColumns {
		if !columns[column] {
			continue
		}
		if err := execScript(s.DB, "ALTER TABLE long_term_memories DROP COLUMN "+column); err != nil {
			return err
		}
	}
	return nil
}

func RemoveLegacyRetrievalFiles(home string) error {
	if home == "" {
		return nil
	}
	for _, name := range legacyRetrievalFiles {
		if err := os.Remove(filepath.Join(home, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for _, name := range legacyRetrievalDirs {
		if err := os.RemoveAll(filepath.Join(home, name)); err != nil {
			return err
		}
	}
	return nil
}
