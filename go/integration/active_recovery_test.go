package integration

import "testing"

func TestActiveRecoveryDoesNotReuseTheLastAnswer(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	s.RunTurn(t.Context(), "before", "id1", "", nil, nil)
	var running map[string]any
	second := s.RunTurn(t.Context(), "after", "id2", "", nil, func(kind string, frame map[string]any) {
		if kind == "run_started" {
			running = s.Recovery()
		}
	})
	if running["run_id"] != second.RunID || running["question"] != "after" || running["status"] != "running" || running["answer"] != "" {
		t.Errorf("wrong recovery for active run: %+v", running)
	}
	if s.Agent.OnEvent != nil {
		t.Error("completed run retains event callback")
	}
}
