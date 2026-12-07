package rag

import "testing"

func TestMakeSourceIDDeterministic(t *testing.T) {
	first := makeSourceID("docs/Guide.md")
	second := makeSourceID("docs\\Guide.md")
	if first != second {
		t.Fatalf("source ids differ: %s vs %s", first, second)
	}
	if len(first) < 4 || first[:4] != "src_" {
		t.Fatalf("unexpected source id prefix: %s", first)
	}
}

func TestMakeDocumentVersionDependsOnContent(t *testing.T) {
	sourceID := makeSourceID("docs/guide.md")
	first := makeDocumentVersion(sourceID, "hello", nil)
	second := makeDocumentVersion(sourceID, "hello", nil)
	third := makeDocumentVersion(sourceID, "hello world", nil)
	if first != second {
		t.Fatalf("versions should match: %s vs %s", first, second)
	}
	if first == third {
		t.Fatal("version should change with content")
	}
	if first[:4] != "doc_" {
		t.Fatalf("unexpected document version prefix: %s", first)
	}
}

func TestMakeChunkIDDependsOnVersionAndIndex(t *testing.T) {
	sourceID := makeSourceID("docs/guide.md")
	version := makeDocumentVersion(sourceID, "body", nil)
	first := makeChunkID(version, 0, "chunk text", nil)
	second := makeChunkID(version, 0, "chunk text", nil)
	third := makeChunkID(version, 1, "chunk text", nil)
	if first != second {
		t.Fatalf("chunk ids should match: %s vs %s", first, second)
	}
	if first == third {
		t.Fatal("chunk id should change with index")
	}
	if first[:6] != "chunk_" {
		t.Fatalf("unexpected chunk id prefix: %s", first)
	}
}
