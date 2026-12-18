package server

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"agentnexus/internal/tools"
)

func TestIntQueryRejectsOverflow(t *testing.T) {
	for input, want := range map[string]int{strings.Repeat("9", 120): 7, "-1": 7, "0": 0, "08": 8} {
		request := httptest.NewRequest("GET", "/?limit="+input, nil)
		if got := intQuery(request, "limit", 7); got != want {
			t.Errorf("%s: got %d, want %d", input, got, want)
		}
	}
}

func TestAuditRouteReadsOnlyTheRequestedSession(t *testing.T) {
	r := newTestRuntime(t, nil)
	a, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.RecordAudit([]tools.AuditEntry{{ToolName: "unrelated"}})
	srv := newTestServer(t, r)
	url := srv.URL + "/api/audit"
	for path, want := range map[string]int{
		"": 400, "?session_id=": 400, "?session_id=missing": 404,
		"?session_id=" + a.ID + "&session_id=" + b.ID: 400,
	} {
		if status, _ := doJSON(t, "GET", url+path, nil); status != want {
			t.Errorf("%s: HTTP %d, want %d", path, status, want)
		}
	}
	for _, name := range []string{"probe", "guarded", "fails"} {
		meta := tools.ToolMeta{Name: name, Enabled: true, RiskLevel: tools.RiskHigh, RequireHITL: name == "guarded", AuditEnabled: true}
		if err := a.Agent.Registry.Register(meta, func(map[string]any) (any, error) {
			if name == "fails" {
				return nil, errors.New("private-error")
			}
			return "private-result", nil
		}); err != nil {
			t.Fatal(err)
		}
		_, _ = a.Agent.Registry.Invoke(name, map[string]any{"command": "private-command"}, "react_agent")
	}
	for _, id := range []string{b.ID, a.ID, a.ID} {
		status, result := doJSON(t, "GET", url+"?session_id="+id, nil)
		entries, ok := result["entries"].([]any)
		if !ok || status != 200 || result["session_id"] != id || result["count"] != float64(len(entries)) || strings.Contains(fmt.Sprint(result), "private-") {
			t.Fatalf("invalid response: %d %v", status, result)
		}
		if id == b.ID {
			if len(entries) != 0 {
				t.Errorf("unrelated records: %v", entries)
			}
			continue
		}
		if len(entries) != 3 || entries[0].(map[string]any)["tool_name"] != "probe" || entries[1].(map[string]any)["hitl_decision"] != "no_channel" || entries[2].(map[string]any)["status"] != "error" {
			t.Fatalf("incorrect records: %v", entries)
		}
	}
}

func TestAuditRouteFiltersBeforeLimitingAndValidatesBounds(t *testing.T) {
	r := newTestRuntime(t, nil)
	s, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	url := newTestServer(t, r).URL + "/api/audit?session_id=" + s.ID
	for _, name := range []string{"rare", "common"} {
		if err := s.Agent.Registry.Register(tools.ToolMeta{Name: name, AuditEnabled: true, Enabled: true}, func(map[string]any) (any, error) {
			return "ok", nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for n := range 310 {
		name := "common"
		if n%100 == 0 {
			name = "rare"
		}
		if _, err := s.Agent.Registry.Invoke(name, nil, fmt.Sprint(n)); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{"0", "-1", "101", "many", strings.Repeat("9", 120)} {
		if status, _ := doJSON(t, "GET", url+"&limit="+q, nil); status != 400 {
			t.Errorf("limit=%s returned %d", q, status)
		}
	}
	for query, want := range map[string]int{"": 50, "&limit=100": 100, "&tool=unknown": 0, "&tool=rare&limit=2": 2} {
		status, result := doJSON(t, "GET", url+query, nil)
		entries, ok := result["entries"].([]any)
		if !ok || status != 200 || len(entries) != want {
			t.Fatalf("%s: HTTP %d, got %d records", query, status, len(entries))
		}
		if want == 2 && (entries[0].(map[string]any)["caller"] != "200" || entries[1].(map[string]any)["caller"] != "300") {
			t.Fatalf("wrong order: %v", entries)
		}
	}
}
