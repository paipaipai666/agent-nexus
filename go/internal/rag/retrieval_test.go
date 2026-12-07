package rag

import (
	"fmt"
	"strings"
	"testing"
)

func TestRetrievalPipelineRanksExactMatchFirst(t *testing.T) {
	service := newTestService(t)
	titles := []string{"Alpha Project Overview", "Beta Setup Guide", "Gamma Release Notes"}
	for index, title := range titles {
		if _, _, err := service.IngestText("default", fmt.Sprintf("docs/%d.md", index), title, "txt", nil); err != nil {
			t.Fatalf("ingest %d: %v", index, err)
		}
	}
	kb, err := service.Catalog.GetKnowledgeBase("default")
	if err != nil || kb == nil {
		t.Fatalf("knowledge base: %#v %v", kb, err)
	}
	documents, err := service.Catalog.ListDocuments(kb.KBID)
	if err != nil || len(documents) != len(titles) {
		t.Fatalf("documents: %d %v", len(documents), err)
	}
	cases := []struct {
		query string
		want  string
	}{
		{"Alpha Project Overview", "Alpha Project Overview"},
		{"Gamma Release Notes", "Gamma Release Notes"},
	}
	for _, testCase := range cases {
		results, err := service.Search("default", testCase.query, 10, MetadataFilters{}, "chunk")
		if err != nil {
			t.Fatalf("search %q: %v", testCase.query, err)
		}
		if len(results) == 0 {
			t.Fatalf("no results for %q", testCase.query)
		}
		if results[0].Text != testCase.want {
			t.Fatalf("top result for %q: got %q want %q", testCase.query, results[0].Text, testCase.want)
		}
		if !strings.HasPrefix(results[0].ID, "chunk_") {
			t.Fatalf("result id does not pass through: %s", results[0].ID)
		}
		if results[0].Source != "rrf" {
			t.Fatalf("unexpected source: %s", results[0].Source)
		}
	}
}

func TestSearchMetadataFilters(t *testing.T) {
	service := newTestService(t)
	text := "Go 语言实现 RAG 检索。"
	if _, _, err := service.IngestText("default", "docs/guide.md", text, "md", nil); err != nil {
		t.Fatalf("ingest md: %v", err)
	}
	if _, _, err := service.IngestText("default", "docs/notes.txt", text, "txt", nil); err != nil {
		t.Fatalf("ingest txt: %v", err)
	}
	results, err := service.Search("default", "RAG 检索", 10, MetadataFilters{Format: "md"}, "chunk")
	if err != nil || len(results) == 0 {
		t.Fatalf("filtered search: %#v %v", results, err)
	}
	for _, result := range results {
		if result.Metadata["format"] != "md" {
			t.Fatalf("format filter leaked: %#v", result.Metadata)
		}
	}
	bySource, err := service.Search("default", "RAG 检索", 10, MetadataFilters{SourceURI: "docs/notes.txt"}, "chunk")
	if err != nil || len(bySource) == 0 {
		t.Fatalf("source filtered search: %#v %v", bySource, err)
	}
	for _, result := range bySource {
		if result.Metadata["source_uri"] != "docs/notes.txt" {
			t.Fatalf("source filter leaked: %#v", result.Metadata)
		}
	}
}

func TestSearchViewExpansion(t *testing.T) {
	service := newTestService(t)
	first := strings.Repeat("alpha beta gamma delta. ", 20)
	second := strings.Repeat("omega sigma tau. ", 20)
	if _, _, err := service.IngestText("default", "docs/long.md", first+"\n\n"+second, "txt", nil); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	kb, _ := service.Catalog.GetKnowledgeBase("default")
	chunks, err := service.Catalog.ListChunks(kb.KBID)
	if err != nil || len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d: %v", len(chunks), err)
	}
	query := "alpha beta gamma delta"
	chunkView, err := service.Search("default", query, 3, MetadataFilters{}, "chunk")
	if err != nil || len(chunkView) == 0 {
		t.Fatalf("chunk view: %#v %v", chunkView, err)
	}
	if chunkView[0].ID != chunks[0].ChunkID {
		t.Fatalf("unexpected top chunk: %s vs %s", chunkView[0].ID, chunks[0].ChunkID)
	}
	if chunkView[0].ContextText != chunkView[0].Text {
		t.Fatalf("chunk view should not expand: %q", chunkView[0].ContextText)
	}
	sectionView, err := service.Search("default", query, 3, MetadataFilters{}, "section")
	if err != nil || len(sectionView) == 0 {
		t.Fatalf("section view: %#v %v", sectionView, err)
	}
	if !strings.Contains(sectionView[0].ContextText, "omega sigma tau") {
		t.Fatalf("neighbor chunk missing from context: %q", sectionView[0].ContextText)
	}
}

func TestSearchEmptyNamespace(t *testing.T) {
	service := newTestService(t)
	results, err := service.Search("missing", "anything", 3, MetadataFilters{}, "section")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("expected no results, got %#v", results)
	}
}

func TestSearchTopKDefault(t *testing.T) {
	service := newTestService(t)
	for index := range 8 {
		text := fmt.Sprintf("document number %d", index)
		if _, _, err := service.IngestText("default", fmt.Sprintf("docs/%d.md", index), text, "txt", nil); err != nil {
			t.Fatalf("ingest %d: %v", index, err)
		}
	}
	results, err := service.Search("default", "document", 0, MetadataFilters{}, "chunk")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 5 {
		t.Fatalf("default top k: got %d want 5", len(results))
	}
}
