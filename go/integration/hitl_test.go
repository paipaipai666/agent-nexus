package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/server"
)

func TestWebSocketToolConfirmation(t *testing.T) {
	responses := []string{
		`{"type":"tool_call","tool":"file_write","params":{"path":"hitl.txt","content":"ok","mode":"create"}}`,
		`{"type":"answer","text":"done"}`,
	}
	var mu sync.Mutex
	index := 0
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		response := responses[len(responses)-1]
		if index < len(responses) {
			response = responses[index]
		}
		index++
		mu.Unlock()
		content, _ := json.Marshal(response)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%s}}]}\n\n", content)
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer llm.Close()
	home := t.TempDir()
	workspace := t.TempDir()
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": "mock", "llm_base_url": llm.URL + "/v1", "llm_api_key": "key",
		"model_tool_calling": false, "model_json_mode": true, "max_agent_steps": 3,
	}, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	httpServer := httptest.NewServer(server.New(runtime, "127.0.0.1", 0, "").Handler())
	defer httpServer.Close()
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	wsURL := "ws" + strings.TrimPrefix(httpServer.URL, "http") + "/api/ws/agent/" + session.ID
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws: %v", err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(map[string]any{
		"type": "send_message", "content": "write file", "client_message_id": "hitl-1",
	}); err != nil {
		t.Fatalf("send: %v", err)
	}
	conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	confirmed := false
	done := false
	for !done {
		var event map[string]any
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatalf("read: %v", err)
		}
		switch event["type"] {
		case "confirm_request":
			confirmationID, _ := event["confirmation_id"].(string)
			runID, _ := event["run_id"].(string)
			if confirmationID == "" || runID == "" {
				t.Fatalf("bad confirm request: %v", event)
			}
			deadline, _ := event["expires_at"].(float64)
			remaining := time.Until(time.UnixMilli(int64(deadline)))
			if remaining <= 0 || remaining > 120*time.Second || event["timeout_sec"] != float64(120) {
				t.Error("approval should carry its future server deadline and relative timeout")
			}
			confirmed = true
			if err := conn.WriteJSON(map[string]any{
				"type": "confirm", "confirmation_id": confirmationID,
				"run_id": runID, "approved": true,
			}); err != nil {
				t.Fatalf("confirm: %v", err)
			}
		case "done":
			done = true
		case "error":
			t.Fatalf("run error: %v", event)
		}
	}
	if !confirmed {
		t.Fatal("no confirm_request received")
	}
	if _, err := os.ReadFile(filepath.Join(workspace, "hitl.txt")); err != nil {
		t.Fatalf("tool did not execute after approval: %v", err)
	}
}
