package rag

import (
	"math"
	"testing"
)

func bm25Chunk(id, text string) Chunk {
	return Chunk{ChunkID: id, Text: text, SparseText: text}
}

func TestBm25Tokens(t *testing.T) {
	if tokens := bm25Tokens("hello world"); len(tokens) == 0 {
		t.Fatal("expected tokens")
	}
	if tokens := bm25Tokens(""); len(tokens) != 0 {
		t.Fatalf("expected no tokens, got %#v", tokens)
	}
}

func TestFilterChunks(t *testing.T) {
	page := 5
	depth := 2
	chunk := Chunk{
		ChunkID:    "c1",
		PageNumber: &page,
		Metadata: map[string]any{
			"source_uri":    "docs/a.md",
			"format":        "markdown",
			"block_type":    "code",
			"has_code":      true,
			"has_list":      false,
			"heading_depth": depth,
		},
	}
	depthOne := 1
	pageThree := 3
	cases := []struct {
		name    string
		filters MetadataFilters
		want    bool
	}{
		{"no filters", MetadataFilters{}, true},
		{"page match", MetadataFilters{PageNumber: &page}, true},
		{"page mismatch", MetadataFilters{PageNumber: &pageThree}, false},
		{"source match", MetadataFilters{SourceURI: "docs/a.md"}, true},
		{"source mismatch", MetadataFilters{SourceURI: "docs/b.md"}, false},
		{"format match", MetadataFilters{Format: "markdown"}, true},
		{"format mismatch", MetadataFilters{Format: "html"}, false},
		{"block type match", MetadataFilters{BlockType: "code"}, true},
		{"block type mismatch", MetadataFilters{BlockType: "list"}, false},
		{"has code match", MetadataFilters{HasCode: new(true)}, true},
		{"has code mismatch", MetadataFilters{HasCode: new(false)}, false},
		{"has list false match", MetadataFilters{HasList: new(false)}, true},
		{"heading depth match", MetadataFilters{HeadingDepth: &depth}, true},
		{"heading depth mismatch", MetadataFilters{HeadingDepth: &depthOne}, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := len(filterChunks([]Chunk{chunk}, testCase.filters)) == 1
			if got != testCase.want {
				t.Fatalf("filter result: got %v want %v", got, testCase.want)
			}
		})
	}
}

func TestBm25SearchBasic(t *testing.T) {
	chunks := []Chunk{
		bm25Chunk("c0", "python programming language guide"),
		bm25Chunk("c1", "python guide tutorial basics"),
		bm25Chunk("c2", "java programming tutorial advanced"),
		bm25Chunk("c3", "cooking recipe book ingredients"),
		bm25Chunk("c4", "data science machine learning"),
		bm25Chunk("c5", "web development javascript html"),
	}
	results := bm25Search("python guide", chunks, 5)
	if len(results) == 0 {
		t.Fatal("expected results")
	}
	if results[0].Score <= 0 {
		t.Fatalf("expected positive score, got %v", results[0].Score)
	}
}

func TestBm25SearchEmptyChunks(t *testing.T) {
	if results := bm25Search("anything", nil, 5); len(results) != 0 {
		t.Fatalf("expected no results, got %#v", results)
	}
}

func TestBm25SearchFiltersZeroScores(t *testing.T) {
	chunks := []Chunk{
		bm25Chunk("c0", "python programming language guide"),
		bm25Chunk("c1", "java programming tutorial advanced"),
	}
	for _, result := range bm25Search("nonexistent_term_xyz", chunks, 5) {
		if result.Score <= 0 {
			t.Fatalf("non-positive score in %#v", result)
		}
	}
}

func TestBm25SearchTopKLimits(t *testing.T) {
	chunks := make([]Chunk, 0, 20)
	for index := range 20 {
		chunks = append(chunks, bm25Chunk("c"+itoa(index), "document about topic number content"))
	}
	results := bm25Search("document topic", chunks, 3)
	if len(results) > 3 {
		t.Fatalf("top k not honoured: %d", len(results))
	}
}

func TestBm25SearchUsesSparseText(t *testing.T) {
	chunks := []Chunk{
		bm25Chunk("c0", "alpha beta gamma delta epsilon"),
		bm25Chunk("c1", "alpha beta gamma delta epsilon"),
		bm25Chunk("c2", "zeta eta theta iota kappa"),
		bm25Chunk("c3", "lambda mu nu xi omicron"),
		bm25Chunk("c4", "pi rho sigma tau upsilon"),
	}
	chunks[1].SparseText = "unique_sparse_keywords"
	results := bm25Search("unique_sparse_keywords", chunks, 5)
	if len(results) == 0 || results[0].ID != "c1" {
		t.Fatalf("sparse text not used: %#v", results)
	}
}

