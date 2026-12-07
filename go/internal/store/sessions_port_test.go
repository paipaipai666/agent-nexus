package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionPreviewStoresAndTruncatesPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	newPortVersionManager(t, memoryStore, "test-session", dir)

	if err := memoryStore.UpdateSessionPreview("test-session", "Hello, this is a test"); err != nil {
		t.Fatalf("update preview: %v", err)
	}
	var preview string
	if err := memoryStore.DB.QueryRow("SELECT preview FROM conversation_sessions WHERE session_id = ?", "test-session").Scan(&preview); err != nil {
		t.Fatalf("read preview: %v", err)
	}
	if preview != "Hello, this is a test" {
		t.Fatalf("preview %q", preview)
	}

	longText := strings.Repeat("x", 200)
	if err := memoryStore.UpdateSessionPreview("test-session", longText); err != nil {
		t.Fatalf("update long preview: %v", err)
	}
	if err := memoryStore.DB.QueryRow("SELECT preview FROM conversation_sessions WHERE session_id = ?", "test-session").Scan(&preview); err != nil {
		t.Fatalf("read long preview: %v", err)
	}
	if len([]rune(preview)) != 103 || !strings.HasSuffix(preview, "...") {
		t.Fatalf("truncated preview len %d %q", len([]rune(preview)), preview)
	}
}

func TestFindRecentSessionsPreviewWithoutCheckpointPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	newPortVersionManager(t, memoryStore, "preview-session", dir)
	if err := memoryStore.UpdateSessionPreview("preview-session", "First message preview"); err != nil {
		t.Fatalf("preview: %v", err)
	}
	sessions, err := memoryStore.FindRecentSessions(dir, 5, "", 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions %+v %v", sessions, err)
	}
	if sessions[0].SessionID != "preview-session" || sessions[0].Preview != "First message preview" {
		t.Fatalf("session %+v", sessions[0])
	}
}

func TestFindRecentSessionsCheckpointFallbackPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "cp-session", dir)
	if _, err := manager.Commit("What is testing?", "A practice", 0); err != nil {
		t.Fatalf("commit: %v", err)
	}
	sessions, err := memoryStore.FindRecentSessions(dir, 5, "", 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions %+v %v", sessions, err)
	}
	if sessions[0].Preview != "What is testing?" {
		t.Fatalf("preview %q", sessions[0].Preview)
	}
}

func TestFindRecentSessionsMessageFallbackPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "msg-session", dir)
	if err := manager.AppendMessage("user", "Show up in sidebar please"); err != nil {
		t.Fatalf("append: %v", err)
	}
	sessions, err := memoryStore.FindRecentSessions(dir, 5, "", 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions %+v %v", sessions, err)
	}
	if sessions[0].Preview != "Show up in sidebar please" {
		t.Fatalf("preview %q", sessions[0].Preview)
	}
}

func TestSessionMetadataLatestAndWorkspacePort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	workspace := filepath.Join(dir, "project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatalf("workspace: %v", err)
	}
	oldManager := newPortVersionManager(t, memoryStore, "tui_old", workspace)
	if _, err := oldManager.Commit("old", "answer", 0); err != nil {
		t.Fatalf("old commit: %v", err)
	}
	newManager := newPortVersionManager(t, memoryStore, "tui_new", workspace)
	if _, err := newManager.Commit("new", "answer", 0); err != nil {
		t.Fatalf("new commit: %v", err)
	}
	if _, err := memoryStore.DB.Exec("UPDATE conversation_sessions SET updated_at = '2026-01-01 00:00:00' WHERE session_id = 'tui_old'"); err != nil {
		t.Fatalf("set old timestamp: %v", err)
	}
	if _, err := memoryStore.DB.Exec("UPDATE conversation_sessions SET updated_at = '2026-01-02 00:00:00' WHERE session_id = 'tui_new'"); err != nil {
		t.Fatalf("set new timestamp: %v", err)
	}

	latest, err := memoryStore.FindLatestSession(workspace)
	if err != nil || latest != "tui_new" {
		t.Fatalf("latest %q %v", latest, err)
	}
	belongs, err := memoryStore.SessionBelongsToWorkspace("tui_new", workspace)
	if err != nil || !belongs {
		t.Fatalf("belongs %v %v", belongs, err)
	}
	belongs, err = memoryStore.SessionBelongsToWorkspace("tui_new", dir)
	if err != nil || belongs {
		t.Fatalf("foreign belongs %v %v", belongs, err)
	}
	gotWorkspace, err := memoryStore.GetSessionWorkspace("tui_new")
	if err != nil || gotWorkspace == "" {
		t.Fatalf("workspace %q %v", gotWorkspace, err)
	}
}

func TestCollaborationStoreSemanticsPort(t *testing.T) {
	memoryStore, _ := openPortMemory(t)
	question := map[string]any{
		"session_id": "s1", "run_id": "r1", "sender": "child", "request_id": "q1",
		"subagent_id": "sub1", "child_run_id": "r1", "kind": "question", "content": "help?",
	}
	row, err := memoryStore.CreateCollaborationMessage(question)
	if err != nil || row == nil || row["delivery"] != "queued" || row["question_state"] != "open" {
		t.Fatalf("question = %+v err=%v", row, err)
	}
	questionID := row["id"].(int64)
	again, err := memoryStore.CreateCollaborationMessage(question)
	if err != nil || again["id"] != questionID {
		t.Fatalf("idempotent create = %+v err=%v", again, err)
	}
	conflict := map[string]any{
		"session_id": "s1", "run_id": "r1", "sender": "child", "request_id": "q1",
		"subagent_id": "sub1", "child_run_id": "r1", "kind": "question", "content": "other",
	}
	if _, err := memoryStore.CreateCollaborationMessage(conflict); err == nil {
		t.Fatal("conflicting content accepted")
	}
	reply := map[string]any{
		"session_id": "s1", "run_id": "r1", "sender": "parent", "request_id": "a1",
		"subagent_id": "sub1", "child_run_id": "r1", "kind": "reply", "content": "answer",
		"question_id": questionID,
	}
	replyRow, err := memoryStore.CreateCollaborationMessage(reply)
	if err != nil || replyRow == nil {
		t.Fatalf("reply = %+v err=%v", replyRow, err)
	}
	if state, _ := memoryStore.collaborationRow("s1", "r1", `["child","q1"]`); state == nil || state["question_state"] != "answered" {
		t.Fatalf("parent question state = %+v", state)
	}
	if err := memoryStore.ApplyCollaborationMessages([]int64{replyRow["id"].(int64)}, 7); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if row, _ := memoryStore.collaborationRow("s1", "r1", `["parent","a1"]`); row["delivery"] != "applied" || row["step_id"] != int64(7) {
		t.Fatalf("applied row = %+v", row)
	}
	if err := memoryStore.CloseCollaboration("s1", "r1", "done", "r1"); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := memoryStore.RecoverCollaboration(); err != nil {
		t.Fatalf("recover: %v", err)
	}
}
