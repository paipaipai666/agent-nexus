package integration

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"agentnexus/internal/server"
)

func TestRunResumeUsesSequenceAndPaginatesBeforeSending(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.New(r, "127.0.0.1", 0, "").Handler())
	defer api.Close()
	db := r.MemoryStore.DB
	for _, id := range []string{"old", "current"} {
		_, err = db.Exec("WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<2051) INSERT INTO session_events(session_id,run_id,seq,ts,event_type,payload) SELECT ?,?,i,0,'thinking','{}' FROM n", s.ID, id)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = r.MemoryStore.RecordEvent(s.ID, "current", 2052, "tool_start", map[string]any{"name": "todo_list", "id": "tool-1"}, 1); err != nil {
		t.Fatal(err)
	}
	for _, cursor := range []int{0, 5, 2049, 2052} {
		c := openTurnSocket(t, api.URL, s.ID, fmt.Sprintf("?resumeRunId=current&resumeEventsFrom=%d", cursor))
		if err = c.WriteJSON(map[string]any{"type": "ping"}); err != nil {
			t.Fatal(err)
		}
		for seq := cursor + 1; seq <= 2052; seq++ {
			frame := readTurnFrame(t, c)
			if frame["seq"] != float64(seq) || frame["run_id"] != "current" {
				t.Fatalf("cursor %d at seq %d: %v", cursor, seq, frame)
			}
			if seq == 2052 && (frame["type"] != "tool_call" || frame["tool_name"] != "todo_list" || frame["tool_call_id"] != "tool-1") {
				t.Fatal(frame)
			}
		}
		if frame := readTurnFrame(t, c); frame["type"] != "pong" {
			t.Fatal(frame)
		}
		c.Close()
	}
	rows, err := r.MemoryStore.ListRunEvents(s.ID, "current", 2053, 1)
	if err != nil || len(rows) != 1 || rows[0].ID != 2054 {
		t.Fatalf("HTTP id cursor changed: %v %v", rows, err)
	}
}
