package server

import (
	"fmt"
	"net/http"
	"testing"
)

func TestSessionEventsLimitResultsToRequestedRun(t *testing.T) {
	runtime := newTestRuntime(t, nil)
	server := newTestServer(t, runtime)
	for _, row := range []struct {
		session string
		run     string
		seq     int64
	}{
		{"session-a", "previous", 1},
		{"session-b", "selected", 1},
		{"session-a", "selected", 1},
		{"session-a", "previous", 2},
		{"session-a", "selected", 2},
	} {
		if err := runtime.MemoryDB().RecordEvent(row.session, row.run, row.seq, "tool_done", nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	url := server.URL + "/api/session/session-a/events?run_id=selected&limit=1"
	status, first := doJSON(t, http.MethodGet, url, nil)
	if status != http.StatusOK {
		t.Fatalf("status %d, body %v", status, first)
	}
	rows := first["events"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["run_id"] != "selected" || first["last_id"] != 3.0 {
		t.Fatalf("first page: %v", first)
	}
	status, second := doJSON(t, http.MethodGet, fmt.Sprintf("%s&after=%.0f", url, first["last_id"]), nil)
	if status != http.StatusOK || second["count"] != 1.0 || second["last_id"] != 5.0 {
		t.Fatalf("status %d, second page: %v", status, second)
	}
}
