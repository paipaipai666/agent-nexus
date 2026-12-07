package wiki

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/config"
	"agentnexus/internal/rag"
	storepkg "agentnexus/internal/store"
)

func newTestService(t *testing.T) (*Service, *Store) {
	t.Helper()
	catalogStore, err := storepkg.OpenCatalog(filepath.Join(t.TempDir(), "wiki.db"))
	if err != nil {
		t.Fatalf("catalog store: %v", err)
	}
	t.Cleanup(func() { catalogStore.DB.Close() })
	catalog, err := rag.NewCatalog(catalogStore.DB)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	embedder := rag.NewFallbackEmbedder()
	store := NewStore(catalogStore.DB)
	settings := config.Default()
	service := NewService(store, rag.NewService(catalog, embedder, "", "default"), &settings, embedder)
	return service, store
}

func TestVerifierTokens(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
		deny []string
	}{
		{"english", "hello world", []string{"hello", "world"}, nil},
		{"chinese characters", "你好世界", []string{"你", "好", "世", "界"}, nil},
		{"mixed", "Python编程语言", []string{"python", "编", "程"}, nil},
		{"punctuation", "hello, world!", []string{"hello", "world"}, []string{",", "!"}},
		{"whitespace", "hello   world", []string{"hello", "world"}, nil},
		{"lowercase", "Hello WORLD", []string{"hello", "world"}, nil},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			tokens := verifierTokens(testCase.text)
			for _, token := range testCase.want {
				if _, ok := tokens[token]; !ok {
					t.Fatalf("missing token %q in %v", token, tokens)
				}
			}
			for _, token := range testCase.deny {
				if _, ok := tokens[token]; ok {
					t.Fatalf("unexpected token %q in %v", token, tokens)
				}
			}
		})
	}
	if tokens := verifierTokens(""); len(tokens) != 0 {
		t.Fatalf("empty tokens %v", tokens)
	}
}

func TestJaccardSimilarity(t *testing.T) {
	if score := jaccardSimilarity("hello world", "hello world"); score != 1 {
		t.Fatalf("identical %v", score)
	}
	if score := jaccardSimilarity("hello", "xyz"); score != 0 {
		t.Fatalf("different %v", score)
	}
	if score := jaccardSimilarity("", ""); score != 1 {
		t.Fatalf("both empty %v", score)
	}
	if score := jaccardSimilarity("hello", ""); score != 0 {
		t.Fatalf("one empty %v", score)
	}
	if score := jaccardSimilarity("", "hello"); score != 0 {
		t.Fatalf("one empty %v", score)
	}
	partial := jaccardSimilarity("hello world", "hello there")
	if partial <= 0 || partial >= 1 {
		t.Fatalf("partial %v", partial)
	}
	if a, b := jaccardSimilarity("hello world", "world hello"), jaccardSimilarity("world hello", "hello world"); a != b {
		t.Fatalf("asymmetric %v %v", a, b)
	}
}

func TestVerifyStatementCases(t *testing.T) {
	settings := config.Default()
	cases := []struct {
		name     string
		text     string
		level    string
		sources  []string
		chunks   map[string]string
		expected string
	}{
		{"no sources", "test", "direct_quote", nil, map[string]string{}, "synthesis"},
		{"missing chunk text", "test", "direct_quote", []string{"c1"}, map[string]string{}, "synthesis"},
		{"synthesis stays synthesis", "test", "synthesis", []string{"c1"}, map[string]string{"c1": "chunk text"}, "synthesis"},
		{"identical text is direct quote", "the quick brown fox", "direct_quote", []string{"c1"}, map[string]string{"c1": "the quick brown fox"}, "direct_quote"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			statement := Statement{
				StatementID: "s1", PageID: "p1", Text: testCase.text,
				SynthesisLevel: testCase.level, SourceChunkIDs: testCase.sources,
			}
			if level := verifyStatement(statement, testCase.chunks, &settings, nil); level != testCase.expected {
				t.Fatalf("level %q, want %q", level, testCase.expected)
			}
		})
	}
}

