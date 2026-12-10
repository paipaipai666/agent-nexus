package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/config"
	"agentnexus/internal/react"
)

func portSSEContent(w http.ResponseWriter, content string) {
	delta, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{
			"index": 0, "delta": map[string]any{"role": "assistant", "content": content},
		}},
	})
	fmt.Fprintf(w, "data: %s\n\n", delta)
	finish, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
	})
	fmt.Fprintf(w, "data: %s\n\n", finish)
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func portMockLLM(t *testing.T, content string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		portSSEContent(w, content)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func portAppRuntime(t *testing.T, llmURL, model string) *Runtime {
	t.Helper()
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": model, "llm_base_url": llmURL + "/v1", "llm_api_key": "key",
		"model_tool_calling": true,
	}, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	runtime, err := NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	t.Cleanup(runtime.Close)
	return runtime
}

func portSession(t *testing.T, runtime *Runtime, workspace string) *Session {
	t.Helper()
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return session
}

func TestPortCompletionFinishedPersistsAndEmits(t *testing.T) {
	runtime := portAppRuntime(t, portMockLLM(t, "Work completed"), "port-completion")
	session := portSession(t, runtime, t.TempDir())

	events := []string{}
	result := session.RunTurn(context.Background(), "Finish work", "", "", nil, func(eventType string, payload map[string]any) {
		events = append(events, eventType)
	})
	if result.Status != "finished" || result.Answer != "Work completed" || result.Error != "" {
		t.Fatalf("result = %+v", result)
	}
	if !result.Persist {
		t.Fatal("finished run was not persisted")
	}
	if !strings.HasPrefix(result.RunID, "run_") {
		t.Fatalf("run id = %q", result.RunID)
	}
	if session.IsRunning() {
		t.Fatal("session still running after completion")
	}

	recovery := session.Recovery()
	if recovery["status"] != "finished" || recovery["answer"] != "Work completed" {
		t.Fatalf("recovery = %v", recovery)
	}
	if recovery["persisted"] != true || recovery["save_error"] != "" {
		t.Fatalf("recovery persistence = %v", recovery)
	}

	joined := strings.Join(events, ",")
	for _, wanted := range []string{"run_started", "answer", "done"} {
		if !strings.Contains(joined, wanted) {
			t.Fatalf("events %v missing %q", events, wanted)
		}
	}
	if strings.Contains(joined, "error") {
		t.Fatalf("finished run emitted error: %v", events)
	}

	messages, err := session.Version.GetMessages(0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) != 2 || messages[0]["content"] != "Finish work" || messages[1]["content"] != "Work completed" {
		t.Fatalf("messages = %v", messages)
	}
	if strings.Contains(fmt.Sprint(messages[0]["content"]), "[附件]") {
		t.Fatalf("attachment note leaked into user message: %v", messages[0])
	}
}

func TestPortCompletionAssignsDistinctIDsToUnkeyedRuns(t *testing.T) {
	runtime := portAppRuntime(t, portMockLLM(t, "Work completed"), "port-completion")
	session := portSession(t, runtime, t.TempDir())
	first := session.RunTurn(context.Background(), "First task", "", "", nil, nil)
	second := session.RunTurn(context.Background(), "Second task", "", "", nil, nil)
	if first.Status != "finished" || second.Status != "finished" || first.RunID == "" || first.RunID == second.RunID {
		t.Fatalf("expected distinct finished runs, got %s and %s", first.RunID, second.RunID)
	}
}

func TestPortCompletionEmptyAnswer(t *testing.T) {
	runtime := portAppRuntime(t, portMockLLM(t, ""), "port-empty")
	session := portSession(t, runtime, t.TempDir())
	session.Agent.Client.MaxRetries = 1

	events := []string{}
	result := session.RunTurn(context.Background(), "hello", "", "", nil, func(eventType string, payload map[string]any) {
		events = append(events, eventType)
	})
	if result.Status != "empty_answer" || result.Answer != "" || result.Error != "" {
		t.Fatalf("result = %+v", result)
	}
	recovery := session.Recovery()
	if recovery["status"] != "empty_answer" || recovery["answer"] != "" {
		t.Fatalf("recovery = %v", recovery)
	}
	joined := strings.Join(events, ",")
	if !strings.Contains(joined, "answer") || !strings.Contains(joined, "done") {
		t.Fatalf("events = %v", events)
	}
	if strings.Contains(joined, "error") {
		t.Fatalf("empty answer treated as error: %v", events)
	}
}

