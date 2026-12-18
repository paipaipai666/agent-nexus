package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func openPortMemory(t *testing.T) (*MemoryStore, string) {
	t.Helper()
	dir := t.TempDir()
	memoryStore, err := OpenMemory(filepath.Join(dir, "memory.db"))
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	t.Cleanup(func() { memoryStore.Close() })
	return memoryStore, dir
}

func newPortVersionManager(t *testing.T, memoryStore *MemoryStore, sessionID, workspace string) *VersionManager {
	t.Helper()
	manager, err := NewVersionManager(memoryStore, sessionID, workspace, "")
	if err != nil {
		t.Fatalf("new version manager: %v", err)
	}
	return manager
}

func TestVersionCommitAndParentChainPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)

	first, err := manager.Commit("q1", "a1", 2)
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if len(first) != 8 {
		t.Fatalf("checkpoint id %q", first)
	}
	checkpoint, err := manager.getCheckpoint(first)
	if err != nil || checkpoint == nil {
		t.Fatalf("checkpoint: %v %v", checkpoint, err)
	}
	if checkpoint["question"] != "q1" || checkpoint["answer"] != "a1" {
		t.Fatalf("checkpoint %+v", checkpoint)
	}

	second, err := manager.Commit("q2", "a2", 4)
	if err != nil {
		t.Fatalf("second commit: %v", err)
	}
	child, err := manager.getCheckpoint(second)
	if err != nil || child["parent_id"] != first {
		t.Fatalf("parent chain %+v %v", child, err)
	}
}

func TestVersionUndoRedoPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	first, _ := manager.Commit("q1", "a1", 1)
	second, _ := manager.Commit("q2", "a2", 2)

	previous, err := manager.Undo()
	if err != nil || previous == nil || previous["id"] != first {
		t.Fatalf("undo %+v %v", previous, err)
	}
	status := manager.Status()
	if status["head"].(map[string]any)["id"] != first || status["can_redo"] != true {
		t.Fatalf("status %+v", status)
	}

	restored, err := manager.Redo()
	if err != nil || restored == nil || restored["id"] != second {
		t.Fatalf("redo %+v %v", restored, err)
	}
	if manager.Status()["can_redo"] != false {
		t.Fatalf("redo should be exhausted")
	}

	manager.Undo()
	manager.Undo()
	if result, err := manager.Undo(); err != nil || result != nil {
		t.Fatalf("undo at root %+v %v", result, err)
	}
}

func TestVersionRedoClearedOnNewCommitPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	manager.Commit("q1", "a1", 1)
	manager.Commit("q2", "a2", 2)
	manager.Undo()
	if manager.Status()["can_redo"] != true {
		t.Fatalf("expected redo after undo")
	}
	manager.Commit("q3", "a3", 3)
	if manager.Status()["can_redo"] != false {
		t.Fatalf("new commit must clear redo")
	}
}

func TestVersionListCheckpointsAndStatusPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	for index := 1; index <= 3; index++ {
		if _, err := manager.Commit("q"+itoa(index), "a"+itoa(index), index*2); err != nil {
			t.Fatalf("commit: %v", err)
		}
	}
	checkpoints, err := manager.ListCheckpoints(10)
	if err != nil || len(checkpoints) != 3 {
		t.Fatalf("checkpoints %+v %v", checkpoints, err)
	}
	if checkpoints[0]["question"] != "q3" || checkpoints[0]["is_head"] != true {
		t.Fatalf("head %+v", checkpoints[0])
	}
	if checkpoints[2]["question"] != "q1" {
		t.Fatalf("tail %+v", checkpoints[2])
	}
	status := manager.Status()
	if status["session_id"] != "s1" || status["head"].(map[string]any)["question"] != "q3" || status["can_undo"] != true {
		t.Fatalf("status %+v", status)
	}
}

func TestVersionRestoreSnapshotPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	manager.AppendMessage("user", "hello")
	manager.AppendMessage("assistant", "hi there")
	if _, err := manager.Commit("hello", "hi there", 2); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if count, ok := manager.HeadMessageCount(); !ok || count != 2 {
		t.Fatalf("head count %d %v", count, ok)
	}
	raw, ok := manager.RestoreSnapshot(50)
	if !ok {
		t.Fatalf("restore failed")
	}
	var payload struct {
		Messages []map[string]any `json:"messages"`
		Summary  string           `json:"summary"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Messages) != 2 || payload.Messages[0]["content"] != "hello" || payload.Messages[1]["content"] != "hi there" {
		t.Fatalf("payload %+v", payload)
	}
	limited, _ := manager.RestoreSnapshot(1)
	if err := json.Unmarshal([]byte(limited), &payload); err != nil || len(payload.Messages) != 1 {
		t.Fatalf("limited payload %+v %v", payload, err)
	}
}

func TestVersionRestoreLegacySnapshotPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	checkpoint, _ := manager.Commit("q", "a", 0)
	snapshot := `{"messages":[{"role":"user","content":"legacy"}],"summary":"test summary"}`
	if _, err := memoryStore.DB.Exec("UPDATE conversation_checkpoints SET stm_snapshot = ? WHERE id = ?", snapshot, checkpoint); err != nil {
		t.Fatalf("update snapshot: %v", err)
	}
	restored, ok := manager.RestoreSnapshot(50)
	if !ok || restored != snapshot {
		t.Fatalf("restored %q %v", restored, ok)
	}
}

func TestVersionResetPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	manager.AppendMessage("user", "q")
	manager.Commit("q", "a", 1)
	if err := manager.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	messages, err := manager.GetMessages(0)
	if err != nil || len(messages) != 0 {
		t.Fatalf("messages %+v %v", messages, err)
	}
	checkpoints, err := manager.ListCheckpoints(10)
	if err != nil || len(checkpoints) != 0 {
		t.Fatalf("checkpoints %+v %v", checkpoints, err)
	}
	if _, ok := manager.HeadMessageCount(); ok {
		t.Fatalf("head should be cleared")
	}
}

func TestVersionRejectsForeignCheckpointLinks(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	other := newPortVersionManager(t, memoryStore, "s2", filepath.Join(dir, "other"))
	tip, err := manager.Commit("local", "answer", 1)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := other.Commit("other", "answer", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := memoryStore.DB.Exec("UPDATE conversation_checkpoints SET parent_id = ? WHERE id = ?", foreign, tip); err != nil {
		t.Fatal(err)
	}
	if _, err := memoryStore.DB.Exec("INSERT INTO conversation_redo (session_id, position, checkpoint_id) VALUES ('s1', 0, ?)", foreign); err != nil {
		t.Fatal(err)
	}
	if rows, err := manager.ListCheckpoints(10); err != nil || len(rows) != 1 || rows[0]["id"] != tip {
		t.Fatalf("unexpected history length %d, err %v", len(rows), err)
	}
	if target, err := manager.Undo(); err != nil || target != nil {
		t.Fatalf("foreign undo target or error %v", err)
	}
	if target, err := manager.Redo(); err != nil || target != nil {
		t.Fatalf("foreign redo target or error %v", err)
	}
	status := manager.Status()
	if status["head"].(map[string]any)["id"] != tip {
		t.Fatal("foreign link moved session head")
	}
	if status["can_undo"] != false || status["can_redo"] != false || status["head"].(map[string]any)["parent_id"] != nil {
		t.Fatal("foreign links exposed in checkpoint metadata")
	}
}

func TestVersionJumpRejectsForeignCheckpointPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	tip, _ := manager.Commit("q1", "a1", 1)
	other := newPortVersionManager(t, memoryStore, "s2", filepath.Join(dir, "other"))
	foreign, _ := other.Commit("other", "answer", 1)

	if result, err := manager.Jump(foreign); err != nil || result != nil {
		t.Fatalf("foreign jump %+v %v", result, err)
	}
	if manager.Status()["head"].(map[string]any)["id"] != tip {
		t.Fatalf("head moved on foreign jump")
	}
	if result, err := manager.Jump("deadbeef"); err != nil || result != nil {
		t.Fatalf("unknown jump %+v %v", result, err)
	}
}

func TestVersionJumpBackwardUpdatesHeadPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	root, _ := manager.Commit("q1", "a1", 1)
	tip, _ := manager.Commit("q2", "a2", 2)
	target, err := manager.Jump(root)
	if err != nil || target == nil || target["id"] != root {
		t.Fatalf("jump %+v %v", target, err)
	}
	if manager.Status()["head"].(map[string]any)["id"] != root {
		t.Fatalf("head not moved")
	}
	if _, err := manager.Jump(tip); err != nil {
		t.Fatalf("forward jump: %v", err)
	}
}

func TestVersionNullMessageCountNoTruncationPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	for index := 1; index <= 3; index++ {
		manager.AppendMessage("user", "q"+itoa(index))
		manager.AppendMessage("system", "a"+itoa(index))
		manager.Commit("q"+itoa(index), "a"+itoa(index), index*2)
	}
	if _, err := memoryStore.DB.Exec("UPDATE conversation_checkpoints SET message_count = NULL WHERE session_id = ?", "s1"); err != nil {
		t.Fatalf("null message count: %v", err)
	}
	messages, err := manager.GetMessages(0)
	if err != nil || len(messages) != 6 {
		t.Fatalf("messages %d %v", len(messages), err)
	}
}

func TestVersionUndoHidesJournalPastHeadPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	for index := 1; index <= 2; index++ {
		manager.AppendMessage("user", "q"+itoa(index))
		manager.AppendMessage("assistant", "a"+itoa(index))
		if _, err := manager.Commit("q"+itoa(index), "a"+itoa(index), index*2); err != nil {
			t.Fatalf("commit %d: %v", index, err)
		}
	}
	if _, err := manager.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	messages, err := manager.GetMessages(0)
	if err != nil || len(messages) != 2 || messages[0]["content"] != "q1" {
		t.Fatalf("head-aware messages: %v %v", messages, err)
	}
}

func TestVersionJumpForwardUsesRedoStackPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	root, _ := manager.Commit("q1", "a1", 1)
	middle, _ := manager.Commit("q2", "a2", 2)
	tip, _ := manager.Commit("q3", "a3", 3)
	if _, err := manager.Jump(root); err != nil {
		t.Fatalf("jump root: %v", err)
	}
	reached, err := manager.Jump(middle)
	if err != nil || reached == nil || reached["id"] != middle {
		t.Fatalf("forward jump middle: %+v %v", reached, err)
	}
	if manager.Status()["can_redo"] != false {
		t.Fatalf("forward jump did not settle timeline: %v", manager.Status())
	}
	if reached, err := manager.Jump(tip); err != nil || reached != nil {
		t.Fatalf("unreachable forward jump: %+v %v", reached, err)
	}
}

func TestVersionNewCommitTruncatesJournalPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	manager.AppendMessage("user", "q1")
	manager.AppendMessage("assistant", "a1")
	if _, err := manager.Commit("q1", "a1", 2); err != nil {
		t.Fatalf("commit1: %v", err)
	}
	manager.AppendMessage("user", "q2")
	manager.AppendMessage("assistant", "a2")
	if _, err := manager.Commit("q2", "a2", 4); err != nil {
		t.Fatalf("commit2: %v", err)
	}
	if _, err := manager.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	watermark, _ := manager.MaxMessageID()
	manager.AppendMessage("user", "q3")
	manager.AppendMessage("assistant", "a3")
	all, _ := manager.AllMessages()
	if _, err := manager.CommitWithWatermark("q3", "a3", len(all), watermark); err != nil {
		t.Fatalf("commit3: %v", err)
	}
	visible, err := manager.GetMessages(0)
	if err != nil || len(visible) != 4 {
		t.Fatalf("visible: %v %v", visible, err)
	}
	for _, message := range visible {
		if message["content"] == "q2" || message["content"] == "a2" {
			t.Fatalf("stale journal row retained: %v", visible)
		}
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func TestHeadAwareReadsAndWatermarkTruncation(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	manager.AppendMessage("user", "u1")
	manager.AppendMessage("assistant", "a1")
	if _, err := manager.Commit("q1", "a1", 2); err != nil {
		t.Fatalf("commit1: %v", err)
	}
	manager.AppendMessage("user", "u2")
	manager.AppendMessage("assistant", "a2")
	if _, err := manager.Commit("q2", "a2", 4); err != nil {
		t.Fatalf("commit2: %v", err)
	}
	if _, err := manager.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	visible, err := manager.GetMessages(0)
	if err != nil || len(visible) != 2 {
		t.Fatalf("head-aware messages: %v %v", visible, err)
	}
	watermark, _ := manager.MaxMessageID()
	manager.AppendMessage("user", "u3")
	manager.AppendMessage("assistant", "a3")
	all, _ := manager.AllMessages()
	if _, err := manager.CommitWithWatermark("q3", "a3", len(all), watermark); err != nil {
		t.Fatalf("commit3: %v", err)
	}
	visible, err = manager.GetMessages(0)
	if err != nil || len(visible) != 4 {
		t.Fatalf("visible after branch: %v %v", visible, err)
	}
	texts := []string{}
	for _, message := range visible {
		texts = append(texts, message["content"].(string))
	}
	joined := strings.Join(texts, ",")
	if strings.Contains(joined, "u2") || !strings.Contains(joined, "u3") {
		t.Fatalf("stale branch retained: %v", texts)
	}
}

func TestGetMessagesLimitStaysWithinHeadPort(t *testing.T) {
	memoryStore, dir := openPortMemory(t)
	manager := newPortVersionManager(t, memoryStore, "s1", dir)
	for index := 1; index <= 3; index++ {
		manager.AppendMessage("user", "q"+itoa(index))
		manager.AppendMessage("assistant", "a"+itoa(index))
		if _, err := manager.Commit("q"+itoa(index), "a"+itoa(index), index*2); err != nil {
			t.Fatalf("commit %d: %v", index, err)
		}
	}
	if _, err := manager.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	limited, err := manager.GetMessages(2)
	if err != nil || len(limited) != 2 {
		t.Fatalf("messages: %v %v", limited, err)
	}
	if limited[0]["content"] != "q2" || limited[1]["content"] != "a2" {
		t.Fatalf("limit crossed head boundary: %v", limited)
	}
}
