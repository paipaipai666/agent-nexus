package integration

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/server"
)

func TestVersionChangesReturnConflictWhileRunning(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.New(r, "127.0.0.1", 0, "").Handler())
	defer api.Close()
	checked := false
	run := s.RunTurn(t.Context(), "active", "id", "", nil, func(kind string, frame map[string]any) {
		if kind != "run_started" {
			return
		}
		checked = true
		for _, action := range []string{"undo", "redo", "jump", "reset"} {
			code, result, err := integrationJSONRequest("POST", api.URL+"/api/version/"+action+"?session_id="+s.ID, nil)
			detail, _ := result["error"].(map[string]any)
			if err != nil || code != http.StatusConflict || detail["code"] != "run_in_progress" {
				t.Errorf("%s while running: %d %v %v", action, code, result, err)
			}
		}
		_, undo := s.Undo()
		_, redo := s.Redo()
		_, jump := s.Jump("missing")
		for action, err := range map[string]error{"undo": undo, "redo": redo, "jump": jump, "reset": s.ResetHistory()} {
			if !errors.Is(err, app.ErrSessionRunning) {
				t.Errorf("%s did not expose the session conflict: %v", action, err)
			}
		}
	})
	if !checked || !run.Persist {
		t.Fatal(run)
	}
	postTurn(t, api.URL+"/api/version/reset?session_id="+s.ID, nil)
	rows, err := s.Version.GetMessages(0)
	if err != nil || len(rows) != 0 || len(s.Memory.ShortTerm.All()) != 0 {
		t.Fatalf("idle reset: %v %v", rows, err)
	}
}

func TestRestartRestoresRecentModelContext(t *testing.T) {
	r, w, _, p := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	marker := "restart_marker_596"
	s.RunTurn(t.Context(), strings.Repeat("x", 90)+marker, "one", "", nil, nil)
	r.Close()
	next, err := app.NewRuntime(r.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	restored, err := next.RestoreSession(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	restored.RunTurn(t.Context(), "continue?", "two", "", nil, nil)
	if !strings.Contains(p.lastBody(), marker) {
		t.Fatal("model request lost previous question")
	}
}

func TestBranchUndoUsesVisibleTail(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 31; i++ {
		integrationCommitTurn(t, s.Version, fmt.Sprintf("q%d", i), fmt.Sprintf("a%d", i), 2*i)
	}
	api := httptest.NewServer(server.New(r, "127.0.0.1", 0, "").Handler())
	defer api.Close()
	undo := func() { postTurn(t, api.URL+"/api/version/undo?session_id="+s.ID, map[string]any{}) }
	undo()
	stm := s.Memory.ShortTerm.All()
	if len(stm) != 50 || stm[0].Content != "q6" || stm[49].Content != "a30" {
		t.Errorf("wrong restored tail: %v", len(stm))
	}
	s.RunTurn(t.Context(), "C", "c", "", nil, nil)
	if n, _ := s.Version.HeadMessageCount(); n != 62 {
		t.Errorf("head count %d", n)
	}
	s.RunTurn(t.Context(), "D", "d", "", nil, nil)
	undo()
	rows, err := s.Version.GetMessages(2)
	if err != nil || len(rows) != 2 || rows[0]["content"] != "C" {
		t.Fatalf("visible %v %v", rows, err)
	}
}

func TestFailedCheckpointRollsBackAndRetrySavesOnlyOnce(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	db := r.MemoryStore.DB
	if _, err = db.Exec("CREATE TEMP TRIGGER fail_cp BEFORE INSERT ON conversation_checkpoints BEGIN SELECT RAISE(ABORT,'checkpoint test fault'); END"); err != nil {
		t.Fatal(err)
	}
	result := s.RunTurn(t.Context(), "question", "key", "", nil, nil)
	rows, err := s.Version.AllMessages()
	if result.Persist || err != nil || len(rows) != 0 || s.Recovery()["save_error"] == "" {
		t.Errorf("result %+v rows=%d err=%v", result, len(rows), err)
	}
	if _, err = db.Exec("DROP TRIGGER fail_cp"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		rec, err := s.RetrySave()
		if err != nil || rec["persisted"] != true {
			t.Fatalf("retry %v %v", rec, err)
		}
	}
	rows, err = s.Version.GetMessages(0)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	stored := r.MemoryStore.GetRunRecovery(result.RunID)
	if stored["persisted"] != true {
		t.Fatalf("retry not durable %v", stored)
	}
}
