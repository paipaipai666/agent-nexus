package integration

import (
	"bytes"
	"context"
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agentnexus/internal/llm"
	"agentnexus/internal/server"
)

type delayedTailProvider struct {
	disconnected chan struct{}
	release      chan struct{}
}

func (p delayedTailProvider) StreamChat(ctx context.Context, req llm.Request) (llm.StreamResult, error) {
	for range 64 {
		req.OnToken("a", false)
	}
	select {
	case <-ctx.Done():
		close(p.disconnected)
		<-p.release
	case <-p.release:
	}
	req.OnToken("tail", false)
	return llm.StreamResult{Text: strings.Repeat("a", 64) + "tail", FinishReason: "stop"}, ctx.Err()
}

func TestResumeFollowsActiveRunThroughLastBatch(t *testing.T) {
	for _, status := range []string{"finished", "interrupted"} {
		t.Run(status, func(t *testing.T) {
			r, w, _, _ := newRuntime(t)
			s, err := r.CreateSession("", "", w)
			if err != nil {
				t.Fatal(err)
			}
			p := delayedTailProvider{disconnected: make(chan struct{}), release: make(chan struct{})}
			release := sync.OnceFunc(func() { close(p.release) })
			defer release()
			s.Agent.Client.Provider = p
			api := httptest.NewServer(server.New(r, "127.0.0.1", 0, "").Handler())
			defer api.Close()
			c := openTurnSocket(t, api.URL, s.ID, "")
			sendTurnFrame(t, c, map[string]any{"type": "send_message", "content": "go", "client_message_id": "late"})
			id, _ := readTurnFrame(t, c)["run_id"].(string)
			for readTurnFrame(t, c)["seq"] != float64(64) {
			}
			if status == "interrupted" {
				c.Close()
				select {
				case <-p.disconnected:
				case <-time.After(3 * time.Second):
					t.Fatal("original connection was not cancelled")
				}
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				rows, err := r.MemoryStore.ResumeEvents(s.ID, id, 63, 1)
				if err != nil || time.Now().After(deadline) {
					t.Fatalf("first batch unavailable: %v", err)
				}
				if len(rows) == 1 {
					break
				}
				time.Sleep(time.Millisecond)
			}
			resume := openTurnSocket(t, api.URL, s.ID, "?resumeRunId="+id+"&resumeEventsFrom=63")
			sendTurnFrame(t, resume, map[string]any{"type": "ping"})
			if got := readTurnFrame(t, resume); got["seq"] != float64(64) {
				t.Fatalf("missing committed event: %v", got)
			}
			if got := readTurnFrame(t, resume); got["type"] != "pong" {
				t.Fatalf("resume blocked control frames: %v", got)
			}
			release()
			resume.SetReadDeadline(time.Now().Add(2 * time.Second))
			if got := readTurnFrame(t, resume); got["seq"] != float64(65) || got["content"] != "tail" {
				t.Fatalf("missing final token: %v", got)
			}
			done := readTurnFrame(t, resume)
			rec, _ := done["recovery"].(map[string]any)
			if done["type"] != "done" || done["run_id"] != id || rec["run_id"] != id || rec["status"] != status || rec["persisted"] != true {
				t.Fatalf("missing terminal recovery: %v", done)
			}
			sendTurnFrame(t, resume, map[string]any{"type": "ping"})
			if got := readTurnFrame(t, resume); got["type"] != "pong" {
				t.Fatalf("extra replay frame: %v", got)
			}
		})
	}
}

type stalledTokenListener struct {
	net.Listener
	failed chan bool
}

func (l stalledTokenListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &stalledTokenConn{Conn: conn, failed: l.failed}, nil
}

type stalledTokenConn struct {
	net.Conn
	deadline atomic.Int64
	failed   chan bool
}

func (c *stalledTokenConn) SetWriteDeadline(deadline time.Time) error {
	c.deadline.Store(deadline.UnixNano())
	return c.Conn.SetWriteDeadline(deadline)
}

func (c *stalledTokenConn) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(`"type":"token"`)) {
		c.failed <- c.deadline.Load() > 0
		return 0, os.ErrDeadlineExceeded
	}
	return c.Conn.Write(p)
}

func TestWebSocketWriteTimeoutCancelsAndFlushesRun(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	s.Agent.Client.Provider = stoppingProvider{started: make(chan struct{})}
	api := httptest.NewUnstartedServer(server.New(r, "127.0.0.1", 0, "").Handler())
	failed := make(chan bool, 1)
	api.Listener = stalledTokenListener{Listener: api.Listener, failed: failed}
	api.Start()
	defer api.Close()
	c := openTurnSocket(t, api.URL, s.ID, "")
	sendTurnFrame(t, c, map[string]any{"type": "send_message", "content": "go", "client_message_id": "timeout"})
	select {
	case bounded := <-failed:
		if !bounded {
			t.Fatal("token write had no deadline")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no token write")
	}
	for deadline := time.Now().Add(3 * time.Second); s.IsRunning(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("failed socket did not release the run")
		}
	}
	rows, err := r.MemoryStore.ResumeEvents(s.ID, s.LastRunID(), 0, 2)
	if err != nil || len(rows) != 1 || rows[0].Payload["content"] != "fragment" || s.Recovery()["status"] != "interrupted" {
		t.Fatalf("timeout lost token or final state: %v %v %v", rows, err, s.Recovery())
	}
}
