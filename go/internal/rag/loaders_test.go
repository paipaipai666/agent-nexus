package rag

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDocumentFormats(t *testing.T) {
	directory := t.TempDir()
	htmlPath := filepath.Join(directory, "doc.html")
	if err := os.WriteFile(htmlPath, []byte("<h1>Title</h1><p>Hello &amp; world</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, format, _, err := LoadDocument(htmlPath)
	if err != nil || format != "html" || !strings.Contains(text, "Hello & world") {
		t.Fatalf("html: %q %q %v", text, format, err)
	}

	docxPath := filepath.Join(directory, "doc.docx")
	file, err := os.Create(docxPath)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, _ := archive.Create("word/document.xml")
	_, _ = entry.Write([]byte(`<w:document><w:body><w:p><w:r><w:t>Hello</w:t></w:r></w:p><w:p><w:r><w:t>World</w:t></w:r></w:p></w:body></w:document>`))
	_ = archive.Close()
	_ = file.Close()
	text, format, _, err = LoadDocument(docxPath)
	if err != nil || format != "docx" || text != "Hello\nWorld" {
		t.Fatalf("docx: %q %q %v", text, format, err)
	}

	pdfPath := filepath.Join(directory, "doc.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4\n1 0 obj\n<<>>\nstream\nBT (Hello PDF) Tj ET\nendstream\nendobj\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, format, _, err = LoadDocument(pdfPath)
	if err != nil || format != "pdf" || !strings.Contains(text, "Hello PDF") {
		t.Fatalf("pdf: %q %q %v", text, format, err)
	}
}