func TestComputeConfidence(t *testing.T) {
	cases := []struct {
		name       string
		statements []Statement
		want       string
	}{
		{"empty", nil, "high"},
		{"all direct quote", []Statement{
			{SynthesisLevel: "direct_quote"}, {SynthesisLevel: "direct_quote"},
			{SynthesisLevel: "direct_quote"}, {SynthesisLevel: "direct_quote"},
			{SynthesisLevel: "direct_quote"},
		}, "high"},
		{"majority paraphrase", []Statement{
			{SynthesisLevel: "paraphrase"}, {SynthesisLevel: "paraphrase"},
			{SynthesisLevel: "paraphrase"}, {SynthesisLevel: "cross_reference"},
			{SynthesisLevel: "cross_reference"},
		}, "medium"},
		{"synthesis only", []Statement{
			{SynthesisLevel: "synthesis"}, {SynthesisLevel: "synthesis"},
		}, "low"},
		{"verified overrides assigned", []Statement{
			{SynthesisLevel: "synthesis", VerifiedSynthesis: new("direct_quote")},
			{SynthesisLevel: "synthesis", VerifiedSynthesis: new("paraphrase")},
		}, "high"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &Service{}
			if got := service.computeConfidence(Page{Statements: testCase.statements}); got != testCase.want {
				t.Fatalf("confidence %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestRouteConfidence(t *testing.T) {
	cases := map[string]string{
		"untrusted": "fallback_to_rag",
		"high":      "use_wiki",
		"medium":    "use_wiki_with_sources",
		"low":       "use_wiki_with_disclaimer",
	}
	for confidence, want := range cases {
		if got := route(confidence); got != want {
			t.Fatalf("route(%q) = %q, want %q", confidence, got, want)
		}
	}
}

func TestQueryDecisions(t *testing.T) {
	cases := []struct {
		name           string
		confidence     string
		level          string
		question       string
		pageText       string
		forceRAG       bool
		wantWiki       bool
		wantDecision   string
		wantChunks     bool
		wantDisclaimer bool
	}{
		{"force rag", "high", "direct_quote", "Alpha", "", true, false, "fallback_to_rag", false, false},
		{"no match", "high", "direct_quote", "zzz", "Alpha storage", false, false, "fallback_to_rag", false, false},
		{"high confidence", "high", "direct_quote", "Alpha", "", false, true, "use_wiki", true, false},
		{"medium confidence", "medium", "paraphrase", "Beta", "", false, true, "use_wiki_with_sources", true, false},
		{"low confidence", "low", "synthesis", "Gamma", "", false, true, "use_wiki_with_disclaimer", true, true},
		{"untrusted", "untrusted", "synthesis", "Delta", "", false, false, "fallback_to_rag", false, false},
	}
	for index, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			service, store := newTestService(t)
			namespace := "ns" + itoa(index)
			pageText := testCase.pageText
			if pageText == "" {
				pageText = testCase.question
			}
			page := testPage("page-"+itoa(index), pageText, namespace)
			page.Confidence = testCase.confidence
			page.Content = pageText
			if err := store.UpsertPage(page); err != nil {
				t.Fatalf("page: %v", err)
			}
			statement := testStatement("stmt-"+itoa(index), page.PageID, "claim text")
			statement.SynthesisLevel = testCase.level
			statement.SourceChunkIDs = []string{"c1", "c2"}
			if err := store.UpsertStatement(statement); err != nil {
				t.Fatalf("statement: %v", err)
			}
			result, err := service.Query(testCase.question, namespace, testCase.forceRAG)
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			if result.UsedWiki != testCase.wantWiki || result.Decision != testCase.wantDecision {
				t.Fatalf("result %+v", result)
			}
			if testCase.wantChunks && len(result.SourceChunks) != 2 {
				t.Fatalf("sources %+v", result.SourceChunks)
			}
			if testCase.wantDisclaimer && result.Disclaimer == "" {
				t.Fatalf("missing disclaimer: %+v", result)
			}
		})
	}
}

func TestLintDetectsLowConfidenceAndDrift(t *testing.T) {
	service, store := newTestService(t)
	low := testPage("p-low", "Low page", "lint")
	low.Confidence = "low"
	if err := store.UpsertPage(low); err != nil {
		t.Fatalf("low page: %v", err)
	}

	drifted := testPage("p-drift", "Drift page", "lint")
	drifted.Confidence = "high"
	if err := store.UpsertPage(drifted); err != nil {
		t.Fatalf("drift page: %v", err)
	}
	statement := testStatement("s-drift", "p-drift", "Something completely different")
	statement.CanonicalTerm = new("api")
	if err := store.UpsertStatement(statement); err != nil {
		t.Fatalf("statement: %v", err)
	}
	consensus := "REST API"
	if err := store.UpsertCanonicalDefinition("p-drift", "api", CanonicalDefinition{
		Definitions: []map[string]any{{"text": consensus}},
		Consensus:   &consensus, LastRecalculated: "2024-01-01T00:00:00",
	}); err != nil {
		t.Fatalf("canonical: %v", err)
	}

	items, err := service.Lint("lint", false)
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	foundLow, foundDrift := false, false
	for _, item := range items {
		description, _ := item["description"].(string)
		switch item["priority"] {
		case 2:
			if item["page_id"] == "p-low" && contains(description, "confidence is low") {
				foundLow = true
			}
			if item["page_id"] == "p-drift" && contains(description, "drifted") {
				foundDrift = true
			}
		}
	}
	if !foundLow || !foundDrift {
		t.Fatalf("lint items %+v", items)
	}
}

func TestLintEnqueuesAndResolvesOverdue(t *testing.T) {
	service, store := newTestService(t)
	page := testPage("p1", "Page", "ns")
	page.Confidence = "untrusted"
	if err := store.UpsertPage(page); err != nil {
		t.Fatalf("page: %v", err)
	}
	items, err := service.Lint("ns", true)
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	queued := false
	for _, item := range items {
		if _, ok := item["item_id"]; ok {
			queued = true
		}
	}
	if !queued {
		t.Fatalf("no item enqueued: %+v", items)
	}
	pending, _ := store.ListReviewItems("pending", 10)
	if len(pending) != 1 {
		t.Fatalf("pending %+v", pending)
	}

	if _, err := store.EnqueueReview("p1", "", "overdue", 1, time.Now().Add(-24*time.Hour)); err != nil {
		t.Fatalf("enqueue overdue: %v", err)
	}
	actions, err := service.ProcessOverdueReviews()
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	resolved := false
	for _, action := range actions {
		if action["action"] == "auto_resolved" {
			resolved = true
		}
	}
	if !resolved {
		t.Fatalf("actions %+v", actions)
	}
}

func TestCalibrationDefaultsAndPersistence(t *testing.T) {
	service, store := newTestService(t)
	empty := service.Calibrate(nil)
	if empty.Samples != 0 || empty.Rounds != 0 {
		t.Fatalf("empty calibration %+v", empty)
	}
	samples := []CalibrationSample{
		{StatementID: "2", Text: "Completely unrelated synthesis claim", SourceTexts: []string{"Qdrant uses HNSW indexing for vector search"}, HumanLabel: "synthesis"},
		{StatementID: "1", Text: "Qdrant uses HNSW indexing for vector search", SourceTexts: []string{"Qdrant uses HNSW indexing for vector search"}, HumanLabel: "direct_quote"},
	}
	result := service.Calibrate(samples)
	if result.Samples != 2 || result.Rounds == 0 {
		t.Fatalf("calibration %+v", result)
	}
	calibration := store.GetLatestCalibration()
	if calibration == nil || calibration["sample_size"] != 2 {
		t.Fatalf("stored calibration %+v", calibration)
	}
}

func TestParseCalibrationSamplesSorts(t *testing.T) {
	samples, err := ParseCalibrationSamples([]byte(`[
		{"statement_id": "b", "text": "second", "source_texts": [], "human_label": "synthesis"},
		{"statement_id": "a", "text": "first", "source_texts": [], "human_label": "direct_quote"}
	]`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(samples) != 2 || samples[0].StatementID != "a" || samples[1].StatementID != "b" {
		t.Fatalf("samples %+v", samples)
	}
}

func TestPredictLevel(t *testing.T) {
	thresholds := CalibrationThresholds{0.6, 0.4, 0.7, 0.35}
	if level := predictLevel(CalibrationSample{Text: "anything"}, thresholds, nil); level != "synthesis" {
		t.Fatalf("no sources: %q", level)
	}
	sample := CalibrationSample{
		Text: "the quick brown fox", SourceTexts: []string{"the quick brown fox"}, HumanLabel: "direct_quote",
	}
	if level := predictLevel(sample, thresholds, nil); level != "direct_quote" {
		t.Fatalf("direct quote: %q", level)
	}
}

func contains(value, substring string) bool {
	return strings.Contains(value, substring)
}

func TestLintDetectsDefinitionConflict(t *testing.T) {
	service, store := newTestService(t)
	service.Embedder = nil
	for _, pageID := range []string{"p1", "p2"} {
		if err := store.UpsertPage(testPage(pageID, "Page "+pageID, "conflict")); err != nil {
			t.Fatalf("page: %v", err)
		}
	}
	first, second := "REST interface", "GraphQL schema"
	for pageID, consensus := range map[string]string{"p1": first, "p2": second} {
		value := consensus
		if err := store.UpsertCanonicalDefinition(pageID, "api", CanonicalDefinition{
			Definitions: []map[string]any{{"text": consensus}},
			Consensus:   &value, LastRecalculated: "2024-01-01T00:00:00",
		}); err != nil {
			t.Fatalf("canonical: %v", err)
		}
	}
	items, err := service.Lint("conflict", false)
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	found := false
	for _, item := range items {
		description, _ := item["description"].(string)
		if item["priority"] == 1 && contains(description, "conflicting definitions") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no conflict item: %+v", items)
	}
}

func TestLintDetectsCoverageGap(t *testing.T) {
	service, store := newTestService(t)
	kb, err := service.RAG.Catalog.EnsureKnowledgeBase("coverage", "", "default")
	if err != nil {
		t.Fatalf("kb: %v", err)
	}
	if err := service.RAG.Catalog.UpsertDocument(rag.Document{
		DocumentID: "d1", KBID: kb.KBID, SourceID: "src", SourceURI: "source.txt",
		DocumentVersion: "1", Content: "source body", Sections: []any{}, Metadata: map[string]any{},
	}); err != nil {
		t.Fatalf("document: %v", err)
	}
	if err := service.RAG.Catalog.UpsertChunks([]rag.Chunk{
		{ChunkID: "c1", KBID: kb.KBID, DocumentID: "d1", Text: "covered"},
		{ChunkID: "c2", KBID: kb.KBID, DocumentID: "d1", Text: "uncovered"},
	}); err != nil {
		t.Fatalf("chunks: %v", err)
	}
	page := testPage("p1", "Coverage page", "coverage")
	if err := store.UpsertPage(page); err != nil {
		t.Fatalf("page: %v", err)
	}
	statement := testStatement("s1", "p1", "covered claim")
	statement.SourceChunkIDs = []string{"c1"}
	if err := store.UpsertStatement(statement); err != nil {
		t.Fatalf("statement: %v", err)
	}

	items, err := service.Lint("coverage", false)
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	uncovered, covered := false, false
	for _, item := range items {
		description, _ := item["description"].(string)
		if item["priority"] == 3 && contains(description, "c2") {
			uncovered = true
		}
		if contains(description, "c1") {
			covered = true
		}
	}
	if !uncovered || covered {
		t.Fatalf("coverage items %+v", items)
	}
}
