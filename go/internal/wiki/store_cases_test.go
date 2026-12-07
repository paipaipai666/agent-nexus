package wiki

import (
	"path/filepath"
	"testing"
	"time"

	storepkg "agentnexus/internal/store"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	catalog, err := storepkg.OpenCatalog(filepath.Join(t.TempDir(), "wiki.db"))
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	t.Cleanup(func() { catalog.DB.Close() })
	return NewStore(catalog.DB)
}

func testPage(pageID, title, namespace string) Page {
	now := utcNow()
	return Page{
		PageID: pageID, Title: title, PageType: "concept", Content: "Some content",
		Confidence: "high", SourceNamespace: namespace, Flags: []string{},
		Metadata: map[string]any{}, CanonicalDefinitions: map[string]CanonicalDefinition{},
		CreatedAt: now, UpdatedAt: now,
	}
}

func testStatement(statementID, pageID, text string) Statement {
	now := utcNow()
	return Statement{
		StatementID: statementID, PageID: pageID, Text: text,
		SynthesisLevel: "direct_quote", SourceChunkIDs: []string{"c1"},
		Metadata: map[string]any{}, CreatedAt: now, UpdatedAt: now,
	}
}

func TestStorePageCRUD(t *testing.T) {
	store := newTestStore(t)

	if page, err := store.GetPage("missing"); err != nil || page != nil {
		t.Fatalf("missing page: %v %v", page, err)
	}
	if err := store.UpsertPage(testPage("p1", "Test Page", "default")); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	loaded, err := store.GetPage("p1")
	if err != nil || loaded == nil {
		t.Fatalf("get: %v %v", loaded, err)
	}
	if loaded.Title != "Test Page" || loaded.Confidence != "high" || loaded.PageType != "concept" {
		t.Fatalf("loaded %+v", loaded)
	}
	if loaded.Flags == nil || loaded.CanonicalDefinitions == nil {
		t.Fatalf("defaults not initialized: %+v", loaded)
	}

	if err := store.UpsertPage(testPage("p1", "Updated", "default")); err != nil {
		t.Fatalf("upsert update: %v", err)
	}
	loaded, _ = store.GetPage("p1")
	if loaded.Title != "Updated" {
		t.Fatalf("updated %+v", loaded)
	}

	if err := store.UpsertPage(testPage("p2", "Page B", "ns2")); err != nil {
		t.Fatalf("upsert p2: %v", err)
	}
	pages, err := store.ListPages("", 100)
	if err != nil || len(pages) != 2 {
		t.Fatalf("list all: %v %v", pages, err)
	}
	pages, err = store.ListPages("ns2", 100)
	if err != nil || len(pages) != 1 {
		t.Fatalf("list namespace: %v %v", pages, err)
	}
	if pages[0].SourceNamespace != "ns2" {
		t.Fatalf("filter %+v", pages[0])
	}
	pages, _ = store.ListPages("", 1)
	if len(pages) != 1 {
		t.Fatalf("limit %+v", pages)
	}

	if err := store.DeletePage("p1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if page, _ := store.GetPage("p1"); page != nil {
		t.Fatalf("deleted page still present: %+v", page)
	}
}

func TestStoreStatements(t *testing.T) {
	store := newTestStore(t)
	if err := store.UpsertPage(testPage("p1", "Page", "default")); err != nil {
		t.Fatalf("page: %v", err)
	}
	if err := store.UpsertStatement(testStatement("s1", "p1", "Claim 1")); err != nil {
		t.Fatalf("statement: %v", err)
	}
	if err := store.UpsertStatement(testStatement("s2", "p1", "Claim 2")); err != nil {
		t.Fatalf("statement: %v", err)
	}
	page, err := store.GetPage("p1")
	if err != nil || len(page.Statements) != 2 {
		t.Fatalf("statements: %+v %v", page, err)
	}
	if page.Statements[0].SourceChunkIDs[0] != "c1" {
		t.Fatalf("source ids %+v", page.Statements[0])
	}

	statement := testStatement("s1", "p1", "Updated claim")
	statement.Metadata = map[string]any{"k": "v"}
	if err := store.UpsertStatement(statement); err != nil {
		t.Fatalf("update: %v", err)
	}
	page, _ = store.GetPage("p1")
	if page.Statements[0].Text != "Updated claim" || page.Statements[0].Metadata["k"] != "v" {
		t.Fatalf("updated statement %+v", page.Statements[0])
	}

	if err := store.DeleteStatements("p1"); err != nil {
		t.Fatalf("delete statements: %v", err)
	}
	page, _ = store.GetPage("p1")
	if len(page.Statements) != 0 {
		t.Fatalf("statements not deleted: %+v", page.Statements)
	}
}

