package regression

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type capturedEvent struct {
	Type    string
	Payload map[string]any
}

func TestMultiTurnContextAndVersionHistory(t *testing.T) {
	mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusOK, answerSSEWithUsage("pong", 10, 5)
	})
	runtime, workspace := newRuntime(t, mock, map[string]any{"model_tool_calling": true})
	session := mustSession(t, runtime, workspace)

	first := runTurn(session, "first message")
	if first.Answer != "pong" || first.Status != "finished" {
		t.Fatalf("first turn: %+v", first)
	}
	second := runTurn(session, "second message")
	if second.Answer != "pong" || second.Status != "finished" {
		t.Fatalf("second turn: %+v", second)
	}
	if input, _ := second.Usage["input_tokens"].(int); input <= 0 {
		t.Fatalf("usage not accumulated: %+v", second.Usage)
	}

	messages, err := session.Version.GetMessages(0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) < 4 {
		t.Fatalf("expected persisted multi-turn history, got %+v", messages)
	}
	checkpoints, err := session.Version.ListCheckpoints(10)
	if err != nil || len(checkpoints) < 2 {
		t.Fatalf("checkpoints: %v %v", checkpoints, err)
	}

	secondRequest := findRequestContaining(t, mock, "second message")
	if !strings.Contains(secondRequest.Raw, "first message") {
		t.Fatalf("prior turn missing from second request context: %s", secondRequest.Raw)
	}
}

func TestToolCallingRoundTrip(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "note.txt"), []byte("hello from file"), 0o644); err != nil {
		t.Fatalf("write note: %v", err)
	}
	mock := newMockLLM(t, func(index int, _ capturedRequest) (int, string) {
		if index == 0 {
			return http.StatusOK, sseEvents(toolCallChunk("call_1", "file_read", `{"path":"note.txt"}`))
		}
		return http.StatusOK, answerSSE("The file says hello from file")
	})
	runtime, _ := newRuntime(t, mock, map[string]any{"model_tool_calling": true})
	session := mustSession(t, runtime, workspace)

	events := []capturedEvent{}
	result := session.RunTurn(context.Background(), "read note.txt", "", "", nil, func(eventType string, payload map[string]any) {
		events = append(events, capturedEvent{Type: eventType, Payload: payload})
	})
	if result.Status != "finished" || !strings.Contains(result.Answer, "hello from file") {
		t.Fatalf("turn result: %+v events=%+v", result, events)
	}

	toolCalled, toolResult := false, false
	for _, event := range events {
		switch event.Type {
		case "tool_call":
			if event.Payload["tool_name"] == "file_read" {
				toolCalled = true
			}
		case "tool_result":
			if event.Payload["tool_name"] == "file_read" {
				toolResult = true
			}
		}
	}
	if !toolCalled || !toolResult {
		t.Fatalf("tool events missing: %+v", events)
	}

	requests := mock.snapshot()
	if len(requests) < 2 {
		t.Fatalf("expected a second LLM call after the tool result, got %d", len(requests))
	}
	if !strings.Contains(requests[0].Raw, `"file_read"`) {
		t.Fatalf("tool schema not sent to provider: %s", requests[0].Raw)
	}
	if !strings.Contains(requests[1].Raw, `"role":"tool"`) || !strings.Contains(requests[1].Raw, "hello from file") {
		t.Fatalf("tool observation missing from follow-up request: %s", requests[1].Raw)
	}
}

func TestToolFailurePreservesAnswerWithoutClaimingCompletion(t *testing.T) {
	mock := newMockLLM(t, func(index int, _ capturedRequest) (int, string) {
		if index == 0 {
			return http.StatusOK, sseEvents(toolCallChunk("call_missing", "nonexistent_tool", `{}`))
		}
		return http.StatusOK, answerSSE("I could not read the file")
	})
	runtime, workspace := newRuntime(t, mock, map[string]any{"model_tool_calling": true})
	session := mustSession(t, runtime, workspace)

	events := []capturedEvent{}
	result := session.RunTurn(context.Background(), "read missing.txt", "", "", nil, func(eventType string, payload map[string]any) {
		events = append(events, capturedEvent{Type: eventType, Payload: payload})
	})
	if result.Status != "blocked" || result.Answer != "I could not read the file" || result.Steps != 3 || !result.Persist {
		t.Fatalf("turn result: %+v", result)
	}
	failed := false
	for _, event := range events {
		if event.Type == "tool_result" {
			if errored, _ := event.Payload["error"].(bool); errored {
				failed = true
			}
		}
	}
	if !failed {
		t.Fatalf("expected a failed tool result, events=%+v", events)
	}
}

