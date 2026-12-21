package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTimelineProjection(t *testing.T) {
	rt := newTestRuntime(t, nil)
	db := rt.MemoryDB()
	server := newTestServer(t, rt)
	for i, kind := range []string{"token", "token", "reasoning", "tool_done", "token", "run_recovery"} {
		payload := map[string]any{"content": "字", "answer": "private", "status": "partial"}
		if err := db.RecordEvent("s", "r", int64(i+1), kind, payload, 1); err != nil {
			t.Fatal(err)
		}
	}
	url := server.URL + "/api/session/s/events?agent_id=main&run_id=r"
	first := getJSON(t, url+"&view=timeline&limit=3")
	events := first["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["event_type"] != "token_summary" || first["has_more"] != true {
		t.Fatalf("first=%v", first)
	}
	p := events[0].(map[string]any)["payload"].(map[string]any)
	if p["chunks"] != float64(3) || p["content_chars"] != float64(2) || p["reasoning_chars"] != float64(1) || p["content"] != nil {
		t.Fatal(p)
	}
	second := getJSON(t, url+fmt.Sprintf("&view=timeline&after=%.0f", first["last_id"]))
	events = second["events"].([]any)
	if len(events) != 3 || events[2].(map[string]any)["event_type"] != "run_finished" {
		t.Fatal(second)
	}
	summary := events[2].(map[string]any)["payload"].(map[string]any)
	if summary["answer"] != nil || summary["status"] != "partial" {
		t.Fatal(summary)
	}
	raw := getJSON(t, url+"&view=raw")
	if len(raw["events"].([]any)) != 5 {
		t.Fatal(raw)
	}
	replay, err := db.ResumeEvents("s", "r", 0, 100)
	if err != nil || len(replay) != 5 || replay[0].Payload["content"] != "字" {
		t.Fatal(replay, err)
	}
}

func TestTimelineModelAndChild(t *testing.T) {
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sseContent(w, "pong")
	}))
	defer llm.Close()
	rt := newTestRuntime(t, map[string]any{"llm_model_id": "timeline-model", "llm_base_url": llm.URL + "/v1", "llm_api_key": t.Name(), "model_tool_calling": true})
	server := newTestServer(t, rt)
	s, err := rt.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first := s.RunTurn(t.Context(), "hi", "", "", nil, nil)
	if _, err := s.Agent.Registry.Invoke("subagent_run", map[string]any{"task": "child"}, "react_agent"); err != nil {
		t.Fatal(err)
	}
	record := rt.Subagents(s.ID)[0]
	sid := record["id"].(string)
	child := record["child_run_id"].(string)
	base := server.URL + "/api/session/" + s.ID
	for id, run := range map[string]string{"main": first.RunID, sid: child} {
		data := getJSON(t, base+"/events?view=timeline&agent_id="+id)
		seen := false
		for _, raw := range data["events"].([]any) {
			row := raw.(map[string]any)
			if row["run_id"] != run {
				t.Fatal("mixed agent events")
			}
			p := row["payload"].(map[string]any)
			if p["event"] == "LLM_CALL" && p["model"] == "timeline-model" && p["latency_ms"] != nil {
				seen = true
			}
		}
		if !seen {
			t.Errorf("no model metrics for %s", id)
			continue
		}
		if getJSON(t, base+"/context/"+run+"/1?agent_id="+id)["messages"] == nil {
			t.Fatal("missing snapshot")
		}
	}
	if code, _ := doJSON(t, http.MethodGet, base+"/context/"+first.RunID+"/1?agent_id="+sid, nil); code != 404 {
		t.Errorf("parent context exposed in child view: %d", code)
	}
}
