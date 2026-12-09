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