func TestAgentReasoningContentDoesNotLeakIntoAnswer(t *testing.T) {
	mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusOK, sseEvents(
			reasoningChunk("hidden chain of thought"),
			contentChunk("42"),
			finishChunk("stop"),
		)
	})
	runtime, workspace := newRuntime(t, mock, map[string]any{"model_tool_calling": true})
	session := mustSession(t, runtime, workspace)

	result := runTurn(session, "what is the answer?")
	if result.Status != "finished" || result.Answer != "42" {
		t.Fatalf("turn result: %+v", result)
	}
	if strings.Contains(result.Answer, "hidden chain of thought") {
		t.Fatalf("reasoning leaked into answer: %q", result.Answer)
	}
}

func TestTruncatedResponseRecovery(t *testing.T) {
	mock := newMockLLM(t, func(index int, _ capturedRequest) (int, string) {
		if index == 0 {
			return http.StatusOK, sseEvents(contentChunk("partial..."), finishChunk("length"))
		}
		return http.StatusOK, answerSSE("complete answer")
	})
	runtime, workspace := newRuntime(t, mock, map[string]any{"model_tool_calling": true})
	session := mustSession(t, runtime, workspace)

	result := runTurn(session, "answer completely")
	if result.Status != "finished" || result.Answer != "partial...complete answer" {
		t.Fatalf("turn result: %+v", result)
	}
	if len(mock.snapshot()) < 2 {
		t.Fatalf("expected retry after truncation")
	}
}

func TestMalformedJSONRetryRecovery(t *testing.T) {
	mock := newMockLLM(t, func(index int, _ capturedRequest) (int, string) {
		if index == 0 {
			return http.StatusOK, answerSSE("this is not json")
		}
		return http.StatusOK, answerSSE(`{"answer":"recovered answer"}`)
	})
	runtime, workspace := newRuntime(t, mock, map[string]any{
		"model_tool_calling": false, "model_json_mode": false,
	})
	session := mustSession(t, runtime, workspace)

	result := runTurn(session, "answer in json")
	if result.Status != "finished" || result.Answer != "recovered answer" {
		t.Fatalf("turn result: %+v", result)
	}
	if len(mock.snapshot()) < 2 {
		t.Fatalf("expected retry after malformed response")
	}
}

func TestEmptyProviderResponseDoesNotCrash(t *testing.T) {
	mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusOK, sseEvents(finishChunk("stop"))
	})
	runtime, workspace := newRuntime(t, mock, map[string]any{"model_tool_calling": true})
	session := mustSession(t, runtime, workspace)
	session.Agent.Client.MaxRetries = 1

	result := runTurn(session, "hello")
	if result.Answer != "" || result.Status != "empty_answer" {
		t.Fatalf("turn result: %+v", result)
	}
}

func TestProviderFailureTurnDoesNotCrash(t *testing.T) {
	mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusUnauthorized, `{"error":{"message":"bad key"}}`
	})
	runtime, workspace := newRuntime(t, mock, map[string]any{
		"model_tool_calling": true, "llm_model_id": "openai/failing-turn",
	})
	session := mustSession(t, runtime, workspace)
	session.Agent.Client.MaxRetries = 1

	result := runTurn(session, "hello")
	if result.Status != "failed" || result.Answer != "" || result.Error == "" {
		t.Fatalf("turn result: %+v", result)
	}
	if !strings.Contains(result.Error, "401") {
		t.Fatalf("error lost auth status: %s", result.Error)
	}
}
