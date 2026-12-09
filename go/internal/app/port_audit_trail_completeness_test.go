package app

import (
	"agentnexus/internal/observability"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/tools"
)

// Ports tests/unit/test_audit_trail_completeness.py against tools.Registry and
// app.Runtime audit state.
func TestToolInvocationLoggedPort(t *testing.T) {
	registry := tools.NewRegistry()
	for index := range 3 {
		name := fmt.Sprintf("tool_%d", index)
		err := registry.Register(tools.ToolMeta{
			Name: name, Description: "Tool " + name,
			ParamSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			RiskLevel:   tools.RiskLow, AuditEnabled: true, Enabled: true,
		}, func(map[string]any) (any, error) { return index, nil })
		if err != nil {
			t.Fatalf("register: %v", err)
		}
	}
	if _, err := registry.Invoke("tool_0", map[string]any{}, "test"); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	entries := registry.AuditLog()
	if len(entries) != 1 {
		t.Fatalf("expected one audit entry, got %+v", entries)
	}
	entry := entries[0]
	if entry.ToolName != "tool_0" || entry.Caller != "test" {
		t.Fatalf("audit entry %+v", entry)
	}
	if entry.Error != nil || entry.SchemaValid != "passed" {
		t.Fatalf("success audit entry %+v", entry)
	}
}

func TestRBACDenialLoggedPort(t *testing.T) {
	registry := tools.NewRegistry()
	if err := registry.Register(tools.ToolMeta{
		Name: "admin_tool", Description: "Admin only",
		ParamSchema: map[string]any{}, RiskLevel: tools.RiskHigh,
		AllowedAgents: []string{"admin"}, AuditEnabled: true, Enabled: true,
	}, func(map[string]any) (any, error) { return "admin_result", nil }); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := registry.Invoke("admin_tool", map[string]any{}, "unauthorized"); err == nil {
		t.Fatal("expected RBAC denial")
	}
	entries := registry.AuditLog()
	if len(entries) != 1 {
		t.Fatalf("expected denial audit entry, got %+v", entries)
	}
	if entries[0].Error == nil || entries[0].Caller != "unauthorized" || entries[0].Gate != "rbac" || entries[0].SchemaValid != "" {
		t.Fatalf("denial audit entry %+v", entries[0])
	}
}

func TestPrivilegeEscalationAttemptLoggedPort(t *testing.T) {
	registry := tools.NewRegistry()
	if err := registry.Register(tools.ToolMeta{
		Name: "admin_only", Description: "Admin only",
		ParamSchema: map[string]any{}, RiskLevel: tools.RiskHigh,
		AllowedAgents: []string{"admin"}, AuditEnabled: true, Enabled: true,
	}, func(map[string]any) (any, error) { return "admin_result", nil }); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := registry.Invoke("admin_only", map[string]any{}, "user"); err == nil {
		t.Fatal("expected privilege escalation denial")
	}
	entries := registry.AuditLog()
	if len(entries) != 1 || entries[0].Caller != "user" {
		t.Fatalf("escalation audit entry %+v", entries)
	}
	if entries[0].Error == nil || !strings.Contains(*entries[0].Error, "not allowed") {
		t.Fatalf("escalation error not recorded: %+v", entries[0])
	}
}

func TestBlockedCommandReturnsBlockedMessagePort(t *testing.T) {
	toolkit := tools.NewToolkit(&config.Config{ShellEnabled: true}, t.TempDir())
	for _, command := range []string{"rm -rf /", "shutdown -s", "reboot"} {
		result, err := toolkit.ShellExec(map[string]any{"command": command})
		if err != nil {
			t.Fatalf("%s: unexpected error %v", command, err)
		}
		text, _ := result.(string)
		if !strings.Contains(text, "[blocked]") {
			t.Fatalf("%s should be blocked, got %q", command, text)
		}
	}
}

func TestSafeCommandPassesPort(t *testing.T) {
	toolkit := &tools.Toolkit{Workspace: t.TempDir(), Config: &config.Config{}}
	for _, command := range []string{"echo hello", "git status", "go test ./..."} {
		if blocked := toolkit.CheckBlacklist(command); blocked != "" {
			t.Fatalf("%q blocked: %s", command, blocked)
		}
	}
	if blocked := toolkit.CheckBlacklist("rm -rf /"); blocked == "" {
		t.Fatal("destructive command not blocked")
	}
}

func TestAuditLogPersistencePort(t *testing.T) {
	directory := t.TempDir()
	log := observability.NewAuditLog(directory)
	log.Append(map[string]any{"tool": "file_read", "caller": "react_agent"})
	files, err := filepath.Glob(filepath.Join(directory, "audit_*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("audit files = %v err=%v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(raw), "file_read") {
		t.Fatalf("audit content = %q err=%v", raw, err)
	}
}
