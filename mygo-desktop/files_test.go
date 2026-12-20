package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAttachmentsAreRecheckedBeforeSending(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "附件.txt")
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	files := Files{}
	stats := files.Stat([]string{dir, file})
	if len(stats) != 2 || stats[0].OK || !stats[1].OK || stats[1].Name != "附件.txt" || stats[1].Size != 4 {
		t.Fatalf("unexpected files: %+v", stats)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if files.Stat([]string{file})[0].OK {
		t.Fatal("missing file accepted")
	}
}
