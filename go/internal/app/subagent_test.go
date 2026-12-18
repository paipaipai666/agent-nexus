package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"agentnexus/internal/tools"
)

func TestCancelSubagentPreservesTerminalResult(t *testing.T) {
	for _, status := range []string{"completed", "failed"} {
		t.Run(status, func(t *testing.T) {
			const finishedAt = "2026-12-09T00:00:00Z"
			runtime := &Runtime{subagents: map[string]map[string]any{
				"sub_1": {"status": status, "finished_at": finishedAt, "answer": "result"},
			}}
			if got, found := runtime.CancelSubagent("sub_1"); !found || got != status {
				t.Fatalf("cancel returned status %q, found %t", got, found)
			}
			record := runtime.Subagents("")[0]
			if record["status"] != status || record["finished_at"] != finishedAt || record["answer"] != "result" {
				t.Fatalf("cancel changed the terminal result: %v", record)
			}
		})
	}
}

func TestCancelSubagentStatusSurvivesWorkerExit(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	runtime := portAppRuntime(t, server.URL, "subagent-cancel")
	workspace := t.TempDir()
	done := make(chan error, 1)
	go func() {
		_, err := runtime.runSubagent(workspace, tools.NewSessionRegistry(), map[string]any{"task": "wait", "subagent_id": "sub_1"})
		done <- err
	}()
	select {
	case <-entered:
		if status, found := runtime.CancelSubagent("sub_1"); !found || status != "cancelled" {
			t.Fatalf("cancel returned status %q, found %t", status, found)
		}
	case err := <-done:
		t.Fatalf("subagent exited before calling the provider: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("provider was not called")
	}
	cancelled := runtime.Subagents("")[0]
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled subagent returned success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("subagent did not stop after cancellation")
	}
	record := runtime.Subagents("")[0]
	if cancelled["status"] != "cancelled" || cancelled["finished_at"] == nil ||
		record["status"] != "cancelled" || record["finished_at"] != cancelled["finished_at"] {
		t.Fatalf("cancelled result changed: at cancellation %v, after exit %v", cancelled, record)
	}
}

func TestSubagentQuestionAnswerRoundTrip(t *testing.T) {
	runtime := portAppRuntime(t, portMockLLM(t, "ready"), "mock")
	session := portSession(t, runtime, t.TempDir())
	runtime.subagents["sub_1"] = map[string]any{
		"id": "sub_1", "session_id": session.ID, "run_id": "parent", "child_run_id": "child", "collaborative": true,
		"status": "running", "questions": []map[string]any{},
		"answers": map[int]childQuestion{}, "child_context": context.Background(),
		"messages": []map[string]any{},
	}
	done := make(chan string, 1)
	go func() {
		done <- runtime.askParent("sub_1", "which file?", 2*time.Second)
	}()
	deadline := time.Now().Add(time.Second)
	var questionID int
	for time.Now().Before(deadline) {
		runtime.mu.RLock()
		questions, _ := runtime.subagents["sub_1"]["questions"].([]map[string]any)
		if len(questions) == 1 {
			questionID, _ = questions[0]["question_id"].(int)
		}
		runtime.mu.RUnlock()
		if questionID != 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if questionID == 0 || !runtime.sendSubagentMessageWithQuestion(session.ID, "sub_1", "main.go", questionID) {
		t.Fatal("answer was not delivered")
	}
	select {
	case answer := <-done:
		if answer != "[subagent_ask] 主代理答复: main.go" {
			t.Fatalf("answer: %q", answer)
		}
	case <-time.After(time.Second):
		t.Fatal("askParent did not return")
	}
}
