package wiki

import (
	"testing"
)

func seedPage(t *testing.T, store *Store, pageID, confidence string, chunkIDs ...string) {
	t.Helper()
	page := Page{
		PageID: pageID, Title: pageID, PageType: "concept", Content: "content " + pageID,
		Confidence: confidence, Flags: []string{}, SourceNamespace: "default",
		Metadata: map[string]any{}, CreatedAt: utcNow(), UpdatedAt: utcNow(),
	}
	if err := store.UpsertPage(page); err != nil {
		t.Fatalf("page: %v", err)
	}
	if len(chunkIDs) > 0 {
		statement := Statement{
			StatementID: "stmt_" + pageID, PageID: pageID, Text: "statement " + pageID,
			SynthesisLevel: "direct_quote", SourceChunkIDs: chunkIDs,
			Metadata: map[string]any{}, CreatedAt: utcNow(), UpdatedAt: utcNow(),
		}
		if err := store.UpsertStatement(statement); err != nil {
			t.Fatalf("statement: %v", err)
		}
	}
}

func TestDependencyGraphStore(t *testing.T) {
	store := newTestStore(t)
	seedPage(t, store, "a", "high")
	seedPage(t, store, "b", "medium")
	if err := store.AddDependency("a", "b", "references"); err != nil {
		t.Fatalf("add: %v", err)
	}
	if dependents := store.ListDependents("a"); len(dependents) != 1 || dependents[0] != "b" {
		t.Fatalf("dependents = %v", dependents)
	}
	if dependencies := store.ListDependencies("b"); len(dependencies) != 1 || dependencies[0] != "a" {
		t.Fatalf("dependencies = %v", dependencies)
	}
	if err := store.DeletePage("a"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if dependents := store.ListDependents("a"); len(dependents) != 0 {
		t.Fatalf("dependents after delete = %v", dependents)
	}
}

func TestPropagationDegradationAndFlags(t *testing.T) {
	service, store := newTestService(t)
	engine := NewPropagationEngine(store, service, 3)
	for _, id := range []string{"source", "middle", "leaf"} {
		seedPage(t, store, id, "high")
	}
	if err := store.AddDependency("source", "middle", "references"); err != nil {
		t.Fatal(err)
	}
	if err := store.AddDependency("middle", "leaf", "references"); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdatePageConfidence("source", "low", ""); err != nil {
		t.Fatal(err)
	}
	engine.PropagateDegradation("source", 0)
	for _, id := range []string{"middle", "leaf"} {
		page, err := store.GetPage(id)
		if err != nil || page == nil || page.Confidence != "low" {
			t.Fatalf("%s page = %+v err=%v", id, page, err)
		}
	}
	middle, _ := store.GetPage("middle")
	found := false
	for _, flag := range middle.Flags {
		if flag == "depends_on_degraded_page:source" {
			found = true
		}
	}
	if !found {
		t.Fatalf("flag missing: %v", middle.Flags)
	}
}

func TestFindStatementsByChunksAndSynthesisUpdate(t *testing.T) {
	store := newTestStore(t)
	seedPage(t, store, "with_chunks", "high", "chunk-1", "chunk-2")
	seedPage(t, store, "without_chunks", "high")
	statements, err := store.FindStatementsByChunks([]string{"chunk-2"})
	if err != nil || len(statements) != 1 || statements[0].PageID != "with_chunks" {
		t.Fatalf("statements = %+v err=%v", statements, err)
	}
	if err := store.UpdateStatementSynthesisLevel("stmt_with_chunks", "paraphrase"); err != nil {
		t.Fatalf("update: %v", err)
	}
	statements, _ = store.FindStatementsByChunks([]string{"chunk-1"})
	if statements[0].VerifiedSynthesis == nil || *statements[0].VerifiedSynthesis != "paraphrase" {
		t.Fatalf("verified = %+v", statements[0].VerifiedSynthesis)
	}
}

func TestPropagationCompileGraph(t *testing.T) {
	service, store := newTestService(t)
	engine := NewPropagationEngine(store, service, 3)
	seedPage(t, store, "a", "high")
	seedPage(t, store, "b", "high")
	seedPage(t, store, "c", "high")
	for _, pair := range [][2]string{{"a", "b"}, {"a", "c"}} {
		if err := store.AddDependency(pair[0], pair[1], "references"); err != nil {
			t.Fatal(err)
		}
	}
	graph := engine.CompileDependencyGraph()
	if len(graph["a"]) != 2 || graph["a"][0] != "b" || graph["a"][1] != "c" {
		t.Fatalf("graph = %v", graph)
	}
}
