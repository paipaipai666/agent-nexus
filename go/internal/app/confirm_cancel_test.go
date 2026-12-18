package app

import (
	"context"
	"testing"
	"time"

	"agentnexus/internal/tools"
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
	done := make(chan tools.ApprovalDecision, 1)
	go func() { done <- r.requestConfirmation(s, "example") }()
	select {
	case <-sent:
	case <-time.After(time.Second):
		t.Fatal("no confirmation request")
	}
	s.CancelRun()
	select {
	case decision := <-done:
		if decision != tools.ApprovalCancelled {
			t.Fatalf("cancelled approval yielded %q", decision)
		}
	case <-time.After(time.Second):
		r.ResolveConfirmation("", a.id, false)
		<-done
		t.Fatal("confirmation kept waiting after cancellation")
	}
}
