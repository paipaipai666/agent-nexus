package tools

import (
	"errors"
	"strings"
	"testing"
)

func resultTool(value any) (any, error) {
	return value, nil
}

func TestAuditLogRecordsResultSummary(t *testing.T) {
	registry := NewRegistry()
	meta := ToolMeta{Name: "probe", Enabled: true, AuditEnabled: true, ParamSchema: map[string]any{"type": "object", "properties": map[string]any{}}}
	if err := registry.Register(meta, func(map[string]any) (any, error) {
		return resultTool(map[string]any{"status": "ok", "api_key": "secret-value"})
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := registry.Invoke("probe", map[string]any{}, "react_agent"); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	audit := registry.AuditLog()
	if len(audit) != 1 {
		t.Fatalf("audit entries %d", len(audit))
	}
	if audit[0].ResultSummary == "" {
		t.Fatal("result summary is empty")
	}
	if strings.Contains(audit[0].ResultSummary, "secret-value") {
		t.Fatalf("result summary leaked a sensitive value: %s", audit[0].ResultSummary)
	}
	if !strings.Contains(audit[0].ResultSummary, "ok") {
		t.Fatalf("result summary missing content: %s", audit[0].ResultSummary)
	}
}

func TestAuditLogKeepsSummaryEmptyOnError(t *testing.T) {
	registry := NewRegistry()
	meta := ToolMeta{Name: "failing", Enabled: true, AuditEnabled: true, ParamSchema: map[string]any{"type": "object", "properties": map[string]any{}}}
	if err := registry.Register(meta, func(map[string]any) (any, error) {
		return nil, errors.New("boom")
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := registry.Invoke("failing", map[string]any{}, "react_agent"); err == nil {
		t.Fatal("expected error")
	}
	audit := registry.AuditLog()
	if len(audit) != 1 || audit[0].ResultSummary != "" {
		t.Fatalf("audit entry %+v", audit)
	}
	if audit[0].Error == nil || *audit[0].Error != "boom" {
		t.Fatalf("audit error not recorded: %+v", audit[0])
	}
}
