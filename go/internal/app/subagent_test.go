package app

import (
	"testing"
	"time"
)

func TestSubagentQuestionAnswerRoundTrip(t *testing.T) {
	runtime := &Runtime{subagents: map[string]map[string]any{}}
	runtime.subagents["sub_1"] = map[string]any{
		"status": "running", "questions": []map[string]any{},
		"answers": map[int]chan string{}, "next_question": 0,
		"messages": []map[string]any{},
	}
	done := make(chan string, 1)
	go func() {
		done <- runtime.askParent("sub_1", "which file?", 2*time.Second)
	}()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		runtime.mu.RLock()
		questions, _ := runtime.subagents["sub_1"]["questions"].([]map[string]any)
		runtime.mu.RUnlock()
		if len(questions) == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !runtime.sendSubagentMessageWithQuestion("sub_1", "main.go", 1) {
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
