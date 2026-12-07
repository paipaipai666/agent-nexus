package rag

import (
	"path/filepath"
	"testing"

	"agentnexus/internal/store"
)

func TestKnowledgeBaseIngestAndSearch(t *testing.T) {
	dir := t.TempDir()
	catalogStore, err := store.OpenCatalog(filepath.Join(dir, "rag_catalog.db"))
	if err != nil {
		t.Fatalf("catalog store: %v", err)
	}
	defer catalogStore.Close()
	catalog, err := NewCatalog(catalogStore.DB)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	service := NewService(catalog, NewFallbackEmbedder(), "kb_", "default")
	document, chunks, err := service.IngestText("default", "notes.md",
		"Go 语言实现 RAG 检索。\n\nThe knowledge base stores chunks in SQLite.\n\n另一个无关的段落关于天气。", "md", nil)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if document.DocumentID == "" || len(chunks) == 0 {
		t.Fatalf("empty ingest %+v %d", document, len(chunks))
	}
	results, err := service.Search("default", "RAG 检索", 3, MetadataFilters{}, "section")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) == 0 {
		t.Fatalf("no results")
	}
	found := false
	for _, result := range results {
		if result.ID != "" && result.Text != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("invalid results %+v", results)
	}
	kb, err := catalog.GetKnowledgeBase("default")
	if err != nil || kb == nil {
		t.Fatalf("kb: %v", err)
	}
	count, err := catalog.ChunkCount(kb.KBID)
	if err != nil || count != len(chunks) {
		t.Fatalf("chunk count %d vs %d", count, len(chunks))
	}
	vectors, err := catalog.VectorCount(kb.CollectionName)
	if err != nil || vectors != len(chunks) {
		t.Fatalf("vector count %d vs %d", vectors, len(chunks))
	}
	documents, err := catalog.ListDocuments(kb.KBID)
	if err != nil || len(documents) != 1 {
		t.Fatalf("documents %v %v", documents, err)
	}
	if err := catalog.DeleteDocument(document.DocumentID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	count, _ = catalog.ChunkCount(kb.KBID)
	if count != 0 {
		t.Fatalf("chunks remain %d", count)
	}
}

func TestSearchLazilyIndexesLegacyChunks(t *testing.T) {
	service := newTestService(t)
	document, chunks, err := service.IngestText("default", "legacy.md", "hybrid retrieval fuses dense and sparse signals", "md", nil)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	ids := []string{}
	for _, chunk := range chunks {
		ids = append(ids, chunk.ChunkID)
	}
	kb, _ := service.Catalog.GetKnowledgeBase("default")
	if err := service.Catalog.DeleteVectors(kb.CollectionName, ids); err != nil {
		t.Fatalf("delete vectors: %v", err)
	}
	results, err := service.Search("default", "hybrid retrieval", 3, MetadataFilters{}, "section")
	if err != nil || len(results) == 0 {
		t.Fatalf("search: %v %v", results, err)
	}
	if results[0].ID == "" || document.DocumentID == "" {
		t.Fatal("missing ids")
	}
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	catalogStore, err := store.OpenCatalog(filepath.Join(dir, "rag_catalog.db"))
	if err != nil {
		t.Fatalf("catalog store: %v", err)
	}
	t.Cleanup(func() { catalogStore.Close() })
	catalog, err := NewCatalog(catalogStore.DB)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	return NewService(catalog, NewFallbackEmbedder(), "kb_", "default")
}
