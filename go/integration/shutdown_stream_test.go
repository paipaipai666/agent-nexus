package integration

import (
	"context"
	"testing"
	"time"

	"agentnexus/internal/app"
	"agentnexus/internal/llm"
)

type stoppingProvider struct{ started chan struct{} }

func (p stoppingProvider) StreamChat(ctx context.Context, req llm.Request) (llm.StreamResult, error) {
	req.OnToken("fragment", false)
	close(p.started)
	<-ctx.Done()
	return llm.StreamResult{}, ctx.Err()
}

func TestShutdownCancelsRunAndFlushesJournalBeforeDatabaseClose(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	p := stoppingProvider{started: make(chan struct{})}
	s.Agent.Client.Provider = p
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	done := make(chan app.TurnResult, 1)
	go func() { done <- s.RunTurn(ctx, "msg", "request", "", nil, nil) }()
	select {
	case <-p.started:
	case <-ctx.Done():
		t.Fatal("model not called")
	}
	r.Close()
	if s.IsRunning() {
		cancel()
		<-done
		t.Fatal("database closed before the active run stopped")
	}
	result := <-done
	if result.Status != "interrupted" || !result.Persist {
		t.Fatalf("shutdown result %+v", result)
	}
	if got := s.RunTurn(t.Context(), "retry", "", "", nil, nil); got.Code == "" {
		t.Fatalf("turn accepted after shutdown %+v", got)
	}
	next, err := app.NewRuntime(r.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	rows, err := next.MemoryStore.ResumeEvents(s.ID, result.RunID, 0, 10)
	if err != nil || len(rows) == 0 || rows[0].Payload["content"] != "fragment" {
		t.Fatalf("missing final event %v %v", rows, err)
	}
}
