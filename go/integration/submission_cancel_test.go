package integration

import (
	"net/http/httptest"
	"testing"
	"time"

	"agentnexus/internal/server"
	"github.com/gorilla/websocket"
)

func sendTurnFrame(t *testing.T, c *websocket.Conn, frame map[string]any) {
	t.Helper()
	if err := c.WriteJSON(frame); err != nil {
		t.Fatal(err)
	}
}

func TestCancelMatchesBothSubmissionAndSession(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	provider := stoppingProvider{started: make(chan struct{})}
	s.Agent.Client.Provider = provider
	api := httptest.NewServer(server.New(r, "127.0.0.1", 0, "").Handler())
	defer api.Close()
	owner := openTurnSocket(t, api.URL, s.ID, "")
	spectator := openTurnSocket(t, api.URL, s.ID, "")
	observer := openTurnSocket(t, api.URL, s.ID, "")
	foreign := openTurnSocket(t, api.URL, other.ID, "")
	sendTurnFrame(t, owner, map[string]any{"type": "send_message", "content": "hold", "client_message_id": "active"})
	select {
	case <-provider.started:
	case <-time.After(3 * time.Second):
		t.Fatal("active task did not start")
	}
	id := s.CurrentRunID()
	sendTurnFrame(t, observer, map[string]any{"type": "send_message", "content": "busy", "client_message_id": "rejected"})
	if got := readTurnFrame(t, observer); got["code"] != "busy" {
		t.Fatalf("second request: %v", got)
	}
	for _, tc := range []struct {
		conn   *websocket.Conn
		params map[string]any
	}{
		{spectator, map[string]any{"type": "cancel"}},
		{observer, map[string]any{"type": "cancel", "client_message_id": "rejected"}},
		{observer, map[string]any{"type": "cancel", "client_message_id": "rejected", "run_id": id}},
		{observer, map[string]any{"type": "cancel"}},
		{foreign, map[string]any{"type": "cancel", "run_id": id}},
	} {
		sendTurnFrame(t, tc.conn, tc.params)
		got := readTurnFrame(t, tc.conn)
		if got["status"] != "not_running" || got["matched"] != false {
			t.Fatalf("unexpected cancellation for %v: %v", tc.params, got)
		}
	}
	if result := postTurn(t, api.URL+"/api/session/"+s.ID+"/submissions/rejected/cancel", nil); result["matched"] != false {
		t.Fatalf("HTTP cancelled a rejected submission: %v", result)
	}
	if !s.IsRunning() {
		t.Fatal("unrelated cancellation interrupted active run")
	}
	sendTurnFrame(t, observer, map[string]any{"type": "cancel", "run_id": id})
	if got := readTurnFrame(t, observer); got["status"] != "cancelled" || got["run_id"] != id || got["matched"] != true {
		t.Fatalf("matching cancellation: %v", got)
	}
	for {
		if got := readTurnFrame(t, owner); got["type"] == "done" {
			if got["status"] != "interrupted" || got["run_id"] != id {
				t.Fatal(got)
			}
			break
		}
	}
}

func TestWebSocketCancelBeforeAck(t *testing.T) {
	for _, key := range []string{"unacknowledged", ""} {
		t.Run("key="+key, func(t *testing.T) {
			r, w, _, _ := newRuntime(t)
			s, err := r.CreateSession("", "", w)
			if err != nil {
				t.Fatal(err)
			}
			s.Agent.Client.Provider = stoppingProvider{started: make(chan struct{})}
			api := httptest.NewServer(server.New(r, "127.0.0.1", 0, "").Handler())
			defer api.Close()
			c := openTurnSocket(t, api.URL, s.ID, "")
			sendTurnFrame(t, c, map[string]any{"type": "send_message", "content": "hold", "client_message_id": key})
			sendTurnFrame(t, c, map[string]any{"type": "cancel", "client_message_id": key})
			var id string
			cancelled, done := false, false
			for !cancelled || !done {
				frame := readTurnFrame(t, c)
				switch frame["type"] {
				case "message_ack":
					id, _ = frame["run_id"].(string)
				case "cancelled":
					if id == "" || frame["run_id"] != id || frame["matched"] != true {
						t.Fatalf("cancel overtook admission for run %q: %v", id, frame)
					}
					cancelled = true
				case "done":
					if frame["run_id"] != id || frame["status"] != "interrupted" {
						t.Fatalf("unexpected terminal state: %v", frame)
					}
					done = true
				}
			}
		})
	}
}

func TestRemovedSessionCannotStartWorkAfterRestore(t *testing.T) {
	r, w, _, provider := newRuntime(t)
	old, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	deleted, skipped := r.DeleteSessions([]string{old.ID})
	if len(deleted) != 1 || len(skipped) != 0 {
		t.Fatalf("deleted %v, skipped %v", deleted, skipped)
	}
	current, err := r.RestoreSession(old.ID, w)
	if err != nil {
		t.Fatal(err)
	}
	stale := old.RunTurn(t.Context(), "request", "id", "", nil, nil)
	receipt, err := r.MemoryStore.GetSubmission(old.ID, "id")
	if stale.Code == "" || err != nil || receipt != nil || provider.count() != 0 {
		t.Fatalf("removed session ran work: %+v, receipt=%v, err=%v, calls=%d", stale, receipt, err, provider.count())
	}
	if result := current.RunTurn(t.Context(), "request", "id", "", nil, nil); result.Status != "finished" || provider.count() != 1 {
		t.Fatal(result)
	}
}
