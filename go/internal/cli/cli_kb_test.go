package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"agentnexus/internal/rag"
)

func seedKnowledge(t *testing.T, document rag.Document, chunks []rag.Chunk) {
	t.Helper()
	service, closeFn, err := openRAG()
	if err != nil {
		t.Fatalf("open rag: %v", err)
	}
	defer closeFn()
	kb, err := service.Catalog.EnsureKnowledgeBase("default", "kb_", "default")
	if err != nil {
		t.Fatalf("ensure kb: %v", err)
	}
	if document.SourceID == "" {
		document.SourceID = "src_seed"
	}
	if document.DocumentVersion == "" {
		document.DocumentVersion = "v1"
	}
	if document.RawText == "" {
		document.RawText = document.Content
	}
	if document.Metadata == nil {
		document.Metadata = map[string]any{}
	}
	if document.Sections == nil {
		document.Sections = []any{}
	}
	document.KBID = kb.KBID
	if err := service.Catalog.UpsertDocument(document); err != nil {
		t.Fatalf("upsert document: %v", err)
	}
	for index := range chunks {
		chunks[index].KBID = kb.KBID
		chunks[index].DocumentID = document.DocumentID
		chunks[index].DocumentVersion = document.DocumentVersion
		if chunks[index].SparseText == "" {
			chunks[index].SparseText = chunks[index].Text
		}
		if chunks[index].IndexedText == "" {
			chunks[index].IndexedText = chunks[index].Text
		}
		if chunks[index].Metadata == nil {
			chunks[index].Metadata = map[string]any{}
		}
	}
	if err := service.Catalog.UpsertChunks(chunks); err != nil {
		t.Fatalf("upsert chunks: %v", err)
	}
}