func TestPortCompletionProviderError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"unauthorized"}}`)
	}))
	t.Cleanup(server.Close)
	runtime := portAppRuntime(t, server.URL, "port-error")
	session := portSession(t, runtime, t.TempDir())
	session.Agent.Client.MaxRetries = 1

	events := []string{}
	result := session.RunTurn(context.Background(), "hello", "", "", nil, func(eventType string, payload map[string]any) {
		events = append(events, eventType)
	})
	if result.Status != "failed" || !strings.Contains(result.Error, "401") {
		t.Fatalf("result = %+v", result)
	}
	if session.IsRunning() {
		t.Fatal("session still running after failure")
	}
	recovery := session.Recovery()
	if recovery["status"] != "failed" || !strings.Contains(fmt.Sprint(recovery["detail"]), "401") {
		t.Fatalf("recovery = %v", recovery)
	}
	if recovery["failure_code"] != "provider_auth" || recovery["next_action"] == "" {
		t.Fatalf("failure advice = %v", recovery)
	}
	joined := strings.Join(events, ",")
	if !strings.Contains(joined, "error") || !strings.Contains(joined, "done") {
		t.Fatalf("events = %v", events)
	}
}

func TestPortCompletionCancelAfterFinishPreservesOutcome(t *testing.T) {
	runtime := portAppRuntime(t, portMockLLM(t, "answer"), "port-cancel")
	session := portSession(t, runtime, t.TempDir())

	result := session.RunTurn(context.Background(), "hello", "", "", nil, nil)
	if result.Status != "finished" {
		t.Fatalf("result = %+v", result)
	}
	if session.CancelRun() {
		t.Fatal("cancel reported a running turn after completion")
	}
	if runtime.CancelRun(result.RunID) {
		t.Fatal("runtime cancel reported a running turn after completion")
	}
	if runtime.CancelRun("run_missing") {
		t.Fatal("unknown run was cancellable")
	}
	recovery := session.Recovery()
	if recovery["status"] != "finished" || recovery["answer"] != "answer" {
		t.Fatalf("cancel changed finished outcome: %v", recovery)
	}
}

func TestPortCompletionCancelWhileRunning(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		entered <- struct{}{}
		<-release
	}))
	defer server.Close()
	runtime := portAppRuntime(t, server.URL, "port-cancel")
	session := portSession(t, runtime, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	resultChannel := make(chan TurnResult, 1)
	go func() {
		resultChannel <- session.RunTurn(ctx, "slow task", "", "", nil, nil)
	}()
	select {
	case <-entered:
		cancel()
		close(release)
	case <-time.After(5 * time.Second):
		cancel()
		close(release)
		t.Fatal("provider was not called")
	}
	select {
	case result := <-resultChannel:
		if result.Status != "interrupted" {
			t.Fatalf("result = %+v", result)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run did not stop after cancel")
	}
}

func TestPortRunTurnAttachmentKeepsMessageCleanAndRevokesPath(t *testing.T) {
	runtime := portAppRuntime(t, portMockLLM(t, "ack"), "port-attachment")
	workspace := t.TempDir()
	session := portSession(t, runtime, workspace)

	outside := t.TempDir()
	path := filepath.Join(outside, "live.txt")
	if err := os.WriteFile(path, []byte("run-scoped payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := session.RunTurn(context.Background(), "读附件", "", "", []map[string]any{
		{"path": path, "name": "live.txt", "size": 17, "mime": "text/plain"},
	}, nil)
	if result.Status != "finished" || !result.Persist {
		t.Fatalf("result = %+v", result)
	}
	if len(session.Toolkit.ExtraPaths) != 0 {
		t.Fatalf("attachment paths still registered after run: %v", session.Toolkit.ExtraPaths)
	}
	messages, err := session.Version.GetMessages(0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) == 0 || messages[0]["content"] != "读附件" {
		t.Fatalf("user message = %v", messages)
	}
	if strings.Contains(fmt.Sprint(messages[0]["content"]), "[附件]") {
		t.Fatalf("attachment note leaked: %v", messages[0])
	}
}

func TestPortIntermediateEventPayloadMapping(t *testing.T) {
	name, payload := mapAgentEvent(&react.Event{
		Type: react.EventToolStart,
		Payload: map[string]any{
			"name": "web_search", "arguments": map[string]any{"query": "x"},
			"id": "call_1", "risk_level": "low",
		},
	})
	if name != "tool_call" || payload["tool_name"] != "web_search" || payload["tool_call_id"] != "call_1" {
		t.Fatalf("tool start mapping = %q %v", name, payload)
	}

	name, payload = mapAgentEvent(&react.Event{
		Type: react.EventToolDone,
		Payload: map[string]any{
			"name": "web_search", "result": "result", "id": "call_1", "error": false,
		},
	})
	if name != "tool_result" || payload["result"] != "result" || payload["error"] != false {
		t.Fatalf("tool done mapping = %q %v", name, payload)
	}

	name, payload = mapAgentEvent(&react.Event{Type: react.EventStreamToken, Payload: map[string]any{"token": "he"}, Seq: 4})
	if name != "token" || payload["content"] != "he" || payload["tok_seq"] != 4 {
		t.Fatalf("token mapping = %q %v", name, payload)
	}

	name, payload = mapAgentEvent(&react.Event{Type: react.EventStreamReasoning, Payload: map[string]any{"token": "thinking"}})
	if name != "reasoning" || payload["content"] != "thinking" {
		t.Fatalf("reasoning mapping = %q %v", name, payload)
	}

	name, payload = mapAgentEvent(&react.Event{Type: react.EventAnswerThought, Payload: map[string]any{"thought": "hmm"}})
	if name != "thinking" || payload["content"] != "hmm" {
		t.Fatalf("thought mapping = %q %v", name, payload)
	}

	if name, payload := mapAgentEvent(&react.Event{Type: react.EventStart}); name != "" || payload != nil {
		t.Fatalf("unmapped event = %q %v", name, payload)
	}
}
