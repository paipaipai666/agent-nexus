package rag

import (
	"testing"
)

func chunkIDs(chunks []Chunk) []string {
	ids := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		ids = append(ids, chunk.ChunkID)
	}
	return ids
}

func TestReingestUnchangedContentIsIdempotent(t *testing.T) {
	service := newTestService(t)
	document, chunks, err := service.IngestText("default", "doc.md", "第一版内容", "md", map[string]any{"kind": "notes"})
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	secondDocument, secondChunks, err := service.IngestText("default", "doc.md", "第一版内容", "md", map[string]any{"kind": "notes"})
	if err != nil {
		t.Fatalf("second ingest: %v", err)
	}
	if document.DocumentID != secondDocument.DocumentID {
		t.Fatalf("document id changed: %s vs %s", document.DocumentID, secondDocument.DocumentID)
	}
	if len(chunks) != len(secondChunks) {
		t.Fatalf("chunk count changed: %d vs %d", len(chunks), len(secondChunks))
	}
	firstIDs := chunkIDs(chunks)
	secondIDs := chunkIDs(secondChunks)
	for index := range firstIDs {
		if firstIDs[index] != secondIDs[index] {
			t.Fatalf("chunk ids changed: %v vs %v", firstIDs, secondIDs)
		}
	}
	documents, err := service.Catalog.ListDocuments(document.KBID)
	if err != nil || len(documents) != 1 {
		t.Fatalf("documents after reingest: %#v %v", documents, err)
	}
	if count, err := service.Catalog.ChunkCount(document.KBID); err != nil || count != len(secondChunks) {
		t.Fatalf("chunk count: %d %v", count, err)
	}
	kb, _ := service.Catalog.GetKnowledgeBase("default")
	if kb == nil {
		t.Fatal("missing knowledge base")
	}
	if count, err := service.Catalog.VectorCount(kb.CollectionName); err != nil || count != len(secondChunks) {
		t.Fatalf("vector count: %d %v", count, err)
	}
}

func TestReingestChangedContentReplacesOldVersion(t *testing.T) {
	service := newTestService(t)
	firstDocument, _, err := service.IngestText("default", "doc.md", "第一版内容", "md", nil)
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	secondDocument, secondChunks, err := service.IngestText("default", "doc.md", "第二版内容", "md", nil)
	if err != nil {
		t.Fatalf("second ingest: %v", err)
	}
	if firstDocument.DocumentID == secondDocument.DocumentID {
		t.Fatal("document version should change")
	}
	documents, err := service.Catalog.ListDocuments(secondDocument.KBID)
	if err != nil || len(documents) != 1 {
		t.Fatalf("documents: %#v %v", documents, err)
	}
	if documents[0].Content != "第二版内容" {
		t.Fatalf("content: %s", documents[0].Content)
	}
	if count, err := service.Catalog.ChunkCount(secondDocument.KBID); err != nil || count != len(secondChunks) {
		t.Fatalf("chunk count: %d %v", count, err)
	}
	kb, _ := service.Catalog.GetKnowledgeBase("default")
	if count, err := service.Catalog.VectorCount(kb.CollectionName); err != nil || count != len(secondChunks) {
		t.Fatalf("vector count: %d %v", count, err)
	}
	chunks, err := service.Catalog.ChunksForSource("doc.md")
	if err != nil || len(chunks) != len(secondChunks) {
		t.Fatalf("source chunks: %#v %v", chunks, err)
	}
	for _, chunk := range chunks {
		if chunk.DocumentID != secondDocument.DocumentID {
			t.Fatalf("stale chunk remains: %#v", chunk)
		}
	}
}

func TestReingestConvergesMultipleSourceVersions(t *testing.T) {
	service := newTestService(t)
	document, _, err := service.IngestText("default", "doc.md", "第一版内容", "md", nil)
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	ghost := Document{
		DocumentID: "ghost_doc", KBID: document.KBID, SourceID: document.SourceID,
		SourceURI: "doc.md", DocumentVersion: "ghost_doc", Content: "幽灵版内容",
		Metadata: map[string]any{"format": "md"},
	}
	if err := service.Catalog.UpsertDocument(ghost); err != nil {
		t.Fatalf("upsert ghost: %v", err)
	}
	if _, _, err := service.IngestText("default", "doc.md", "第一版内容", "md", nil); err != nil {
		t.Fatalf("reingest: %v", err)
	}
	documents, err := service.Catalog.ListDocuments(document.KBID)
	if err != nil || len(documents) != 1 {
		t.Fatalf("documents must converge to one: %#v %v", documents, err)
	}
	if documents[0].DocumentID != document.DocumentID {
		t.Fatalf("unexpected surviving document: %#v", documents[0])
	}
}

func TestReingestRestoresMissingChunks(t *testing.T) {
	service := newTestService(t)
	document, chunks, err := service.IngestText("default", "doc.md", "内容", "md", nil)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if _, err := service.Catalog.DB.Exec("DELETE FROM document_chunks WHERE document_id = ?", document.DocumentID); err != nil {
		t.Fatalf("delete chunks: %v", err)
	}
	if _, _, err := service.IngestText("default", "doc.md", "内容", "md", nil); err != nil {
		t.Fatalf("reingest: %v", err)
	}
	if count, err := service.Catalog.ChunkCount(document.KBID); err != nil || count != len(chunks) {
		t.Fatalf("chunks restored: %d vs %d (%v)", count, len(chunks), err)
	}
}
