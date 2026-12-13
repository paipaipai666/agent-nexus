package integration

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/app"
	"agentnexus/internal/server"
	"github.com/gorilla/websocket"
)

func openTurnSocket(t *testing.T, url, sid, query string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(url, "http")+"/api/ws/agent/"+sid+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	return conn
}

func readTurnFrame(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	var frame map[string]any
	if err := c.ReadJSON(&frame); err != nil {
		t.Fatal(err)
	}
	return frame
}

func postTurn(t *testing.T, url string, body map[string]any) map[string]any {
	t.Helper()
	code, v, err := integrationJSONRequest("POST", url, body)
	if err != nil || code != http.StatusOK {
		t.Fatalf("post %s: %d %v %v", url, code, v, err)
	}
	return v
}

func TestSameSubmissionIsExecutedOnceAcrossTransportsAndRestarts(t *testing.T) {
	r, w, _, llm := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"type": "send_message", "session_id": s.ID, "content": "original", "client_message_id": "k"}
	api := httptest.NewServer(server.New(r, "127.0.0.1", 0, "").Handler())
	defer api.Close()
	first := postTurn(t, api.URL+"/api/chat", body)
	retry := func(url string) {
		conn := openTurnSocket(t, url, s.ID, "")
		if err := conn.WriteJSON(body); err != nil {
			t.Fatal(err)
		}
		ack := readTurnFrame(t, conn)
		if ack["type"] != "message_ack" || ack["run_id"] != first["run_id"] {
			t.Fatalf("ack %v", ack)
		}
		for {
			frame := readTurnFrame(t, conn)
			if frame["type"] == "done" {
				if frame["answer"] != "pong" {
					t.Fatal(frame)
				}
				break
			}
		}
		conn.Close()
		if llm.count() != 1 {
			t.Errorf("calls after ws retry = %d", llm.count())
		}
	}
	retry(api.URL)
	api.Close()
	r.Close()
	restarted, err := app.NewRuntime(r.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	s, err = restarted.RestoreSession(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	next := httptest.NewServer(server.New(restarted, "127.0.0.1", 0, "").Handler())
	defer next.Close()
	if result := postTurn(t, next.URL+"/api/chat", body); result["answer"] != "pong" || result["run_id"] != first["run_id"] || llm.count() != 1 {
		t.Errorf("restarted %+v calls=%d", result, llm.count())
	}
	retry(next.URL)
	messages, err := s.Version.GetMessages(0)
	if err != nil || len(messages) != 2 {
		t.Errorf("messages %d %v", len(messages), err)
	}
	cps, err := s.Version.ListCheckpoints(5)
	if err != nil || len(cps) != 1 {
		t.Errorf("checkpoints %d %v", len(cps), err)
	}
	body["content"] = "other"
	if code, _, _ := integrationJSONRequest("POST", next.URL+"/api/chat", body); code != http.StatusConflict {
		t.Errorf("conflict = %d", code)
	}
}

func TestClaimWithoutOutcomeCannotRepeatWork(t *testing.T) {
	r, w, _, p := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	id, fresh, err := s.ClaimSubmission("k", "question", nil)
	if !fresh || err != nil {
		t.Fatal(err)
	}
	got := s.RunTurn(t.Context(), "question", "k", "", nil, nil)
	if got.Status != "interrupted" || got.RunID != id || p.count() != 0 {
		t.Fatalf("incomplete claim reexecuted: %+v, calls %d", got, p.count())
	}
}

func TestConcurrentSubmissionReturnsRunningAndDoesNotReserveBusyIDs(t *testing.T) {
	r, w, _, p := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan app.TurnResult, 1)
	go func() {
		done <- s.RunTurn(t.Context(), "first", "k", "", nil, func(kind string, m map[string]any) {
			if kind == "run_started" {
				close(started)
				<-release
			}
		})
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("not started")
	}
	active := s.RunTurn(t.Context(), "first", "k", "", nil, nil)
	busy := s.RunTurn(t.Context(), "second", "k2", "", nil, nil)
	existing, e := s.Version.Store.GetSubmission(s.ID, "k2")
	close(release)
	first := <-done
	if active.Status != "running" || active.RunID != first.RunID || busy.Status != "busy" || existing != nil || e != nil || p.count() != 1 {
		t.Fatalf("active=%+v busy=%+v reserved=%v err=%v", active, busy, existing, e)
	}
}
