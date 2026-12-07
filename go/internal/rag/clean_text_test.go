package rag

import (
	"strings"
	"testing"
)

func TestCleanTextPort(t *testing.T) {
	input := "０１２３ Hello\r\n\r\n\r\nworld\x00\n\n\n测试\n下一行"
	cleaned := CleanText(input)
	if strings.Contains(cleaned, "０") || strings.Contains(cleaned, "\x00") {
		t.Fatalf("normalization failed: %q", cleaned)
	}
	if strings.Contains(cleaned, "\n\n\n") {
		t.Fatalf("blank lines not collapsed: %q", cleaned)
	}
	if !strings.Contains(cleaned, "0123 Hello") {
		t.Fatalf("fullwidth digits not normalized: %q", cleaned)
	}
	if !strings.Contains(cleaned, "测试下一行") {
		t.Fatalf("wide newline not joined: %q", cleaned)
	}
	if CleanText("   ") != "" {
		t.Fatal("whitespace-only text not emptied")
	}
	if CleanText("a") != "" {
		t.Fatalf("short ASCII line should drop: %q", CleanText("a"))
	}
}
