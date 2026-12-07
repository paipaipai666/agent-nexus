package rag

import (
	"strings"
	"testing"
)

func TestNumericMetadataFromJSON(t *testing.T) {
	chunk := Chunk{
		ChunkID: "c1", Text: "install guide", Metadata: map[string]any{
			"source_uri": "docs/guide.md", "heading_depth": float64(2),
			"section_title": "Install", "block_type": "heading",
		},
	}
	if got := citation(chunk); !strings.Contains(got, "H2") {
		t.Fatalf("citation: %q", got)
	}
	depth := 2
	filtered := filterChunks([]Chunk{chunk}, MetadataFilters{HeadingDepth: &depth})
	if len(filtered) != 1 {
		t.Fatalf("heading depth filter dropped chunk: %#v", filtered)
	}
	if boost := structuralBoost("install guide", chunk); boost <= 0 {
		t.Fatalf("heading boost: %v", boost)
	}
}

func TestUpsertChunksRefreshesSectionAndPage(t *testing.T) {
	service := newTestService(t)
	document, chunks, err := service.IngestText("default", "doc.md", "section text", "md", nil)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	_ = document
	updated := chunks[0]
	section := 3
	page := 7
	updated.SectionIndex = &section
	updated.PageNumber = &page
	if err := service.Catalog.UpsertChunks([]Chunk{updated}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	kb, _ := service.Catalog.GetKnowledgeBase("default")
	listed, err := service.Catalog.ListChunks(kb.KBID)
	if err != nil || len(listed) == 0 {
		t.Fatalf("chunks: %v %v", listed, err)
	}
	if listed[0].SectionIndex == nil || *listed[0].SectionIndex != 3 {
		t.Fatalf("section: %v", listed[0].SectionIndex)
	}
	if listed[0].PageNumber == nil || *listed[0].PageNumber != 7 {
		t.Fatalf("page: %v", listed[0].PageNumber)
	}
}
