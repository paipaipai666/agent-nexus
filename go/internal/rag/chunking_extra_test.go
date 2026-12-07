package rag

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestChunkTextEmptyReturnsEmpty(t *testing.T) {
	for _, input := range []string{"", "   ", "\n\n\t"} {
		for _, strategy := range []string{"fixed", "recursive", "semantic"} {
			if got := ChunkText(input, strategy, 100, 0); len(got) != 0 {
				t.Fatalf("%s %q: want empty, got %#v", strategy, input, got)
			}
		}
	}
}

func TestChunkTextFixedSmallText(t *testing.T) {
	got := ChunkText("hello world", "fixed", 100, 0)
	if len(got) != 1 || got[0] != "hello world" {
		t.Fatalf("want single chunk, got %#v", got)
	}
}

func TestChunkTextFixedSplitsLongText(t *testing.T) {
	text := strings.Repeat("a", 1000)
	chunks := ChunkText(text, "fixed", 100, 10)
	if len(chunks) <= 1 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	for _, chunk := range chunks {
		if utf8.RuneCountInString(chunk) > 100 {
			t.Fatalf("chunk longer than limit: %d", utf8.RuneCountInString(chunk))
		}
	}
}

func TestChunkTextRecursiveReturnsChunks(t *testing.T) {
	chunks := ChunkText(strings.Repeat("word ", 500), "recursive", 100, 10)
	if len(chunks) < 1 {
		t.Fatal("expected chunks")
	}
	for _, chunk := range chunks {
		if strings.TrimSpace(chunk) == "" {
			t.Fatalf("blank chunk in %#v", chunks)
		}
	}
}

func TestChunkTextSemanticReturnsChunks(t *testing.T) {
	chunks := ChunkText("Paragraph one.\n\nParagraph two.\n\nParagraph three.", "semantic", 50, 0)
	if len(chunks) < 1 {
		t.Fatal("expected chunks")
	}
}

func TestChunkTextSemanticPreservesCodeBlock(t *testing.T) {
	text := "# Title\n\nIntro text.\n\n```python\nprint('hello')\nprint('world')\n```\n\nTail text."
	chunks := ChunkText(text, "semantic", 60, 0)
	found := false
	for _, chunk := range chunks {
		if strings.Contains(chunk, "```python") && strings.Contains(chunk, "print('world')") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("code block was split: %#v", chunks)
	}
}

func TestFixedWindowSplitCases(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		size    int
		overlap int
		want    int
	}{
		{"shorter than chunk", "hello", 100, 0, 1},
		{"whitespace only", "   ", 100, 0, 0},
		{"empty", "", 100, 0, 0},
		{"exact windows", strings.Repeat("a", 300), 100, 0, 3},
		{"overlapping windows", strings.Repeat("a", 300), 100, 20, 4},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := fixedWindowSplit(testCase.text, testCase.size, testCase.overlap)
			if len(got) != testCase.want {
				t.Fatalf("want %d chunks, got %d: %#v", testCase.want, len(got), got)
			}
		})
	}
}

func TestSemanticBlocksGrouping(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "heading keeps following body",
			text: "# Title\nLine 1\nLine 2\n\nNext paragraph",
			want: "# Title\nLine 1\nLine 2",
		},
		{
			name: "list items grouped",
			text: "- item one\n- item two\n  continuation\n\nParagraph",
			want: "- item one\n- item two\n  continuation",
		},
		{
			name: "code fence single block",
			text: "```python\nprint('hello')\nprint('world')\n```\n\nAfter",
			want: "```python\nprint('hello')\nprint('world')\n```",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			blocks := semanticBlocks(testCase.text)
			if len(blocks) == 0 || blocks[0] != testCase.want {
				t.Fatalf("want first block %q, got %#v", testCase.want, blocks)
			}
		})
	}
}

