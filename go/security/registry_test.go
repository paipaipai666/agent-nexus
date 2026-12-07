package security

import (
	"strings"
	"testing"

	"agentnexus/internal/tools"
)

func registerTestTool(t *testing.T, registry *tools.Registry, meta tools.ToolMeta, fn tools.ToolFunc) {
	t.Helper()
	meta.Enabled = true
	if err := registry.Register(meta, fn); err != nil {
		t.Fatalf("register %s: %v", meta.Name, err)
	}
}

func TestRegistryRBACBlocksUnauthorizedCallers(t *testing.T) {
	registry := tools.NewRegistry()
	registerTestTool(t, registry, tools.ToolMeta{
		Name: "admin_tool", AllowedAgents: []string{"admin"}, RiskLevel: tools.RiskHigh,
	}, func(map[string]any) (any, error) { return "admin_result", nil })

	for _, caller := range []string{"react_agent", "subagent_explorer", "subagent_subagent_nested"} {
		_, err := registry.Invoke("admin_tool", map[string]any{}, caller)
		if err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Fatalf("caller %q was not denied: %v", caller, err)
		}
	}
	result, err := registry.Invoke("admin_tool", map[string]any{}, "admin")
	if err != nil || result != "admin_result" {
		t.Fatalf("admin caller denied: %v %v", result, err)
	}
}

func TestRegistryWildcardAndAllowedAgents(t *testing.T) {
	registry := tools.NewRegistry()
	registerTestTool(t, registry, tools.ToolMeta{Name: "wildcard_tool", AllowedAgents: []string{"*"}},
		func(map[string]any) (any, error) { return "wildcard_result", nil })
	registerTestTool(t, registry, tools.ToolMeta{
		Name: "multi_tool", AllowedAgents: []string{"react_agent", "subagent_explorer"},
	}, func(map[string]any) (any, error) { return "multi_result", nil })

	for _, caller := range []string{"react_agent", "subagent_explorer", "admin", "any_random_caller"} {
		if result, err := registry.Invoke("wildcard_tool", map[string]any{}, caller); err != nil || result != "wildcard_result" {
			t.Fatalf("wildcard denied %q: %v %v", caller, result, err)
		}
	}
	if result, err := registry.Invoke("multi_tool", map[string]any{}, "subagent_explorer"); err != nil || result != "multi_result" {
		t.Fatalf("allowed subagent denied: %v %v", result, err)
	}
	if _, err := registry.Invoke("multi_tool", map[string]any{}, "subagent_analyst"); err == nil {
		t.Fatal("unlisted caller was allowed")
	}
}

func TestRegistryHITLBlocksWithoutApprover(t *testing.T) {
	registry := tools.NewRegistry()
	registerTestTool(t, registry, tools.ToolMeta{Name: "risky_tool", RequireHITL: true},
		func(map[string]any) (any, error) { return "executed", nil })

	result, err := registry.Invoke("risky_tool", map[string]any{}, "react_agent")
	if err != nil {
		t.Fatalf("hitl invoke: %v", err)
	}
	if !strings.Contains(strings.ToLower(strings.TrimSpace(toString(result))), "blocked") {
		t.Fatalf("HITL without approver did not block: %v", result)
	}
}

func toString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func TestRegistryRateLimitIsEnforced(t *testing.T) {
	registry := tools.NewRegistry()
	registerTestTool(t, registry, tools.ToolMeta{Name: "limited", RateLimitPerMin: 2},
		func(map[string]any) (any, error) { return "ok", nil })

	for i := 0; i < 2; i++ {
		if _, err := registry.Invoke("limited", map[string]any{}, "agent"); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	_, err := registry.Invoke("limited", map[string]any{}, "agent")
	if err == nil || !strings.Contains(err.Error(), "Rate limit exceeded") {
		t.Fatalf("rate limit not enforced: %v", err)
	}
}

func TestRegistryAuditRedactsSecretsButKeepsCaller(t *testing.T) {
	registry := tools.NewRegistry()
	registerTestTool(t, registry, tools.ToolMeta{Name: "audit_tool", AuditEnabled: true},
		func(map[string]any) (any, error) { return "ok", nil })

	params := map[string]any{
		"api_key":  "sk-super-secret",
		"password": "hunter2",
		"nested":   map[string]any{"token": "nested-token"},
		"safe":     "visible",
	}
	caller := "agent; DROP TABLE --"
	if _, err := registry.Invoke("audit_tool", params, caller); err != nil {
		t.Fatalf("invoke: %v", err)
	}

	entry := registry.AuditLog()[0]
	if entry.Caller != caller {
		t.Fatalf("caller not preserved: %q", entry.Caller)
	}
	for _, secret := range []string{"sk-super-secret", "hunter2", "nested-token"} {
		if strings.Contains(entry.Params, secret) {
			t.Fatalf("secret %q leaked into audit params: %q", secret, entry.Params)
		}
	}
	if !strings.Contains(entry.Params, "[REDACTED]") {
		t.Fatalf("audit params were not redacted: %q", entry.Params)
	}
	if !strings.Contains(entry.Params, "visible") {
		t.Fatalf("non-sensitive value removed: %q", entry.Params)
	}
}

func TestRegistryRejectsUnknownAndDisabledTools(t *testing.T) {
	registry := tools.NewRegistry()
	if _, err := registry.Invoke("nonexistent_tool", map[string]any{}, "agent"); err == nil {
		t.Fatal("unknown tool was invoked")
	}

	disabled := tools.ToolMeta{Name: "disabled_tool", Enabled: false}
	if err := registry.Register(disabled, func(map[string]any) (any, error) { return "no", nil }); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := registry.Invoke("disabled_tool", map[string]any{}, "agent"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("disabled tool not rejected: %v", err)
	}
}
