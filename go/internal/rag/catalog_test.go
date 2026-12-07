package rag

import (
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/store"
)

func newCatalogFixture(t *testing.T) *Catalog {
	t.Helper()
	catalogStore, err := store.OpenCatalog(filepath.Join(t.TempDir(), "kb.db"))
	if err != nil {
		t.Fatalf("open catalog: %v", err)
	}
	t.Cleanup(func() { catalogStore.Close() })
	catalog, err := NewCatalog(catalogStore.DB)
	if err != nil {
		t.Fatalf("new catalog: %v", err)
	}
	return catalog
}

func seedDocument(t *testing.T, catalog *Catalog, kbID, documentID, sourceURI string, chunkTexts []string) []Chunk {
	t.Helper()
	sourceID := makeSourceID(sourceURI)
	content := strings.Join(chunkTexts, "\n\n")
	document := Document{
		DocumentID: documentID, KBID: kbID, SourceID: sourceID, SourceURI: sourceURI,
		DocumentVersion: documentID, Content: content, RawText: content,
		IndexedText: content, SparseText: content, Sections: []any{},
		Metadata: map[string]any{"format": "markdown"},
	}
	if err := catalog.UpsertDocument(document); err != nil {
		t.Fatalf("upsert document: %v", err)
	}
	chunks := make([]Chunk, 0, len(chunkTexts))
	for index, text := range chunkTexts {
		chunks = append(chunks, Chunk{
			ChunkID: makeChunkID(documentID, index, text, nil), KBID: kbID,
			DocumentID: documentID, DocumentVersion: documentID, ChunkIndex: index,
			Text: text, RawText: text, IndexedText: text, SparseText: text,
			Metadata: map[string]any{"source_uri": sourceURI},
		})
	}
	if err := catalog.UpsertChunks(chunks); err != nil {
		t.Fatalf("upsert chunks: %v", err)
	}
	return chunks
}

func TestCatalogSchemaInitializationIsIdempotent(t *testing.T) {
	catalog := newCatalogFixture(t)
	if _, err := NewCatalog(catalog.DB); err != nil {
		t.Fatalf("second NewCatalog: %v", err)
	}
	rows, err := catalog.DB.Query("SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		t.Fatalf("query tables: %v", err)
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table: %v", err)
		}
		tables[name] = true
	}
	for _, want := range []string{"knowledge_bases", "source_documents", "document_chunks", "ingestion_runs"} {
		if !tables[want] {
			t.Fatalf("missing table %s in %#v", want, tables)
		}
	}
}

func TestKnowledgeBaseCRUD(t *testing.T) {
	catalog := newCatalogFixture(t)
	alpha, err := catalog.EnsureKnowledgeBase("alpha", "kb_", "default")
	if err != nil {
		t.Fatalf("ensure knowledge base: %v", err)
	}
	if alpha.KBID != "kb_alpha" || alpha.CollectionName != "kb_alpha" || alpha.Namespace != "alpha" {
		t.Fatalf("unexpected record: %#v", alpha)
	}
	again, err := catalog.EnsureKnowledgeBase("alpha", "kb_", "default")
	if err != nil || again.KBID != alpha.KBID {
		t.Fatalf("ensure not idempotent: %#v %v", again, err)
	}
	for _, namespace := range []string{"zebra", "middle"} {
		if _, err := catalog.EnsureKnowledgeBase(namespace, "kb_", "default"); err != nil {
			t.Fatalf("ensure %s: %v", namespace, err)
		}
	}
	fetched, err := catalog.GetKnowledgeBase("alpha")
	if err != nil || fetched == nil || fetched.KBID != "kb_alpha" {
		t.Fatalf("get knowledge base: %#v %v", fetched, err)
	}
	bases, err := catalog.ListKnowledgeBases()
	if err != nil {
		t.Fatalf("list knowledge bases: %v", err)
	}
	namespaces := []string{}
	for _, base := range bases {
		namespaces = append(namespaces, base.Namespace)
	}
	if strings.Join(namespaces, ",") != "alpha,middle,zebra" {
		t.Fatalf("namespace order: %v", namespaces)
	}
	if missing, err := catalog.GetKnowledgeBase("missing"); err != nil || missing != nil {
		t.Fatalf("missing knowledge base: %#v %v", missing, err)
	}
}

