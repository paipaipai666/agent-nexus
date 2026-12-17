package memory

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/store"
)

func TestExtractionKeepsSubmittingTurn(t *testing.T) {
	s, ltm := openPortLongTerm(t)
	m := NewManager(nil, "session", "", NewShortTerm(50, 0, ""), ltm, &fakeCompleter{response: `{"preference":["用户喜欢简洁回答"]}`})
	defer m.Close()
	m.SetRunID("first")
	future := m.ConcludeAsync("记住我喜欢简洁回答", "好的", true)
	m.SetRunID("second")
	future.Wait()
	var run string
	if err := s.DB.QueryRow(`SELECT json_extract(metadata_json,'$.run_id') FROM long_term_memories WHERE session_id='session'`).Scan(&run); err != nil || run != "first" {
		t.Fatalf("origin: %q %v", run, err)
	}
}

func TestOpeningOldMemoryKeepsNotesInactive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`CREATE TABLE schema_versions (version INTEGER); INSERT INTO schema_versions VALUES(4);
 CREATE TABLE long_term_memories(id INTEGER PRIMARY KEY AUTOINCREMENT,session_id TEXT NOT NULL,category TEXT,content TEXT,importance REAL,metadata_json TEXT,last_accessed_at TEXT,superseded_by INTEGER,created_at TEXT);
 INSERT INTO long_term_memories(session_id,category,content) VALUES('unknown','preference','legacy value')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := store.OpenMemory(path)
		if err != nil {
			t.Fatal(err)
		}
		var records, active int
		err = s.DB.QueryRow(`SELECT (SELECT count(*) FROM long_term_memories WHERE content='legacy value'), (SELECT count(*) FROM active_preferences)`).Scan(&records, &active)
		s.Close()
		if err != nil || records != 1 || active != 0 {
			t.Fatalf("upgrade %d %d %v", records, active, err)
		}
	}
}

func TestUnavailableProjectReported(t *testing.T) {
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, projectDirName, "state.md"), 0700); err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil, "s", workspace, nil, nil, nil)
	defer m.Close()
	if !m.ForTurn(t.Context()).Usage.Unavailable {
		t.Fatal("missing degradation status")
	}
}

func TestPreferenceQueryCancelledAndProjectFallback(t *testing.T) {
	s, _ := openPortLongTerm(t)
	workspace := t.TempDir()
	m := NewManager(nil, "s", workspace, NewShortTerm(50, 0, ""), nil, nil)
	defer m.Close()
	m.Preferences = NewPreferences(s.DB, s.Reader(), workspace)
	if _, err := m.Project.AddEntry("decision", "use local fallback", ""); err != nil {
		t.Fatal(err)
	}
	conn, err := s.Reader().Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	turn := m.ForTurn(ctx)
	if ctx.Err() != nil || !turn.Usage.Unavailable || turn.Private != "" || !strings.Contains(turn.Project, "local fallback") {
		t.Fatalf("degrade: %+v %v", turn, ctx.Err())
	}
}

func TestPreferenceProposalRequiresConfirmationOnce(t *testing.T) {
	s, ltm := openPortLongTerm(t)
	workspace, err := store.NormalizeWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := NewPreferences(s.DB, s.Reader(), workspace)
	if _, err := store.NewVersionManager(s, "s", workspace, ""); err != nil {
		t.Fatal(err)
	}
	id, err := ltm.SaveText("s", "default concise replies", "preference", 0.9, nil)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := p.Propose("workspace", "reply.style", id)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := p.List(t.Context()); err != nil || len(rows) != 0 {
		t.Fatalf("premature activation %v %v", rows, err)
	}
	if _, err := NewPreferences(s.DB, s.Reader(), t.TempDir()).Approve(pending); err == nil {
		t.Fatal("approval in wrong workspace")
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := p.Approve(pending); results <- err }()
	}
	if (<-results == nil) == (<-results == nil) {
		t.Fatal("expected exactly one approval")
	}
	rows, err := p.List(t.Context())
	if err != nil || len(rows) != 1 || rows[0].SourceID != id {
		t.Fatalf("approval: %v %v", rows, err)
	}
	if err := ltm.Delete(id); err != nil {
		t.Fatal(err)
	}
	if rows, err := p.List(t.Context()); err != nil || len(rows) != 0 {
		t.Fatalf("deleted source still active: %v %v", rows, err)
	}
}

func TestConfirmedPreferencesHaveScopeRevisionAndCapacity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	a, b := t.TempDir(), t.TempDir()
	open := func() *store.MemoryStore {
		s, err := store.OpenMemory(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	s := open()
	prefs := NewPreferences(s.DB, s.Reader(), a)
	put := func(scope, key, body, rev string) Preference {
		t.Helper()
		v, err := prefs.Set(Preference{Scope: scope, Key: key, Body: body, Revision: rev})
		if err != nil || v.Revision == "" {
			t.Fatalf("set: %+v %v", v, err)
		}
		return v
	}
	lang := put("user", "reply.language", "默认中文", "")
	put("workspace", "reply.language", "仅项目 A 用英文", "")
	s.Close()
	s = open()
	prefs = NewPreferences(s.DB, s.Reader(), a)
	got, err := prefs.List(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("restart: %+v %v", got, err)
	}
	other, err := NewPreferences(s.DB, s.Reader(), b).List(context.Background())
	if err != nil || len(other) != 1 || other[0].Body != "默认中文" {
		t.Fatalf("workspace B: %+v %v", other, err)
	}
	newLang := put("user", "reply.language", "默认法语", lang.Revision)
	if err := prefs.Remove(lang); err == nil {
		t.Fatal("stale removal")
	}
	if err := prefs.Remove(newLang); err != nil {
		t.Fatal(err)
	}
	put("user", "reply.language", "默认中文", "")
	if _, err := prefs.Set(newLang); err == nil {
		t.Fatal("stale update after recreation")
	}
	for i := 1; i < 6; i++ {
		put("user", fmt.Sprint("key", i), "ok", "")
	}
	if _, err := prefs.Set(Preference{Scope: "user", Key: "extra", Body: "overflow"}); err == nil {
		t.Fatal("overflow")
	}
	for _, body := range []string{strings.Repeat("中", 43), "abc@example.org", "line\nbreak", "  "} {
		if _, err := prefs.Set(Preference{Scope: "workspace", Key: "new", Body: body}); err == nil {
			t.Errorf("accepted %q", body)
		}
	}
	ltm, _ := NewLongTerm(s.DB, 100, 90)
	if err := ltm.ClearAll(); err != nil {
		t.Fatal(err)
	}
	if rows, err := prefs.List(context.Background()); err != nil || len(rows) != 0 {
		t.Fatalf("clear: %v %v", rows, err)
	}
}
