package rag

import (
	"strings"
	"testing"

	"agentnexus/internal/eval"
	storepkg "agentnexus/internal/store"
)

func TestBenchmarkMetricsAvailable(t *testing.T) {
	metrics, count := eval.ScoreRankings(
		map[string][]string{"q1": {"a"}},
		map[string]map[string]int{"q1": {"a": 1}},
		10, 1,
	)
	if count != 1 || metrics["ndcg@10"] != 1 || metrics["map"] != 1 {
		t.Fatalf("metrics = %v count = %d", metrics, count)
	}
}

func TestBenchmarkBEIRLoaderPort(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("AGENTNEXUS_BENCHMARK_CACHE", cache)
	if root := eval.BEIRCacheRoot(); !strings.HasPrefix(root, cache) {
		t.Fatalf("cache root = %q", root)
	}
	if suites := eval.BenchmarkSuites(); suites["beir-lite"].Datasets[0].BEIR.Name != "nfcorpus" {
		t.Fatalf("suites = %v", suites)
	}
	if _, err := eval.LoadBEIRDataset(eval.BEIRDatasetSpec{Name: "missing"}, true); err == nil {
		t.Fatal("missing offline dataset loaded")
	}
}

func TestRerankBatchPort(t *testing.T) {
	var reranker BatchReranker = &CrossEncoder{}
	if _, err := reranker.ScoreBatch("query", []string{"one", "two"}); err == nil {
		t.Fatal("unloaded cross encoder should fail")
	}
}

func TestSQLiteCatalogPersistencePort(t *testing.T) {
	path := t.TempDir() + "/catalog.db"
	firstStore, err := storepkg.OpenCatalog(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	first, err := NewCatalog(firstStore.DB)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if _, err := first.EnsureKnowledgeBase("persist", "kb_", "default"); err != nil {
		t.Fatalf("kb: %v", err)
	}
	document := Document{
		DocumentID: "doc", KBID: "kb_persist", SourceID: "src", SourceURI: "doc.txt",
		DocumentVersion: "v1", Content: "persistent text", RawText: "persistent text",
		IndexedText: "persistent text", Sections: []any{}, Metadata: map[string]any{}, CreatedAt: "now", UpdatedAt: "now",
	}
	if err := first.UpsertDocument(document); err != nil {
		firstStore.Close()
		t.Fatalf("document: %v", err)
	}
	chunk := Chunk{
		ChunkID: "chunk-persist", KBID: "kb_persist", DocumentID: "doc", DocumentVersion: "v1",
		ChunkIndex: 0, Text: "persistent text", IndexedText: "persistent text",
		Metadata: map[string]any{"source_uri": "doc.txt"}, CreatedAt: "now", UpdatedAt: "now",
	}
	if err := first.UpsertChunks([]Chunk{chunk}); err != nil {
		firstStore.Close()
		t.Fatalf("chunks: %v", err)
	}
	firstStore.Close()
	secondStore, err := storepkg.OpenCatalog(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer secondStore.Close()
	second, _ := NewCatalog(secondStore.DB)
	chunks, err := second.ListChunks("kb_persist")
	if err != nil || len(chunks) != 1 || chunks[0].Text != "persistent text" {
		t.Fatalf("chunks = %+v err=%v", chunks, err)
	}
}

type sequenceCompleter struct {
	responses []string
	prompts   []string
}

func (c *sequenceCompleter) Complete(prompt string) (string, error) {
	c.prompts = append(c.prompts, prompt)
	if len(c.responses) == 0 {
		return "", nil
	}
	response := c.responses[0]
	c.responses = c.responses[1:]
	return response, nil
}

func TestQueryExpansionPort(t *testing.T) {
	completer := &sequenceCompleter{responses: []string{
		"rewritten query",
		"rewritten again",
		`- variant one
2. variant two
rewritten again
`,
		"hypothetical document body",
	}}
	service := &Service{LLM: completer, EnableQueryRewrite: true, EnableMultiQuery: true, RAGMultiQueryCount: 3}
	if rewritten := service.RewriteQuery("raw question"); rewritten != "rewritten query" {
		t.Fatalf("rewrite = %q", rewritten)
	}
	queries := service.ExpandQueries("raw question")
	if len(queries) != 4 || queries[0] != "raw question" || queries[1] != "rewritten again" ||
		queries[2] != "variant one" || queries[3] != "variant two" {
		t.Fatalf("queries = %v", queries)
	}
	service.EnableHyDE = true
	service.HyDEQuestionOnly = true
	if document := service.GenerateHypotheticalDocument("how does this work?"); document != "hypothetical document body" {
		t.Fatalf("hyde = %q", document)
	}
	if document := service.GenerateHypotheticalDocument("plain statement"); document != "" {
		t.Fatalf("hyde question-only = %q", document)
	}
	disabled := &Service{LLM: completer}
	if rewritten := disabled.RewriteQuery("unchanged"); rewritten != "unchanged" {
		t.Fatalf("disabled rewrite = %q", rewritten)
	}
	if !looksLikeQuestion("这是什么") || looksLikeQuestion("plain") {
		t.Fatal("question detection failed")
	}
}
