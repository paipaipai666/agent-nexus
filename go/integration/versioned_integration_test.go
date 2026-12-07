package integration

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/store"
)

func newIntegrationVersionManager(t *testing.T) *store.VersionManager {
	t.Helper()
	memory, err := store.OpenMemory(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("memory store: %v", err)
	}
	t.Cleanup(func() { memory.Close() })
	manager, err := store.NewVersionManager(memory, "version-test", t.TempDir(), "")
	if err != nil {
		t.Fatalf("version manager: %v", err)
	}
	return manager
}

func integrationCommitTurn(t *testing.T, manager *store.VersionManager, question, answer string, messageCount int) string {
	t.Helper()
	if err := manager.AppendMessage("user", question); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := manager.AppendMessage("assistant", answer); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	checkpoint, err := manager.Commit(question, answer, messageCount)
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	return checkpoint
}

func TestIntegrationVersionUndoRedoFlow(t *testing.T) {
	manager := newIntegrationVersionManager(t)
	first := integrationCommitTurn(t, manager, "q1", "a1", 2)
	second := integrationCommitTurn(t, manager, "q2", "a2", 4)
	third := integrationCommitTurn(t, manager, "q3", "a3", 6)

	status := manager.Status()
	head, _ := status["head"].(map[string]any)
	if head == nil || head["id"] != third {
		t.Fatalf("status = %v", status)
	}
	if status["can_redo"] != false {
		t.Fatalf("status = %v", status)
	}

	undone, err := manager.Undo()
	if err != nil || undone == nil || undone["id"] != second {
		t.Fatalf("undo 1 = %v err = %v", undone, err)
	}
	snapshot, ok := manager.RestoreSnapshot(0)
	if !ok || !strings.Contains(snapshot, "q2") || strings.Contains(snapshot, "q3") {
		t.Fatalf("snapshot after undo = %q ok = %v", snapshot, ok)
	}
	undone, err = manager.Undo()
	if err != nil || undone == nil || undone["id"] != first {
		t.Fatalf("undo 2 = %v err = %v", undone, err)
	}
	snapshot, ok = manager.RestoreSnapshot(0)
	if !ok || !strings.Contains(snapshot, "q1") || strings.Contains(snapshot, "q2") {
		t.Fatalf("snapshot at root = %q ok = %v", snapshot, ok)
	}
	if extra, err := manager.Undo(); err != nil || extra != nil {
		t.Fatalf("undo at root = %v err = %v", extra, err)
	}

	redone, err := manager.Redo()
	if err != nil || redone == nil || redone["id"] != second {
		t.Fatalf("redo 1 = %v err = %v", redone, err)
	}
	redone, err = manager.Redo()
	if err != nil || redone == nil || redone["id"] != third {
		t.Fatalf("redo 2 = %v err = %v", redone, err)
	}
	status = manager.Status()
	head, _ = status["head"].(map[string]any)
	if head == nil || head["id"] != third || status["can_redo"] != false {
		t.Fatalf("status after redo = %v", status)
	}

	limited, err := manager.GetMessages(2)
	if err != nil || len(limited) != 2 || limited[0]["content"] != "q3" || limited[1]["content"] != "a3" {
		t.Fatalf("limited messages = %v err = %v", limited, err)
	}
}

func TestIntegrationVersionLogJumpAndReset(t *testing.T) {
	manager := newIntegrationVersionManager(t)
	first := integrationCommitTurn(t, manager, "q1", "a1", 2)
	second := integrationCommitTurn(t, manager, "q2", "a2", 4)
	third := integrationCommitTurn(t, manager, "q3", "a3", 6)

	checkpoints, err := manager.ListCheckpoints(10)
	if err != nil || len(checkpoints) != 3 {
		t.Fatalf("checkpoints = %v err = %v", checkpoints, err)
	}
	if checkpoints[0]["id"] != third || checkpoints[0]["is_head"] != true {
		t.Fatalf("head checkpoint = %v", checkpoints[0])
	}
	if checkpoints[2]["id"] != first || checkpoints[2]["is_head"] != false {
		t.Fatalf("tail checkpoint = %v", checkpoints[2])
	}

	if _, err := manager.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	checkpoints, err = manager.ListCheckpoints(10)
	if err != nil || len(checkpoints) != 2 || checkpoints[0]["id"] != second {
		t.Fatalf("checkpoints after undo = %v err = %v", checkpoints, err)
	}
	if manager.Status()["can_redo"] != true {
		t.Fatalf("expected redo after undo: %v", manager.Status())
	}

	jumped, err := manager.Jump(third)
	if err != nil || jumped == nil || jumped["id"] != third {
		t.Fatalf("jump = %v err = %v", jumped, err)
	}
	if manager.Status()["can_redo"] != false {
		t.Fatalf("jump should clear redo: %v", manager.Status())
	}

	if err := manager.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if head, _ := manager.Status()["head"].(map[string]any); head != nil {
		t.Fatalf("reset head = %v", manager.Status())
	}
	if checkpoints, err = manager.ListCheckpoints(10); err != nil || len(checkpoints) != 0 {
		t.Fatalf("reset checkpoints = %v err = %v", checkpoints, err)
	}
	messages, err := manager.AllMessages()
	if err != nil || len(messages) != 0 {
		t.Fatalf("reset messages = %v err = %v", messages, err)
	}
}

