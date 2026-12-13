package app

import (
	"context"
	"testing"
	"time"
)

func TestCancellationUnblocksPendingConfirmation(t *testing.T) {
	r, err := NewRuntime(portRuntimeConfig(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sent := make(chan struct{})
	a, err := s.admitTurn(ctx, cancel, "test", "id", "", nil, func(kind string, _ map[string]any) {
		if kind == "confirm_request" {
			close(sent)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() { done <- r.requestConfirmation(s, "example") }()
	select {
	case <-sent:
	case <-time.After(time.Second):
		t.Fatal("no confirmation request")
	}
	s.CancelRun()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("cancellation approved tool")
		}
	case <-time.After(time.Second):
		r.ResolveConfirmation("", a.id, false)
		<-done
		t.Fatal("confirmation kept waiting after cancellation")
	}
}
