package main

import (
	"github.com/syndtr/goleveldb/leveldb"
	"os"
	"path/filepath"
	"testing"
)

func TestProfileUpgrade(t *testing.T) {
	base := t.TempDir()
	old := filepath.Join(base, "agentnexus-desktop")
	if err := os.MkdirAll(old, 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"workspace":"example"}`)
	if err := os.WriteFile(filepath.Join(old, "workspace.json"), original, 0600); err != nil {
		t.Fatal(err)
	}
	user := t.TempDir()
	p, err := resolveProfile(base, user, "", "")
	if err != nil || p.home != filepath.Join(user, ".agentnexus") || p.legacy != old || p.ui == old {
		t.Fatalf("unexpected profile %+v: %v", p, err)
	}
	projects := Projects{file: filepath.Join(p.ui, "workspace.json")}
	s, err := projects.List()
	if err != nil || len(s.Projects) != 1 || s.LastProject != "example" {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err = projects.Remove("example"); err != nil {
		t.Fatal(err)
	}
	if _, err = resolveProfile(base, user, "", ""); err != nil {
		t.Fatal(err)
	}
	if s, err = projects.List(); err != nil || len(s.Projects) != 0 {
		t.Fatal("imported twice")
	}
	if b, err := os.ReadFile(filepath.Join(old, "workspace.json")); err != nil || string(b) != string(original) {
		t.Fatal("changed legacy file")
	}
	isolated := t.TempDir()
	if p, err = resolveProfile(base, user, isolated, old); err != nil || p.home != isolated || p.ui != isolated || p.legacy != "" {
		t.Fatal("profile escaped isolation")
	}
	if _, err := resolveProfile(base, user, "relative", ""); err == nil {
		t.Fatal("relative profile")
	}
}

func TestLegacyStorage(t *testing.T) {
	dir := t.TempDir()
	db, err := leveldb.OpenFile(filepath.Join(dir, "Local Storage", "leveldb"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"_file://\x00\x01agentnexus-theme": "\x01light", "_file://\x00\x01agentnexus.chat-drafts.v1": "\x00\x2d\x4e\x87\x65", "_file://\x00\x01password": "\x01other", "_https://example.com\x00\x01agentnexus-sidebar": "\x01collapsed"} {
		if err := db.Put([]byte(key), []byte(value), nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	values, err := readLegacyStorage(dir)
	if err != nil || len(values) != 2 || values["agentnexus-theme"] != "light" || values["agentnexus.chat-drafts.v1"] != "中文" {
		t.Fatalf("%v %v", values, err)
	}
}