func TestApplyStructureMetadataDetectsBlockType(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		blockType string
		hasCode   bool
		hasList   bool
		depth     int
	}{
		{"code", "```python\nprint('x')\n```", "code", true, false, 0},
		{"list", "- item one\n- item two", "list", false, true, 0},
		{"heading", "# Title\nBody", "heading", false, false, 1},
		{"deep heading", "### Title\nBody", "heading", false, false, 3},
		{"paragraph", "plain paragraph", "paragraph", false, false, 0},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			metadata := map[string]any{}
			applyStructureMetadata(metadata, testCase.text)
			if metadata["block_type"] != testCase.blockType {
				t.Fatalf("block_type: got %v want %s", metadata["block_type"], testCase.blockType)
			}
			if metadata["has_code"] != testCase.hasCode {
				t.Fatalf("has_code: got %v want %v", metadata["has_code"], testCase.hasCode)
			}
			if metadata["has_list"] != testCase.hasList {
				t.Fatalf("has_list: got %v want %v", metadata["has_list"], testCase.hasList)
			}
			if metadata["heading_depth"] != testCase.depth {
				t.Fatalf("heading_depth: got %v want %d", metadata["heading_depth"], testCase.depth)
			}
			if metadata["source_uri"] != "" {
				t.Fatalf("source_uri default: got %v", metadata["source_uri"])
			}
		})
	}
}

func TestChunkDocumentStructureMetadata(t *testing.T) {
	document := Document{
		DocumentID:      "doc_v1",
		KBID:            "kb_test",
		DocumentVersion: "doc_v1",
		RawText:         "# H1\n\nbody text",
		Metadata:        map[string]any{},
	}
	chunks := ChunkDocument(document, "fixed", 500, 0)
	if len(chunks) != 1 {
		t.Fatalf("want one chunk, got %d", len(chunks))
	}
	chunk := chunks[0]
	if chunk.Metadata["block_type"] != "heading" {
		t.Fatalf("block_type: got %v", chunk.Metadata["block_type"])
	}
	if chunk.Metadata["heading_depth"] != 1 {
		t.Fatalf("heading_depth: got %v", chunk.Metadata["heading_depth"])
	}
	if chunk.Metadata["has_code"] != false || chunk.Metadata["has_list"] != false {
		t.Fatalf("unexpected flags: %#v", chunk.Metadata)
	}
	if chunk.SectionIndex == nil || *chunk.SectionIndex != 0 {
		t.Fatalf("section index: %v", chunk.SectionIndex)
	}
	if chunk.DocumentID != "doc_v1" || chunk.KBID != "kb_test" {
		t.Fatalf("document identity not propagated: %#v", chunk)
	}
}

func TestChunkDocumentEmitsStructureFlags(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		blockType string
		hasCode   bool
		hasList   bool
	}{
		{"code", "```python\nprint('hi')\n```", "code", true, false},
		{"list", "- item one\n- item two", "list", false, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			document := Document{
				DocumentID:      "doc_" + testCase.name,
				DocumentVersion: "doc_" + testCase.name,
				RawText:         testCase.text,
				Metadata:        map[string]any{},
			}
			chunks := ChunkDocument(document, "fixed", 500, 0)
			if len(chunks) != 1 {
				t.Fatalf("want one chunk, got %d", len(chunks))
			}
			if chunks[0].Metadata["block_type"] != testCase.blockType ||
				chunks[0].Metadata["has_code"] != testCase.hasCode ||
				chunks[0].Metadata["has_list"] != testCase.hasList {
				t.Fatalf("metadata: %#v", chunks[0].Metadata)
			}
		})
	}
}

func TestChunkDocumentFallsBackToContent(t *testing.T) {
	document := Document{
		DocumentID:      "doc_txt",
		DocumentVersion: "doc_txt",
		Content:         "plain text body here",
		Metadata:        map[string]any{},
	}
	chunks := ChunkDocument(document, "fixed", 500, 0)
	if len(chunks) != 1 || chunks[0].Text != "plain text body here" {
		t.Fatalf("want content fallback chunk, got %#v", chunks)
	}
}

func TestChunkDocumentEmptyReturnsNoChunks(t *testing.T) {
	document := Document{DocumentID: "doc_empty", DocumentVersion: "doc_empty"}
	if chunks := ChunkDocument(document, "fixed", 500, 0); len(chunks) != 0 {
		t.Fatalf("want no chunks, got %#v", chunks)
	}
}