func TestStoreCanonicalDefinitions(t *testing.T) {
	store := newTestStore(t)
	if err := store.UpsertPage(testPage("p1", "Page", "default")); err != nil {
		t.Fatalf("page: %v", err)
	}
	consensus := "canonical text"
	definition := CanonicalDefinition{
		Definitions:      []map[string]any{{"text": "def1", "source_chunk_id": "c1", "confidence": 0.9}},
		Consensus:        &consensus,
		Divergence:       0.1,
		LastRecalculated: "2024-01-01T00:00:00",
	}
	if err := store.UpsertCanonicalDefinition("p1", "api", definition); err != nil {
		t.Fatalf("upsert canonical: %v", err)
	}
	page, err := store.GetPage("p1")
	if err != nil || page == nil {
		t.Fatalf("page: %v %v", page, err)
	}
	loaded, ok := page.CanonicalDefinitions["api"]
	if !ok || loaded.Consensus == nil || *loaded.Consensus != "canonical text" {
		t.Fatalf("canonical %+v", page.CanonicalDefinitions)
	}
	if len(loaded.Definitions) != 1 {
		t.Fatalf("definitions %+v", loaded.Definitions)
	}

	if err := store.DeletePage("p1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := store.UpsertPage(testPage("p1", "Page", "default")); err != nil {
		t.Fatalf("recreate page: %v", err)
	}
	page, _ = store.GetPage("p1")
	if len(page.CanonicalDefinitions) != 0 {
		t.Fatalf("canonical definitions survived delete: %+v", page.CanonicalDefinitions)
	}
}

func TestStoreReviewQueue(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	if _, err := store.EnqueueReview("p1", "", "Definition conflict", 1, now.Add(7*24*time.Hour)); err != nil {
		t.Fatalf("enqueue p1: %v", err)
	}
	if _, err := store.EnqueueReview("p2", "s1", "Coverage gap", 3, now.Add(30*24*time.Hour)); err != nil {
		t.Fatalf("enqueue p3: %v", err)
	}
	items, err := store.ListReviewItems("pending", 10)
	if err != nil || len(items) != 2 {
		t.Fatalf("list: %v %v", items, err)
	}
	if items[0].Priority != 1 || items[1].Priority != 3 {
		t.Fatalf("priority order %+v", items)
	}
	if items[1].StatementID == nil || *items[1].StatementID != "s1" {
		t.Fatalf("statement id %+v", items[1])
	}

	if err := store.ResolveReviewItem(items[0].ItemID); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	pending, _ := store.ListReviewItems("pending", 10)
	if len(pending) != 1 {
		t.Fatalf("pending %+v", pending)
	}
	resolved, _ := store.ListReviewItems("resolved", 10)
	if len(resolved) != 1 || resolved[0].ResolvedAt == nil {
		t.Fatalf("resolved %+v", resolved)
	}
}

func TestStoreCalibration(t *testing.T) {
	store := newTestStore(t)
	if calibration := store.GetLatestCalibration(); calibration != nil {
		t.Fatalf("empty calibration %+v", calibration)
	}
	if err := store.SaveCalibration(
		map[string]any{"jaccard_direct_quote": 0.6},
		map[string]any{"matrix": map[string]any{}, "false_degradation_rate": 0.0},
		100,
	); err != nil {
		t.Fatalf("save: %v", err)
	}
	calibration := store.GetLatestCalibration()
	if calibration == nil || calibration["sample_size"] != 100 {
		t.Fatalf("calibration %+v", calibration)
	}
	thresholds, _ := calibration["thresholds"].(map[string]any)
	if thresholds["jaccard_direct_quote"] != 0.6 {
		t.Fatalf("thresholds %+v", thresholds)
	}
}

func TestStoreStats(t *testing.T) {
	store := newTestStore(t)
	stats, err := store.Stats("")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats["pages"] != 0 || stats["statements"] != 0 || stats["pending_reviews"] != 0 {
		t.Fatalf("empty stats %+v", stats)
	}

	if err := store.UpsertPage(testPage("p1", "Page", "default")); err != nil {
		t.Fatalf("page: %v", err)
	}
	if err := store.UpsertStatement(testStatement("s1", "p1", "Claim")); err != nil {
		t.Fatalf("statement: %v", err)
	}
	stats, _ = store.Stats("")
	if stats["pages"] != 1 || stats["statements"] != 1 {
		t.Fatalf("stats %+v", stats)
	}
	distribution, _ := stats["by_confidence"].(map[string]int)
	if distribution["high"] != 1 {
		t.Fatalf("confidence distribution %+v", stats)
	}
}

func TestStoreSearchPages(t *testing.T) {
	store := newTestStore(t)
	if err := store.UpsertPage(testPage("p1", "SQLite storage", "default")); err != nil {
		t.Fatalf("page: %v", err)
	}
	if err := store.UpsertStatement(testStatement("s1", "p1", "Qdrant uses HNSW")); err != nil {
		t.Fatalf("statement: %v", err)
	}
	results, err := store.SearchPages("default", "Qdrant", 5)
	if err != nil || len(results) != 1 || results[0].PageID != "p1" {
		t.Fatalf("search: %+v %v", results, err)
	}
	results, err = store.SearchPages("default", "absent", 5)
	if err != nil || len(results) != 0 {
		t.Fatalf("no match: %+v %v", results, err)
	}
}
