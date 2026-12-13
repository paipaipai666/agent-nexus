package store

import (
	"strings"
	"testing"
)

func TestSessionPreviewTracksVisibleCheckpoint(t *testing.T) {
	s, workspace := openPortMemory(t)
	m := newPortVersionManager(t, s, "timeline", workspace)
	checkPreview := func(want string) {
		t.Helper()
		recent, err := s.FindRecentSessions(workspace, 5, "", 0)
		if err != nil || len(recent) != 1 || recent[0].Preview != want {
			t.Errorf("want preview %q, got %v, err %v", want, recent, err)
		}
	}
	save := func(question, id string) {
		t.Helper()
		if err := m.SaveTurn(question, "answer", CompletedTurn{RunID: id}); err != nil {
			t.Fatal(err)
		}
	}
	first := strings.Repeat("题", 101)
	save(first, "first")
	head, err := m.ListCheckpoints(1)
	if err != nil || len(head) != 1 {
		t.Fatal(head, err)
	}
	save("second", "second")
	save("third", "third")
	checkPreview("third")
	if _, err = m.Undo(); err != nil {
		t.Fatal(err)
	}
	checkPreview("second")
	if _, err = m.Redo(); err != nil {
		t.Fatal(err)
	}
	checkPreview("third")
	if _, err = m.Jump(head[0]["id"].(string)); err != nil {
		t.Fatal(err)
	}
	checkPreview(strings.Repeat("题", 100) + "...")
	save("branch", "branch")
	old, err := s.FindRecentSessions(workspace, 5, "third", 0)
	if err != nil || len(old) != 1 || old[0].Preview != "branch" {
		t.Errorf("archived checkpoint search returned %v, err %v", old, err)
	}
	if err := m.Reset(); err != nil {
		t.Fatal(err)
	}
	recent, err := s.FindRecentSessions(workspace, 5, "", 0)
	if err != nil || len(recent) != 0 {
		t.Errorf("reset left stale preview %v, err %v", recent, err)
	}
}

func TestUndoRollsBackRedoOnHeadFailure(t *testing.T) {
	s, w := openPortMemory(t)
	m := newPortVersionManager(t, s, "tx", w)
	if _, err := m.Commit("a", "a", 0); err != nil {
		t.Fatal(err)
	}
	second, err := m.Commit("b", "b", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("CREATE TEMP TRIGGER head_fault BEFORE UPDATE OF head_checkpoint_id ON conversation_sessions BEGIN SELECT RAISE(ABORT,'head fault'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Undo(); err == nil {
		t.Fatal("undo ignored an update failure")
	}
	head, err := m.head()
	if err != nil || head != second {
		t.Fatal("head changed on error", err)
	}
	redo, err := m.redoIDs()
	if err != nil || len(redo) != 0 {
		t.Fatal("redo changed on failed undo", len(redo), err)
	}
}
