package integration

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"agentnexus/internal/config"
	"agentnexus/internal/memory"
	"agentnexus/internal/store"
)

type integrationCompleter struct {
	response string
}

func (c integrationCompleter) Complete(string) (string, error) {
	return c.response, nil
}

func newIntegrationLongTerm(t *testing.T) *memory.LongTerm {
	t.Helper()
	memoryStore, err := store.OpenMemory(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("memory store: %v", err)
	}
	t.Cleanup(func() { memoryStore.Close() })
	longTerm, err := memory.NewLongTerm(memoryStore.DB, 1000, 90)
	if err != nil {
		t.Fatalf("long term: %v", err)
	}
	return longTerm
}

func integrationNewMemoryManager(sessionID string, longTerm *memory.LongTerm, completer memory.Completer) *memory.Manager {
	settings := &config.Config{}
	return memory.NewManager(settings, sessionID, "", memory.NewShortTerm(50, 0, ""), longTerm, completer)
}

func TestIntegrationMultiTurnShortTermOrder(t *testing.T) {
	manager := integrationNewMemoryManager("session-order", nil, nil)
	for index, message := range []struct {
		role    string
		content string
	}{
		{"user", "first question"},
		{"assistant", "first answer"},
		{"user", "second question"},
		{"assistant", "second answer"},
	} {
		manager.Append(message.role, message.content, nil)
		if got := len(manager.ShortTerm.All()); got != index+1 {
			t.Fatalf("message count after %d = %d", index, got)
		}
	}
	entries := manager.ShortTerm.All()
	if entries[0].Content != "first question" || entries[1].Content != "first answer" ||
		entries[2].Content != "second question" || entries[3].Content != "second answer" {
		t.Fatalf("order = %+v", entries)
	}
	if messages := manager.ShortTerm.Messages(); messages[0]["role"] != "user" || messages[1]["role"] != "assistant" {
		t.Fatalf("roles = %+v", messages)
	}
}

func TestIntegrationConcludeExtractsLongTermMemory(t *testing.T) {
	longTerm := newIntegrationLongTerm(t)
	manager := integrationNewMemoryManager("session-extract", longTerm, integrationCompleter{
		response: "```json\n{\"preference\": [{\"content\": \"用户偏好简洁回答\"}]}\n```",
	})
	if manager.HasNewMemories() {
		t.Fatal("new manager unexpectedly reports new memories")
	}
	manager.Conclude("记住我的偏好", "好的，我会记住。", true)
	deadline := time.Now().Add(5 * time.Second)
	for longTerm.WriteCounter() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if longTerm.WriteCounter() == 0 {
		t.Fatal("conclude did not persist a memory")
	}
	if !manager.HasNewMemories() {
		t.Fatal("manager did not report the extracted memory")
	}
	memories, err := longTerm.ListRecent(10)
	if err != nil || len(memories) == 0 {
		t.Fatalf("stored memories = %v err = %v", memories, err)
	}
	found := false
	for _, item := range memories {
		if integrationString(item["content"]) == "用户偏好简洁回答" && integrationString(item["category"]) == "preference" {
			found = true
		}
	}
	if !found {
		t.Fatalf("memories = %v", memories)
	}
}

func TestIntegrationSessionMessageOrderOverAPI(t *testing.T) {
	httpServer := integrationServer(t)
	workspace := t.TempDir()
	status, created, err := integrationJSONRequest(http.MethodPost,
		httpServer.URL+"/api/session", map[string]any{"workspace": workspace})
	if err != nil || status != http.StatusOK {
		t.Fatalf("create session: status = %d err = %v body = %v", status, err, created)
	}
	sessionID := integrationString(created["session_id"])
	questions := []string{"q1", "q2", "q3"}
	for _, question := range questions {
		status, chat, err := integrationJSONRequest(http.MethodPost, httpServer.URL+"/api/chat",
			map[string]any{"session_id": sessionID, "content": question})
		if err != nil || status != http.StatusOK || integrationString(chat["answer"]) != "pong" {
			t.Fatalf("chat %q: status = %d err = %v body = %v", question, status, err, chat)
		}
	}

	status, history, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/memory/short/history?session_id="+sessionID, nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("history: status = %d err = %v body = %v", status, err, history)
	}
	rawMessages, _ := history["messages"].([]any)
	if len(rawMessages) != 6 {
		t.Fatalf("messages = %v", history["messages"])
	}
	expectedRoles := []string{"user", "assistant", "user", "assistant", "user", "assistant"}
	expectedContents := []string{"q1", "pong", "q2", "pong", "q3", "pong"}
	for index, raw := range rawMessages {
		message, _ := raw.(map[string]any)
		if integrationString(message["role"]) != expectedRoles[index] {
			t.Fatalf("message %d role = %v", index, message["role"])
		}
		if integrationString(message["content"]) != expectedContents[index] {
			t.Fatalf("message %d content = %v", index, message["content"])
		}
	}

	status, limited, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/memory/short/history?session_id="+sessionID+"&limit=4", nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("limited history: status = %d err = %v", status, err)
	}
	rawMessages, _ = limited["messages"].([]any)
	if len(rawMessages) != 4 {
		t.Fatalf("limited messages = %v", limited["messages"])
	}
	for index, content := range []string{"q2", "pong", "q3", "pong"} {
		message, _ := rawMessages[index].(map[string]any)
		if integrationString(message["content"]) != content {
			t.Fatalf("limited message %d = %v", index, message["content"])
		}
	}
}
