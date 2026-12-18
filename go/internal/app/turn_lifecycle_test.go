package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestTurnRetryUsesOriginalUsageBeforeAndAfterSave(t *testing.T) {
	r := portAppRuntime(t, portMockLLM(t, "saved"), "turn-retry")
	s := portSession(t, r, t.TempDir())
	db := r.MemoryStore.DB
	if _, err := db.Exec("CREATE TEMP TRIGGER reject_turn BEFORE INSERT ON conversation_checkpoints BEGIN SELECT RAISE(ABORT,'test fault'); END"); err != nil {
		t.Fatal(err)
	}
	first := s.RunTurn(t.Context(), "question", "retry-id", "", nil, nil)
	if first.Persist || first.Steps != 1 {
		t.Fatalf("expected unsaved answer: %+v", first)
	}
	if _, err := db.Exec("DROP TRIGGER reject_turn"); err != nil {
		t.Fatal(err)
	}
	s.Agent.StepCount = 42
	s.Agent.TotalUsage.InputTokens = 100
	if _, err := s.RetrySave(); err != nil {
		t.Fatal(err)
	}
	stats, err := r.MemoryStore.GetSessionStats(s.ID)
	if err != nil || stats["step_count"] != 1 || stats["total_input_tokens"] != 0 {
		t.Fatalf("retry persisted unrelated counters: %v %v", stats, err)
	}
	first.Persist = true
	if replay := s.RunTurn(t.Context(), "question", "retry-id", "", nil, nil); !reflect.DeepEqual(replay, first) {
		t.Fatalf("retry changed run outcome: %+v", replay)
	}
}

func TestTurnReplayRetainsOriginalAccounting(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"answer"}}],"usage":{"prompt_tokens":%d,"completion_tokens":7}}`+"\n\n", requests.Add(1)*20)
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	r := portAppRuntime(t, server.URL, "turn-replay")
	s := portSession(t, r, t.TempDir())
	run := func() TurnResult { return s.RunTurn(t.Context(), "first", "submission", "", nil, nil) }
	first := run()
	if first.Status != "finished" || first.Steps != 1 || first.Usage["input_tokens"] != 20 || first.Usage["output_tokens"] != 7 {
		t.Fatalf("first run: %+v", first)
	}
	warm := run()
	if !reflect.DeepEqual(first, warm) {
		t.Errorf("in-memory replay: %+v", warm)
	}
	if warm.Usage != nil {
		warm.Usage["input_tokens"] = 0
	}
	if !reflect.DeepEqual(first, run()) {
		t.Error("caller modified stored replay")
	}
	second := s.RunTurn(t.Context(), "second", "other", "", nil, nil)
	if second.Usage["input_tokens"] != 40 {
		t.Fatalf("second run: %+v", second)
	}
	cold := run()
	if !reflect.DeepEqual(first, cold) || requests.Load() != 2 || s.LastRunID() != second.RunID {
		t.Fatalf("persisted replay: %+v requests=%d", cold, requests.Load())
	}
}
