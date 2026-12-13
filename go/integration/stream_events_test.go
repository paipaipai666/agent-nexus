package integration

import (
	"context"
	"strings"
	"testing"

	"agentnexus/internal/llm"
)

type burstProvider struct {
	count  int
	cancel context.CancelFunc
}

func (p burstProvider) StreamChat(ctx context.Context, req llm.Request) (llm.StreamResult, error) {
	for i := 0; i < p.count; i++ {
		req.OnToken("x", false)
	}
	if p.cancel != nil {
		p.cancel()
		return llm.StreamResult{}, ctx.Err()
	}
	return llm.StreamResult{Text: strings.Repeat("x", p.count), FinishReason: "stop"}, nil
}

func TestLiveStreamPrecedesStorageAndFlushesTail(t *testing.T) {
	for _, abort := range []bool{false, true} {
		r, w, _, _ := newRuntime(t)
		s, e := r.CreateSession("", "", w)
		if e != nil {
			t.Fatal(e)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		provider := burstProvider{count: 139}
		if abort {
			provider.cancel = cancel
		}
		s.Agent.Client.Provider = provider
		events := 0
		var runID string
		result := s.RunTurn(ctx, "burst?", "b", "", nil, func(kind string, data map[string]any) {
			if kind == "message_ack" {
				runID, _ = data["run_id"].(string)
			}
			if kind != "token" {
				return
			}
			events++
			if data["seq"] != events {
				t.Errorf("seq %v want %d", data["seq"], events)
			}
			if events == 1 {
				if runID == "" || data["run_id"] != runID {
					t.Errorf("stream run %v does not match admission %q", data["run_id"], runID)
				}
				var count int
				err := r.MemoryStore.DB.QueryRow("SELECT COUNT(*) FROM session_events WHERE event_type='token'").Scan(&count)
				if err != nil || count != 0 {
					t.Errorf("first fragment already blocked on a write: %d %v", count, err)
				}
			}
		})
		rows, err := r.MemoryStore.ListRunEvents(s.ID, result.RunID, 0, 200)
		if err != nil || events != 139 || len(rows) != events {
			t.Fatalf("abort=%v live=%d stored=%d err=%v", abort, events, len(rows), err)
		}
		for i, row := range rows {
			if row.Seq != int64(i+1) || row.Payload["content"] != "x" {
				t.Fatal(row)
			}
		}
		r.Close()
	}
}

func TestTimelineFailureIsVisibleAndDoesNotLoseAnswer(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, e := r.CreateSession("", "", w)
	if e != nil {
		t.Fatal(e)
	}
	_, e = r.MemoryStore.DB.Exec("CREATE TEMP TRIGGER fail_token BEFORE INSERT ON session_events WHEN NEW.event_type='token' BEGIN SELECT RAISE(ABORT,'event write failure'); END")
	if e != nil {
		t.Fatal(e)
	}
	result := s.RunTurn(t.Context(), "hi", "test", "", nil, nil)
	rec := s.Recovery()
	if !result.Persist || result.Answer != "pong" || rec["timeline_error"] == nil {
		t.Fatalf("recovery %v", rec)
	}
}
