package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func TestSubagentQuestionCanBeAnsweredFromItsOwningSession(t *testing.T) {
	childInput := make(chan string, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		raw := string(body)
		child := strings.Contains(raw, `"name":"subagent_ask"`)
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(raw, `"role":"tool"`) {
			if child {
				select {
				case childInput <- raw:
				default:
				}
			}
			sseContent(w, "completed")
			return
		}
		name, arguments := "subagent_start", `{"task":"Ask which file to read","name":"Reader"}`
		if child {
			name, arguments = "subagent_ask", `{"content":"Which file?","timeout":5}`
		}
		function := map[string]any{"name": name, "arguments": arguments}
		call := map[string]any{"index": 0, "id": "call_1", "type": "function", "function": function}
		choice := map[string]any{"index": 0, "finish_reason": "tool_calls", "delta": map[string]any{"tool_calls": []any{call}}}
		wire, _ := json.Marshal(map[string]any{"choices": []any{choice}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", wire)
	}))
	t.Cleanup(provider.Close)
	server := newTestServer(t, configuredRuntime(t, provider.URL, "mock"))
	sid, otherSession := createSession(t, server.URL), createSession(t, server.URL)
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/ws/agent/" + sid
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	status, run := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{"session_id": sid, "content": "Delegate this check"})
	if status != http.StatusOK || run["status"] != "finished" {
		t.Fatalf("parent did not finish: %d %v", status, run)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var question, update map[string]any
	for question == nil {
		if err := conn.ReadJSON(&update); err != nil {
			t.Fatalf("no live child question after parent completed: %v", err)
		}
		if update["type"] != "subagent_event" || update["kind"] != "communication" {
			continue
		}
		for _, raw := range update["messages"].([]any) {
			message := raw.(map[string]any)
			if message["kind"] == "question" && message["question_state"] == "open" {
				question = message
				break
			}
		}
	}
	childID, _ := update["subagent_id"].(string)
	attempt, _ := update["child_run_id"].(string)
	if childID == "" || attempt == "" || question["session_id"] != sid || question["recipient"] != "parent" {
		t.Fatalf("question lacks its owning session and child attempt: %v", question)
	}
	path := "/subagents/" + childID + "/messages"
	url := server.URL + "/api/session/" + sid + path
	foreign := server.URL + "/api/session/" + otherSession + path
	request := map[string]any{"content": "Read the fixture", "request_id": "desktop-reply", "child_run_id": attempt, "question_id": question["id"]}
	status, _ = doJSON(t, http.MethodPost, foreign, request)
	if status != http.StatusNotFound {
		t.Fatalf("expected rejection across sessions, got %d", status)
	}
	request["child_run_id"] = "retired-attempt"
	status, _ = doJSON(t, http.MethodPost, url, request)
	if status != http.StatusConflict {
		t.Fatalf("expected rejection for the wrong child attempt, got %d", status)
	}
	request["child_run_id"] = attempt
	status, receipt := doJSON(t, http.MethodPost, url, request)
	if status != http.StatusOK || receipt["kind"] != "reply" || receipt["question_id"] != question["id"] {
		t.Fatalf("expected scoped reply receipt, got %d %v", status, receipt)
	}
	status, retry := doJSON(t, http.MethodPost, url, request)
	if status != http.StatusOK || retry["id"] != receipt["id"] {
		t.Fatalf("reply retry did not reuse receipt: %d %v", status, retry)
	}
	request["request_id"] = "different-reply"
	status, _ = doJSON(t, http.MethodPost, url, request)
	if status != http.StatusConflict {
		t.Fatalf("expected rejection for a second reply to a closed question, got %d", status)
	}
	select {
	case input := <-childInput:
		if !strings.Contains(input, "主代理答复: Read the fixture") {
			t.Fatal("the child model did not receive the reply")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the child is still waiting for the reply")
	}
}

func TestSubagentMessagePostRejectedWhenCollaborationDisabled(t *testing.T) {
	server := &Server{Runtime: &app.Runtime{Config: &config.Config{SubagentCollaborationEnabled: false}}}
	request := httptest.NewRequest(http.MethodPost, "/api/sessions/s/subagents/sub_1/messages", strings.NewReader(`{"content":"hello"}`))
	request.SetPathValue("sid", "s")
	request.SetPathValue("subagentID", "sub_1")
	recorder := httptest.NewRecorder()
	server.handleSubagentMessages(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "collaboration_disabled") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}