func TestKBAddPathNotFound(t *testing.T) {
	home := setHome(t)
	out, err := runCLI(t, "kb", "add", filepath.Join(home, "missing"))
	if err != nil {
		t.Fatalf("kb add: %v", err)
	}
	if !strings.Contains(out, "Path not found") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestKBAddFile(t *testing.T) {
	home := setHome(t)
	path := filepath.Join(home, "test.md")
	if err := os.WriteFile(path, []byte("# Test\n\nHello world\n"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	out, err := runCLI(t, "kb", "add", path)
	if err != nil {
		t.Fatalf("kb add: %v", err)
	}
	if !strings.Contains(out, "test.md") || !strings.Contains(out, "(1 chunks)") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	if !strings.Contains(out, "Knowledge base has 1 chunks") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestKBAddDirectory(t *testing.T) {
	home := setHome(t)
	docs := filepath.Join(home, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, name := range []string{"a.md", "b.md"} {
		if err := os.WriteFile(filepath.Join(docs, name), []byte("# "+name+"\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	out, err := runCLI(t, "kb", "add", docs)
	if err != nil {
		t.Fatalf("kb add: %v", err)
	}
	for _, needle := range []string{"a.md", "b.md", "Knowledge base has 2 chunks"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("output missing %q:\n%s", needle, out)
		}
	}
}

func TestKBAddExtendedFormats(t *testing.T) {
	home := setHome(t)
	docs := filepath.Join(home, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(docs, "a.html"), []byte("<h1>A</h1>"), 0o644); err != nil {
		t.Fatalf("write html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(docs, "b.json"), []byte(`{"name": "B"}`), 0o644); err != nil {
		t.Fatalf("write json: %v", err)
	}
	out, err := runCLI(t, "kb", "add", docs)
	if err != nil {
		t.Fatalf("kb add: %v", err)
	}
	if !strings.Contains(out, "a.html") || !strings.Contains(out, "b.json") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestKBListNoData(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "kb", "list")
	if err != nil {
		t.Fatalf("kb list: %v", err)
	}
	if !strings.Contains(out, "知识库: 0 个文档块") || !strings.Contains(out, "Documents: 0") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestKBListWithData(t *testing.T) {
	setHome(t)
	chunks := make([]rag.Chunk, 0, 5)
	for index := range 5 {
		chunks = append(chunks, rag.Chunk{
			ChunkID: "chunk_" + strconv.Itoa(index), ChunkIndex: index,
			Text: "chunk body", RawText: "chunk body", IndexedText: "chunk body", SparseText: "chunk body",
			Metadata: map[string]any{"source_uri": "docs/guide.md"},
		})
	}
	seedKnowledge(t, rag.Document{
		DocumentID: "doc_guide", SourceURI: "docs/guide.md", Content: "chunk body",
	}, chunks)
	out, err := runCLI(t, "kb", "list")
	if err != nil {
		t.Fatalf("kb list: %v", err)
	}
	if !strings.Contains(out, "5 个文档块") || !strings.Contains(out, "Documents: 1") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestKBSearchEmpty(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "kb", "search", "test")
	if err != nil {
		t.Fatalf("kb search: %v", err)
	}
	if !strings.Contains(out, "Knowledge base is empty") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestKBSearchOutputsRankedResults(t *testing.T) {
	setHome(t)
	text := "## 检索\n\nBM25 文本检索"
	seedKnowledge(t, rag.Document{
		DocumentID: "doc_support", SourceURI: "docs/support.md", Content: text,
	}, []rag.Chunk{{
		ChunkID: "chunk_support", ChunkIndex: 0, Text: text, RawText: text, IndexedText: text, SparseText: text,
		Metadata: map[string]any{"source_uri": "docs/support.md", "section_title": "检索"},
	}})
	out, err := runCLI(t, "kb", "search", "BM25 文本检索", "--top-k", "3")
	if err != nil {
		t.Fatalf("kb search: %v", err)
	}
	for _, needle := range []string{"[1]", "docs/support.md", "检索", "BM25 文本检索"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("output missing %q:\n%s", needle, out)
		}
	}
}

func TestKBSearchStructuralFilters(t *testing.T) {
	setHome(t)
	page := 2
	seedKnowledge(t, rag.Document{
		DocumentID: "doc_code", SourceURI: "docs/support.md", Content: "架构 代码 sample",
	}, []rag.Chunk{{
		ChunkID: "chunk_code", ChunkIndex: 0, Text: "架构 代码 sample", RawText: "架构 代码 sample",
		IndexedText: "架构 代码 sample", SparseText: "架构 代码 sample", PageNumber: &page,
		Metadata: map[string]any{
			"source_uri": "docs/support.md", "format": "md", "section_title": "检索",
			"block_type": "code", "has_code": true, "has_list": false,
		},
	}})
	seedKnowledge(t, rag.Document{
		DocumentID: "doc_docs", SourceURI: "docs/other.md", Content: "架构 文档 other",
	}, []rag.Chunk{{
		ChunkID: "chunk_docs", ChunkIndex: 0, Text: "架构 文档 other", RawText: "架构 文档 other",
		IndexedText: "架构 文档 other", SparseText: "架构 文档 other",
		Metadata: map[string]any{
			"source_uri": "docs/other.md", "format": "txt", "section_title": "Other",
			"block_type": "paragraph", "has_code": false, "has_list": true,
		},
	}})
	cases := []struct {
		name  string
		flags []string
	}{
		{"source", []string{"--source", "docs/support.md"}},
		{"format", []string{"--format", "md"}},
		{"section", []string{"--section", "检索"}},
		{"page", []string{"--page", "2"}},
		{"block type", []string{"--block-type", "code"}},
		{"has code", []string{"--has-code"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			args := append([]string{"kb", "search", "架构", "--top-k", "5"}, testCase.flags...)
			out, err := runCLI(t, args...)
			if err != nil {
				t.Fatalf("kb search: %v", err)
			}
			if !strings.Contains(out, "架构 代码 sample") {
				t.Fatalf("matching chunk missing:\n%s", out)
			}
			if strings.Contains(out, "架构 文档 other") {
				t.Fatalf("filtered chunk present:\n%s", out)
			}
		})
	}
}

func TestKBSearchExpandsContext(t *testing.T) {
	setHome(t)
	seedKnowledge(t, rag.Document{
		DocumentID: "doc_context", SourceURI: "docs/guide.md", Content: "前言核心答案后续补充",
	}, []rag.Chunk{
		{
			ChunkID: "chunk_before", ChunkIndex: 0, Text: "无关内容甲", RawText: "无关内容甲",
			IndexedText: "无关内容甲", SparseText: "无关内容甲",
			Metadata: map[string]any{"source_uri": "docs/guide.md"},
		},
		{
			ChunkID: "chunk_core", ChunkIndex: 1, Text: "核心答案", RawText: "核心答案",
			IndexedText: "核心答案", SparseText: "核心答案",
			Metadata: map[string]any{"source_uri": "docs/guide.md"},
		},
		{
			ChunkID: "chunk_after", ChunkIndex: 2, Text: "无关内容乙", RawText: "无关内容乙",
			IndexedText: "无关内容乙", SparseText: "无关内容乙",
			Metadata: map[string]any{"source_uri": "docs/guide.md"},
		},
	})
	out, err := runCLI(t, "kb", "search", "核心答案", "--top-k", "1")
	if err != nil {
		t.Fatalf("kb search: %v", err)
	}
	for _, needle := range []string{"无关内容甲", "核心答案", "无关内容乙"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("section view missing %q:\n%s", needle, out)
		}
	}
	chunkOut, err := runCLI(t, "kb", "search", "核心答案", "--top-k", "1", "--view", "chunk")
	if err != nil {
		t.Fatalf("kb search chunk view: %v", err)
	}
	if !strings.Contains(chunkOut, "核心答案") {
		t.Fatalf("chunk view missing anchor:\n%s", chunkOut)
	}
	if strings.Contains(chunkOut, "无关内容甲") || strings.Contains(chunkOut, "无关内容乙") {
		t.Fatalf("chunk view expanded context:\n%s", chunkOut)
	}
}

func TestKBPersistReplacesPreviousVersions(t *testing.T) {
	home := setHome(t)
	path := filepath.Join(home, "guide.md")
	if err := os.WriteFile(path, []byte("# Guide\n\nOld body\n"), 0o644); err != nil {
		t.Fatalf("write old: %v", err)
	}
	service, closeFn, err := openRAG()
	if err != nil {
		t.Fatalf("open rag: %v", err)
	}
	defer closeFn()
	if _, _, err := service.IngestFile("default", path); err != nil {
		t.Fatalf("ingest old: %v", err)
	}
	if err := os.WriteFile(path, []byte("# Guide\n\nNew body\n"), 0o644); err != nil {
		t.Fatalf("write new: %v", err)
	}
	if _, _, err := service.IngestFile("default", path); err != nil {
		t.Fatalf("ingest new: %v", err)
	}
	kb, err := service.Catalog.GetKnowledgeBase("default")
	if err != nil || kb == nil {
		t.Fatalf("get kb: %v", err)
	}
	documents, err := service.Catalog.ListDocuments(kb.KBID)
	if err != nil {
		t.Fatalf("list documents: %v", err)
	}
	if len(documents) != 1 {
		t.Fatalf("documents = %d", len(documents))
	}
	if documents[0].RawText != "# Guide\n\nNew body\n" {
		t.Fatalf("raw text = %q", documents[0].RawText)
	}
}
