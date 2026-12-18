package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"agentnexus/internal/tools"
)

func TestSessionAuditDiscardsPayloadsAndKeepsOutcomes(t *testing.T) {
	r := portAppRuntime(t, portMockLLM(t, "unused"), "audit")
	s := portSession(t, r, t.TempDir())
	registry := s.Agent.Registry
	meta := tools.ToolMeta{Name: "probe", Enabled: true, AuditEnabled: true, RiskLevel: tools.RiskMedium}
	if err := registry.Register(meta, func(args map[string]any) (any, error) {
		if args["fail"] == true {
			return nil, errors.New("private-error")
		}
		return "private-result", nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, fail := range []bool{false, true} {
		value, err := registry.Invoke("probe", map[string]any{"content": "private-params", "fail": fail}, "react_agent")
		if fail && (err == nil || err.Error() != "private-error") || !fail && (err != nil || value != "private-result") {
			t.Fatalf("tool outcome changed: %v %v", value, err)
		}
	}
	entries := registry.AuditLog()
	encoded, err := json.Marshal(entries)
	if err != nil || strings.Contains(string(encoded), "private-") {
		t.Fatalf("audit retained private data: %s %v", encoded, err)
	}
	if len(entries) != 2 || entries[0].Status != "ok" || entries[1].Status != "error" || entries[1].RiskLevel != "medium" || entries[1].Error == nil {
		t.Fatalf("lost audit metadata: %+v", entries)
	}
}

func TestChildToolAuditBelongsToParentSession(t *testing.T) {
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if requests.Add(1) != 1 {
			portSSEContent(w, "done")
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"list","type":"function","function":{"name":"file_list","arguments":"{}"}}]}}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	r := portAppRuntime(t, provider.URL, "audit")
	a := portSession(t, r, t.TempDir())
	b := portSession(t, r, a.Workspace)
	if _, err := a.Agent.Registry.Invoke("subagent_run", map[string]any{"task": "list files", "session_id": b.ID}, "react_agent"); err != nil {
		t.Fatal(err)
	}
	entries := a.Agent.Registry.AuditLog()
	if len(entries) != 2 || entries[0].ToolName != "file_list" || entries[0].Caller != "subagent_explorer" || entries[1].ToolName != "subagent_run" {
		t.Fatalf("parent audit: %+v", entries)
	}
	if len(b.Agent.Registry.AuditLog()) != 0 || len(r.AuditSnapshot()) != 0 {
		t.Fatal("child audit reached another session or global log")
	}
}
