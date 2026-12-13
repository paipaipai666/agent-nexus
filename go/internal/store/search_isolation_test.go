package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestSearchRemainsAvailableWithWriterInUse(t *testing.T) {
	s, w := openPortMemory(t)
	m := newPortVersionManager(t, s, "s", w)
	if err := m.AppendMessage("user", "Foo中文%_bar"); err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	done := make(chan error, 1)
	go func() {
		for _, q := range []string{"foo中文", "中文%_", "%_BAR", "%xxx", "F_o"} {
			rows, e := s.FindRecentSessions(w, 5, q, 0)
			matches := q != "%xxx" && q != "F_o"
			if e != nil || matches != (len(rows) == 1) {
				done <- fmt.Errorf("search %q returned %d rows: %v", q, len(rows), e)
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(500 * time.Millisecond):
		tx.Rollback()
		<-done
		t.Fatal("search waited for the main connection")
	}
}

func TestSearchFindsLiteralTextAfterNUL(t *testing.T) {
	s, workspace := openPortMemory(t)
	m := newPortVersionManager(t, s, "messages", workspace)
	if err := m.AppendMessage("user", "before\x00中A%_\\B"); err != nil {
		t.Fatal(err)
	}
	cp := newPortVersionManager(t, s, "checkpoints", workspace)
	if _, err := cp.Commit("before\x00Question", "before\x00Answer", 0); err != nil {
		t.Fatal(err)
	}
	newPortVersionManager(t, s, "preview", workspace)
	if err := s.UpdateSessionPreview("preview", "before\x00Preview"); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"中a%_\\b": "messages", "re\x00中": "messages", "a%z": "",
		"中": "messages", "\x00中": "messages", "%_\\": "messages",
		"question": "checkpoints", "anSwEr": "checkpoints", "preVIEW": "preview",
	} {
		rows, err := s.FindRecentSessions(workspace, 5, query, 0)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && len(rows) == 0 {
			continue
		}
		if len(rows) != 1 || rows[0].SessionID != want {
			t.Errorf("query %q returned %v, want %q", query, rows, want)
		}
	}
}

func TestSearchReadsLegacyPreviewWithoutPersistingIt(t *testing.T) {
	s, workspace := openPortMemory(t)
	m := newPortVersionManager(t, s, "legacy", workspace)
	if _, err := m.Commit("", "older answer", 0); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateSessionPreview("legacy", ""); err != nil {
		t.Fatal(err)
	}
	sessions, err := s.FindRecentSessions(workspace, 1, "answer", 0)
	if err != nil || len(sessions) != 1 || sessions[0].Preview != "older answer" {
		t.Fatalf("preview fallback %v, err %v", sessions, err)
	}
	var preview string
	if err := s.DB.QueryRow("SELECT preview FROM conversation_sessions WHERE session_id='legacy'").Scan(&preview); err != nil || preview != "" {
		t.Fatalf("preview %q after read, err %v", preview, err)
	}
}

func TestScopedRecoveryNeverUsesAnotherSession(t *testing.T) {
	db, _ := openPortMemory(t)
	for _, sid := range []string{"a", "b"} {
		if err := db.RecordEvent(sid, "same", -2, "run_recovery", map[string]any{"session_id": sid}, 0); err != nil {
			t.Fatal(err)
		}
	}
	if got := db.LatestRunRecovery("a"); got["session_id"] != "a" {
		t.Fatalf("cross-session recovery %v", got)
	}
}

func TestSearchConnectionQueryOnlyAndCancellation(t *testing.T) {
	s, w := openPortMemory(t)
	var readOnly, busy int
	if err := s.search.QueryRow("PRAGMA query_only").Scan(&readOnly); err != nil || readOnly != 1 {
		t.Errorf("query_only=%d err=%v", readOnly, err)
	}
	if err := s.search.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil || busy != 5000 {
		t.Errorf("busy_timeout=%d err=%v", busy, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.FindRecentSessionsContext(ctx, w, 5, "search", 0); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled search: %v", err)
	}
	mem, err := OpenMemory(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	m := newPortVersionManager(t, mem, "temporary", w)
	if err := m.AppendMessage("user", "unique abc"); err != nil {
		t.Fatal(err)
	}
	if rows, err := mem.FindRecentSessions(w, 5, "abc", 0); err != nil || len(rows) != 1 {
		t.Fatal("in-memory search", len(rows), err)
	}
}