func TestIntegrationVersionNewCommitDiscardsRedo(t *testing.T) {
	manager := newIntegrationVersionManager(t)
	integrationCommitTurn(t, manager, "q1", "a1", 2)
	integrationCommitTurn(t, manager, "q2", "a2", 4)
	if _, err := manager.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if manager.Status()["can_redo"] != true {
		t.Fatalf("expected redo: %v", manager.Status())
	}
	integrationCommitTurn(t, manager, "q3", "a3", 4)
	if manager.Status()["can_redo"] != false {
		t.Fatalf("new commit kept redo: %v", manager.Status())
	}
}

func TestIntegrationVersionHTTPFlow(t *testing.T) {
	httpServer := integrationServer(t)
	workspace := t.TempDir()
	status, created, err := integrationJSONRequest(http.MethodPost,
		httpServer.URL+"/api/session", map[string]any{"workspace": workspace})
	if err != nil || status != http.StatusOK {
		t.Fatalf("create session: status = %d err = %v body = %v", status, err, created)
	}
	sessionID := integrationString(created["session_id"])
	if sessionID == "" {
		t.Fatalf("session = %v", created)
	}
	for _, question := range []string{"q1", "q2"} {
		status, chat, err := integrationJSONRequest(http.MethodPost, httpServer.URL+"/api/chat",
			map[string]any{"session_id": sessionID, "content": question})
		if err != nil || status != http.StatusOK || integrationString(chat["answer"]) != "pong" {
			t.Fatalf("chat %q: status = %d err = %v body = %v", question, status, err, chat)
		}
	}

	status, log, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/version/log?session_id="+sessionID, nil)
	if err != nil || status != http.StatusOK || integrationNumber(log["total"]) != 2 {
		t.Fatalf("version log: status = %d err = %v body = %v", status, err, log)
	}

	status, undone, err := integrationJSONRequest(http.MethodPost,
		httpServer.URL+"/api/version/undo?session_id="+sessionID, nil)
	if err != nil || status != http.StatusOK || integrationString(undone["status"]) != "undone" {
		t.Fatalf("undo: status = %d err = %v body = %v", status, err, undone)
	}
	status, state, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/version/status?session_id="+sessionID, nil)
	if err != nil || status != http.StatusOK || state["can_redo"] != true {
		t.Fatalf("status after undo: status = %d err = %v body = %v", status, err, state)
	}

	status, redone, err := integrationJSONRequest(http.MethodPost,
		httpServer.URL+"/api/version/redo?session_id="+sessionID, nil)
	if err != nil || status != http.StatusOK || integrationString(redone["status"]) != "redone" {
		t.Fatalf("redo: status = %d err = %v body = %v", status, err, redone)
	}

	status, history, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/memory/short/history?session_id="+sessionID, nil)
	if err != nil || status != http.StatusOK || integrationNumber(history["count"]) != 4 {
		t.Fatalf("history: status = %d err = %v body = %v", status, err, history)
	}

	status, reset, err := integrationJSONRequest(http.MethodPost,
		httpServer.URL+"/api/version/reset?session_id="+sessionID, nil)
	if err != nil || status != http.StatusOK || integrationString(reset["status"]) != "reset" {
		t.Fatalf("reset: status = %d err = %v body = %v", status, err, reset)
	}
	status, log, err = integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/version/log?session_id="+sessionID, nil)
	if err != nil || status != http.StatusOK || integrationNumber(log["total"]) != 0 {
		t.Fatalf("version log after reset: status = %d err = %v body = %v", status, err, log)
	}
}
