package rag

import (
	"testing"
)

func TestCitationFormat(t *testing.T) {
	page := 3
	cases := []struct {
		name  string
		chunk Chunk
		want  string
	}{
		{
			name:  "fallback to chunk id",
			chunk: Chunk{ChunkID: "c1", Metadata: map[string]any{}},
			want:  "c1",
		},
		{
			name:  "source only",
			chunk: Chunk{ChunkID: "c1", Metadata: map[string]any{"source_uri": "docs/guide.md"}},
			want:  "docs/guide.md",
		},
		{
			name:  "section title",
			chunk: Chunk{ChunkID: "c1", Metadata: map[string]any{"source_uri": "docs/guide.md", "section_title": "安装"}},
			want:  "docs/guide.md [安装]",
		},
		{
			name:  "page number",
			chunk: Chunk{ChunkID: "c1", PageNumber: &page, Metadata: map[string]any{"source_uri": "docs/guide.md"}},
			want:  "docs/guide.md [Page 3]",
		},
		{
			name:  "heading depth",
			chunk: Chunk{ChunkID: "c1", Metadata: map[string]any{"source_uri": "docs/guide.md", "heading_depth": 2}},
			want:  "docs/guide.md [H2]",
		},
		{
			name: "all labels",
			chunk: Chunk{ChunkID: "c1", PageNumber: &page, Metadata: map[string]any{
				"source_uri": "docs/guide.md", "section_title": "安装", "heading_depth": 2,
			}},
			want: "docs/guide.md [安装 | Page 3 | H2]",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := citation(testCase.chunk); got != testCase.want {
				t.Fatalf("citation: got %q want %q", got, testCase.want)
			}
		})
	}
}

func TestReconcileDetectsAndRepairsVectorDrift(t *testing.T) {
	service := newTestService(t)
	document, chunks, err := service.IngestText("default", "docs/reconcile.md", "hybrid retrieval fuses dense and sparse signals", "txt", nil)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	kb, _ := service.Catalog.GetKnowledgeBase("default")
	ids := chunkIDs(chunks)
	if err := service.Catalog.DeleteVectors(kb.CollectionName, ids); err != nil {
		t.Fatalf("delete vectors: %v", err)
	}
	stats, err := service.Reconcile("default", false)
	if err != nil {
		t.Fatalf("reconcile dry run: %v", err)
	}
	if stats["vectors_reembedded"] != len(chunks) || stats["orphans_deleted"] != 0 {
		t.Fatalf("dry run stats: %#v", stats)
	}
	if count, _ := service.Catalog.VectorCount(kb.CollectionName); count != 0 {
		t.Fatalf("dry run mutated vectors: %d", count)
	}
	if _, err := service.Reconcile("default", true); err != nil {
		t.Fatalf("reconcile repair: %v", err)
	}
	if count, _ := service.Catalog.VectorCount(kb.CollectionName); count != len(chunks) {
		t.Fatalf("vectors not repaired: %d", count)
	}
	if err := service.Catalog.UpsertVector(kb.CollectionName, "orphan_vector", []float32{1}, "orphan", nil); err != nil {
		t.Fatalf("orphan vector: %v", err)
	}
	stats, err = service.Reconcile("default", true)
	if err != nil {
		t.Fatalf("reconcile with orphan: %v", err)
	}
	if stats["orphans_deleted"] != 1 {
		t.Fatalf("orphan not detected: %#v", stats)
	}
	remaining, err := service.Catalog.ListVectorIDs(kb.CollectionName)
	if err != nil || len(remaining) != len(chunks) {
		t.Fatalf("orphan not deleted: %#v %v", remaining, err)
	}
	if document.DocumentID == "" {
		t.Fatal("missing document id")
	}
}
