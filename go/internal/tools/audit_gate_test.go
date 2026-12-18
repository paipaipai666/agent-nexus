package tools

import (
	"testing"
	"time"
)

func gateMeta(name string) ToolMeta {
	return ToolMeta{
		Name: name, Enabled: true, AuditEnabled: true, TimeoutSec: 5, RiskLevel: RiskLow,
		ParamSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": map[string]any{"type": "string"}},
			"required":   []any{"path"},
		},
	}
}

func TestUnresolvedReviewNeverDispatches(t *testing.T) {
	for _, decision := range []ApprovalDecision{ApprovalTimedOut, ApprovalMissing, ApprovalDenied, ApprovalCancelled, "unknown"} {
		t.Run(string(decision), func(t *testing.T) {
			registry := NewRegistry()
			registry.SetApprovalHandler(func(summary string) ApprovalDecision { return decision })
			meta := gateMeta("guarded")
			meta.RequireHITL = true
			if err := registry.Register(meta, func(map[string]any) (any, error) {
				t.Error("tool executed without approval")
				return nil, nil
			}); err != nil {
				t.Fatal(err)
			}
			_, err := registry.InvokeContext(t.Context(), meta.Name, map[string]any{"path": "x"}, "agent")
			entries := registry.AuditLog()
			want := decision
			if want == "unknown" {
				want = ApprovalMissing
			}
			if err == nil || len(entries) != 1 || entries[0].Status != "blocked" || entries[0].Gate != "hitl" || entries[0].HITLDecision != string(want) {
				t.Fatalf("err=%v audit=%+v", err, entries)
			}
		})
	}
}

func TestApprovedToolAuditReflectsExecutionOutcome(t *testing.T) {
	registry := NewRegistry()
	registry.SetApprover(func(string) bool { return true })
	meta := gateMeta("guarded")
	meta.RequireHITL = true
	if err := registry.Register(meta, func(map[string]any) (any, error) { return "completed", nil }); err != nil {
		t.Fatal(err)
	}
	result, err := registry.Invoke(meta.Name, map[string]any{"path": "x"}, "react_agent")
	if err != nil || result != "completed" {
		t.Fatalf("result %v error %v", result, err)
	}
	entries := registry.AuditLog()
	if len(entries) != 1 || entries[0].Status != "ok" || entries[0].Gate != "" || entries[0].HITLDecision != "user_allowed" || entries[0].ResultSummary != "completed" {
		t.Fatalf("unexpected approval audit: %+v", entries)
	}
}

func TestAuditRecordsGateAndSchemaOutcome(t *testing.T) {
	slow := func(map[string]any) (any, error) { time.Sleep(1500 * time.Millisecond); return "done", nil }
	fast := func(map[string]any) (any, error) { return "done", nil }

	rbac := gateMeta("rbac_tool")
	rbac.AllowedAgents = []string{"other"}
	limited := gateMeta("rate_tool")
	limited.RateLimitPerMin = 1
	guarded := gateMeta("hitl_tool")
	guarded.RequireHITL = true
	slowTool := gateMeta("slow_tool")
	slowTool.TimeoutSec = 1

	cases := []struct {
		name        string
		meta        ToolMeta
		fn          ToolFunc
		args        map[string]any
		warmup      bool
		status      string
		gate        string
		schemaValid string
		hitl        string
	}{
		{"rbac", rbac, fast, map[string]any{"path": "x"}, false, "error", "rbac", "", ""},
		{"schema", gateMeta("schema_tool"), fast, map[string]any{}, false, "error", "schema", "failed", ""},
		{"rate_limit", limited, fast, map[string]any{"path": "x"}, true, "error", "rate_limit", "passed", ""},
		{"hitl_no_channel", guarded, fast, map[string]any{"path": "x"}, false, "blocked", "hitl", "passed", "no_channel"},
		{"timeout", slowTool, slow, map[string]any{"path": "x"}, false, "error", "timeout", "passed", ""},
		{"ok", gateMeta("ok_tool"), fast, map[string]any{"path": "x"}, false, "ok", "", "passed", ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			registry := NewRegistry()
			if err := registry.Register(testCase.meta, testCase.fn); err != nil {
				t.Fatalf("register: %v", err)
			}
			if testCase.warmup {
				_, _ = registry.Invoke(testCase.meta.Name, testCase.args, "react_agent")
			}
			_, err := registry.Invoke(testCase.meta.Name, testCase.args, "react_agent")
			if err == nil && testCase.status == "error" {
				t.Fatalf("%s should have failed", testCase.name)
			}
			entries := registry.AuditLog()
			entry := entries[len(entries)-1]
			if entry.Status != testCase.status {
				t.Errorf("status %q, want %q", entry.Status, testCase.status)
			}
			if entry.Gate != testCase.gate {
				t.Errorf("gate %q, want %q", entry.Gate, testCase.gate)
			}
			if entry.SchemaValid != testCase.schemaValid {
				t.Errorf("schema_validation %q, want %q", entry.SchemaValid, testCase.schemaValid)
			}
			if entry.HITLDecision != testCase.hitl {
				t.Errorf("hitl_decision %q, want %q", entry.HITLDecision, testCase.hitl)
			}
		})
	}
}