func TestDocumentRoundTrip(t *testing.T) {
	catalog := newCatalogFixture(t)
	if _, err := catalog.EnsureKnowledgeBase("support", "kb_", "default"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	sourceID := makeSourceID("docs/test.md")
	version := makeDocumentVersion(sourceID, "hello world", nil)
	document := Document{
		DocumentID: version, KBID: "kb_support", SourceID: sourceID, SourceURI: "docs/test.md",
		DocumentVersion: version, Content: "hello world", RawText: "hello world",
		IndexedText: "hello world", SparseText: "hello world",
		Sections: []any{map[string]any{"section_id": "sec_0", "raw_text": "hello world"}},
		Metadata: map[string]any{"type": "markdown"},
	}
	if err := catalog.UpsertDocument(document); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	documents, err := catalog.ListDocuments("kb_support")
	if err != nil || len(documents) != 1 {
		t.Fatalf("list documents: %#v %v", documents, err)
	}
	fetched := documents[0]
	if fetched.Content != "hello world" || fetched.Metadata["type"] != "markdown" {
		t.Fatalf("document round trip: %#v", fetched)
	}
	if len(fetched.Sections) != 1 {
		t.Fatalf("sections: %#v", fetched.Sections)
	}
	section, _ := fetched.Sections[0].(map[string]any)
	if section["section_id"] != "sec_0" {
		t.Fatalf("section payload: %#v", fetched.Sections[0])
	}
	if all, err := catalog.ListDocuments(""); err != nil || len(all) != 1 {
		t.Fatalf("list all documents: %#v %v", all, err)
	}
}

func TestListDocumentsFiltersByKnowledgeBase(t *testing.T) {
	catalog := newCatalogFixture(t)
	for _, namespace := range []string{"kb_a", "kb_b"} {
		if _, err := catalog.EnsureKnowledgeBase(namespace, "kb_", "default"); err != nil {
			t.Fatalf("ensure %s: %v", namespace, err)
		}
	}
	if err := catalog.UpsertDocument(Document{
		DocumentID: "doc_a", KBID: "kb_kb_a", SourceID: "src_a", SourceURI: "a.md",
		DocumentVersion: "v1", Content: "alpha",
	}); err != nil {
		t.Fatalf("upsert a: %v", err)
	}
	if err := catalog.UpsertDocument(Document{
		DocumentID: "doc_b", KBID: "kb_kb_b", SourceID: "src_b", SourceURI: "b.md",
		DocumentVersion: "v1", Content: "beta",
	}); err != nil {
		t.Fatalf("upsert b: %v", err)
	}
	onlyA, err := catalog.ListDocuments("kb_kb_a")
	if err != nil || len(onlyA) != 1 || onlyA[0].DocumentID != "doc_a" {
		t.Fatalf("filtered documents: %#v %v", onlyA, err)
	}
	all, err := catalog.ListDocuments("")
	if err != nil || len(all) != 2 {
		t.Fatalf("all documents: %#v %v", all, err)
	}
}

func TestChunkRoundTrip(t *testing.T) {
	catalog := newCatalogFixture(t)
	if _, err := catalog.EnsureKnowledgeBase("chunk", "kb_", "default"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	chunks := seedDocument(t, catalog, "kb_chunk", "doc_chunk", "docs/chunks.md", []string{"text_0", "text_1", "text_2"})
	section := 1
	page := 3
	chunks[1].SectionIndex = &section
	chunks[1].PageNumber = &page
	chunks[1].Metadata["block_type"] = "paragraph"
	chunks[1].Metadata["heading_depth"] = 2
	if _, err := catalog.DB.Exec("DELETE FROM document_chunks WHERE document_id = ?", "doc_chunk"); err != nil {
		t.Fatalf("reset chunks: %v", err)
	}
	if err := catalog.UpsertChunks(chunks); err != nil {
		t.Fatalf("insert chunks: %v", err)
	}
	listed, err := catalog.ListChunks("kb_chunk")
	if err != nil || len(listed) != 3 {
		t.Fatalf("list chunks: %#v %v", listed, err)
	}
	if listed[0].Text != "text_0" || listed[1].Text != "text_1" || listed[2].Text != "text_2" {
		t.Fatalf("chunk order: %#v", listed)
	}
	updated := listed[1]
	if updated.SectionIndex == nil || *updated.SectionIndex != 1 {
		t.Fatalf("section index: %v", updated.SectionIndex)
	}
	if updated.PageNumber == nil || *updated.PageNumber != 3 {
		t.Fatalf("page number: %v", updated.PageNumber)
	}
	if updated.Metadata["block_type"] != "paragraph" {
		t.Fatalf("metadata round trip: %#v", updated.Metadata)
	}
	if depth, ok := updated.Metadata["heading_depth"].(float64); !ok || depth != 2 {
		t.Fatalf("numeric metadata: %#v", updated.Metadata["heading_depth"])
	}
	ids, err := catalog.ChunkIDsForDocument("doc_chunk")
	if err != nil || len(ids) != 3 {
		t.Fatalf("chunk ids: %#v %v", ids, err)
	}
}

func TestDocumentChunkCounts(t *testing.T) {
	catalog := newCatalogFixture(t)
	if _, err := catalog.EnsureKnowledgeBase("counts", "kb_", "default"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	seedDocument(t, catalog, "kb_counts", "doc_a", "a.md", []string{"a0", "a1"})
	seedDocument(t, catalog, "kb_counts", "doc_b", "b.md", []string{"b0"})
	counts, err := catalog.DocumentChunkCounts("kb_counts")
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if counts["doc_a"] != 2 || counts["doc_b"] != 1 {
		t.Fatalf("unexpected counts: %#v", counts)
	}
}

func TestChunksForSource(t *testing.T) {
	catalog := newCatalogFixture(t)
	if _, err := catalog.EnsureKnowledgeBase("source", "kb_", "default"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	seedDocument(t, catalog, "kb_source", "doc_a", "docs/multi.md", []string{"a0", "a1"})
	seedDocument(t, catalog, "kb_source", "doc_b", "docs/multi.md", []string{"b0", "b1"})
	chunks, err := catalog.ChunksForSource("docs/multi.md")
	if err != nil || len(chunks) != 4 {
		t.Fatalf("chunks for source: %#v %v", chunks, err)
	}
	for index, want := range []string{"a0", "a1", "b0", "b1"} {
		if chunks[index].Text != want {
			t.Fatalf("chunk %d: got %s want %s", index, chunks[index].Text, want)
		}
	}
}

func TestDeleteDocumentCascadesChunksAndVectors(t *testing.T) {
	catalog := newCatalogFixture(t)
	if _, err := catalog.EnsureKnowledgeBase("cascade", "kb_", "default"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	chunks := seedDocument(t, catalog, "kb_cascade", "doc_cascade", "cascade.md", []string{"c0", "c1", "c2"})
	for _, chunk := range chunks {
		if err := catalog.UpsertVector("kb_cascade", chunk.ChunkID, []float32{1, 0}, chunk.Text, nil); err != nil {
			t.Fatalf("upsert vector: %v", err)
		}
	}
	if count, err := catalog.ChunkCount("kb_cascade"); err != nil || count != 3 {
		t.Fatalf("chunk count before delete: %d %v", count, err)
	}
	if err := catalog.DeleteDocument("doc_cascade"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	documents, _ := catalog.ListDocuments("kb_cascade")
	if len(documents) != 0 {
		t.Fatalf("document remains: %#v", documents)
	}
	if count, _ := catalog.ChunkCount("kb_cascade"); count != 0 {
		t.Fatalf("chunks remain: %d", count)
	}
	if count, _ := catalog.VectorCount("kb_cascade"); count != 0 {
		t.Fatalf("vectors remain: %d", count)
	}
}

func TestDeleteMissingDocumentIsNoop(t *testing.T) {
	catalog := newCatalogFixture(t)
	if err := catalog.DeleteDocument("ghost_doc"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	ids, err := catalog.ChunkIDsForDocument("ghost_doc")
	if err != nil || len(ids) != 0 {
		t.Fatalf("unexpected chunk ids: %#v %v", ids, err)
	}
}

func TestIngestionRunLifecycle(t *testing.T) {
	catalog := newCatalogFixture(t)
	run, err := catalog.StartIngestionRun("run", "docs/run.md")
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	if run.Status != "processing" || run.RunID == "" {
		t.Fatalf("unexpected run: %#v", run)
	}
	if err := catalog.FinishIngestionRun(run.RunID, "completed", "", 1, 5, nil); err != nil {
		t.Fatalf("finish run: %v", err)
	}
	fetched, err := catalog.GetIngestionRun(run.RunID)
	if err != nil || fetched == nil {
		t.Fatalf("get run: %#v %v", fetched, err)
	}
	if fetched.Status != "completed" || fetched.DocumentsSeen != 1 || fetched.ChunksWritten != 5 {
		t.Fatalf("run fields: %#v", fetched)
	}
	if fetched.FinishedAt == nil {
		t.Fatal("finished_at not set")
	}
	runs, err := catalog.ListIngestionRuns(run.KBID, 10)
	if err != nil || len(runs) != 1 || runs[0].RunID != run.RunID {
		t.Fatalf("list runs: %#v %v", runs, err)
	}
	if missing, err := catalog.GetIngestionRun("missing"); err != nil || missing != nil {
		t.Fatalf("missing run: %#v %v", missing, err)
	}
}

func TestDeletionLogLifecycle(t *testing.T) {
	catalog := newCatalogFixture(t)
	logID, err := catalog.LogDeletion("default", "doc1", []string{"doc1_ch0", "doc1_ch1"}, "failed", "db locked")
	if err != nil || logID == 0 {
		t.Fatalf("log deletion: %d %v", logID, err)
	}
	failed, err := catalog.ListDeletionLogs("failed")
	if err != nil || len(failed) != 1 {
		t.Fatalf("failed logs: %#v %v", failed, err)
	}
	entry := failed[0]
	if entry["document_id"] != "doc1" || entry["status"] != "failed" {
		t.Fatalf("log entry: %#v", entry)
	}
	chunkIDs, _ := entry["chunk_ids"].(string)
	if !strings.Contains(chunkIDs, "doc1_ch0") || !strings.Contains(chunkIDs, "doc1_ch1") {
		t.Fatalf("chunk ids: %q", chunkIDs)
	}
	if err := catalog.UpdateDeletionStatus(logID, "completed", ""); err != nil {
		t.Fatalf("update status: %v", err)
	}
	log, err := catalog.GetDeletionLog(logID)
	if err != nil || log["status"] != "completed" {
		t.Fatalf("get log: %#v %v", log, err)
	}
	failed, err = catalog.ListDeletionLogs("failed")
	if err != nil || len(failed) != 0 {
		t.Fatalf("failed logs after update: %#v %v", failed, err)
	}
}

func TestVectorStoreRoundTrip(t *testing.T) {
	catalog := newCatalogFixture(t)
	if err := catalog.UpsertVector("kb_vec", "first", []float32{1, 0}, "first doc", map[string]any{"k": "v"}); err != nil {
		t.Fatalf("upsert first: %v", err)
	}
	if err := catalog.UpsertVector("kb_vec", "second", []float32{0, 1}, "second doc", nil); err != nil {
		t.Fatalf("upsert second: %v", err)
	}
	results, err := catalog.QueryVectors("kb_vec", []float32{1, 0}, 2)
	if err != nil || len(results) != 2 {
		t.Fatalf("query vectors: %#v %v", results, err)
	}
	if results[0].ID != "first" || results[0].Score <= results[1].Score {
		t.Fatalf("vector ordering: %#v", results)
	}
	if err := catalog.DeleteVectors("kb_vec", []string{"first"}); err != nil {
		t.Fatalf("delete vector: %v", err)
	}
	if count, err := catalog.VectorCount("kb_vec"); err != nil || count != 1 {
		t.Fatalf("vector count: %d %v", count, err)
	}
	ids, err := catalog.ListVectorIDs("kb_vec")
	if err != nil || len(ids) != 1 || ids[0] != "second" {
		t.Fatalf("vector ids: %#v %v", ids, err)
	}
}