func TestBm25SearchWithMetadataFilters(t *testing.T) {
	one := 1
	two := 2
	chunks := []Chunk{
		bm25Chunk("c0", "python programming language guide"),
		bm25Chunk("c1", "python guide tutorial basics"),
		bm25Chunk("c2", "java programming tutorial advanced"),
	}
	chunks[1].PageNumber = &one
	chunks[2].PageNumber = &two
	filtered := filterChunks(chunks, MetadataFilters{PageNumber: &one})
	results := bm25Search("python", filtered, 5)
	if len(results) == 0 || results[0].ID != "c1" {
		t.Fatalf("filtered search: %#v", results)
	}
	for _, result := range results {
		if result.ID == "c2" {
			t.Fatalf("mismatched page leaked: %#v", results)
		}
	}
}

type rankItem = struct {
	ID    string
	Score float64
}

func TestReciprocalRankFusionOverlapSums(t *testing.T) {
	dense := []rankItem{{ID: "c1", Score: 0.9}}
	sparse := []rankItem{{ID: "c1", Score: 10}}
	result := reciprocalRankFusion(dense, sparse, 60)
	want := 1.0/61 + 1.0/61
	if math.Abs(result["c1"]-want) > 1e-9 {
		t.Fatalf("fused score: got %v want %v", result["c1"], want)
	}
}

func TestReciprocalRankFusionDisjoint(t *testing.T) {
	dense := []rankItem{{ID: "c1", Score: 0.9}}
	sparse := []rankItem{{ID: "c2", Score: 10}, {ID: "c3", Score: 8}}
	result := reciprocalRankFusion(dense, sparse, 60)
	for _, id := range []string{"c1", "c2", "c3"} {
		if _, ok := result[id]; !ok {
			t.Fatalf("missing %s in %#v", id, result)
		}
	}
	if result["c2"] <= result["c3"] {
		t.Fatalf("rank order lost: %#v", result)
	}
}

func TestReciprocalRankFusionEmptyInputs(t *testing.T) {
	if result := reciprocalRankFusion(nil, nil, 60); len(result) != 0 {
		t.Fatalf("expected empty map, got %#v", result)
	}
	result := reciprocalRankFusion(nil, []rankItem{{ID: "c1", Score: 10}}, 60)
	if math.Abs(result["c1"]-1.0/61) > 1e-9 {
		t.Fatalf("sparse only: %v", result["c1"])
	}
	result = reciprocalRankFusion([]rankItem{{ID: "c1", Score: 0.9}}, nil, 60)
	if math.Abs(result["c1"]-1.0/61) > 1e-9 {
		t.Fatalf("dense only: %v", result["c1"])
	}
}

func TestReciprocalRankFusionRankOrderMatters(t *testing.T) {
	dense := []rankItem{{ID: "c1", Score: 0.9}, {ID: "c2", Score: 0.8}}
	sparse := []rankItem{{ID: "c3", Score: 10}, {ID: "c2", Score: 9}, {ID: "c1", Score: 8}}
	result := reciprocalRankFusion(dense, sparse, 60)
	if result["c1"] <= result["c2"] {
		t.Fatalf("expected c1 above c2: %#v", result)
	}
}

func TestStructuralBoost(t *testing.T) {
	cases := []struct {
		name    string
		query   string
		chunk   Chunk
		want    float64
		compare string
	}{
		{"code block with code query", "show me the code snippet", Chunk{Metadata: map[string]any{"block_type": "code"}}, 0.02, "eq"},
		{"code block no match", "general overview", Chunk{Metadata: map[string]any{"block_type": "code"}}, 0.0, "eq"},
		{"has code flag with code query", "函数实现示例", Chunk{Metadata: map[string]any{"has_code": true}}, 0.02, "eq"},
		{"list block with list query", "操作步骤清单", Chunk{Metadata: map[string]any{"block_type": "list"}}, 0.015, "eq"},
		{"has list flag with list query", "检查清单", Chunk{Metadata: map[string]any{"has_list": true}}, 0.015, "eq"},
		{"heading block with heading query", "overview of the system", Chunk{Metadata: map[string]any{"block_type": "heading", "heading_depth": 1}}, 0.01, "gt"},
		{"no metadata", "code snippet", Chunk{Metadata: map[string]any{}}, 0.0, "eq"},
		{"no match", "random query", Chunk{Metadata: map[string]any{"block_type": "paragraph"}}, 0.0, "eq"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := structuralBoost(testCase.query, testCase.chunk)
			switch testCase.compare {
			case "gt":
				if got <= testCase.want {
					t.Fatalf("boost: got %v want > %v", got, testCase.want)
				}
			default:
				if math.Abs(got-testCase.want) > 1e-9 {
					t.Fatalf("boost: got %v want %v", got, testCase.want)
				}
			}
		})
	}
}

func TestStructuralBoostHeadingDepthPreference(t *testing.T) {
	h1 := Chunk{Metadata: map[string]any{"block_type": "heading", "heading_depth": 1}}
	h3 := Chunk{Metadata: map[string]any{"block_type": "heading", "heading_depth": 3}}
	if structuralBoost("概览", h1) <= structuralBoost("概览", h3) {
		t.Fatal("shallower heading should receive more boost")
	}
}
