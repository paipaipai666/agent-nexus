package tools

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func registerTestTool(t *testing.T, registry *Registry, meta ToolMeta, fn ToolFunc) {
	t.Helper()
	if meta.Name == "" {
		meta.Name = "tool"
	}
	if !meta.Enabled {
		meta.Enabled = true
	}
	if err := registry.Register(meta, fn); err != nil {
		t.Fatalf("register %s: %v", meta.Name, err)
	}
}

func TestRegistryInvokeGuards(t *testing.T) {
	cases := []struct {
		name       string
		meta       ToolMeta
		params     map[string]any
		caller     string
		approver   func(string) bool
		wantErr    string
		wantResult string
		checkAudit func(*testing.T, AuditEntry)
	}{
		{
			name:    "unknown_tool",
			caller:  "agent",
			wantErr: "not found in registry",
		},
		{
			name:    "disabled_tool",
			meta:    ToolMeta{Name: "disabled", Enabled: false},
			caller:  "agent",
			wantErr: "is disabled",
		},
		{
			name:    "disallowed_agent",
			meta:    ToolMeta{Name: "restricted", AllowedAgents: []string{"other"}},
			caller:  "agent",
			wantErr: "is not allowed",
		},
		{
			name: "missing_required_param",
			meta: ToolMeta{Name: "typed", ParamSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"path": map[string]any{"type": "string"}},
				"required":   []any{"path"},
			}},
			caller:  "agent",
			wantErr: "'path' is a required property",
		},
		{
			name: "wrong_param_type",
			meta: ToolMeta{Name: "typed", ParamSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"limit": map[string]any{"type": "integer"}},
			}},
			params:  map[string]any{"limit": "many"},
			caller:  "agent",
			wantErr: "is not of type 'integer'",
		},
		{
			name:       "hitl_without_channel",
			meta:       ToolMeta{Name: "risky", RequireHITL: true},
			caller:     "agent",
			wantResult: "[blocked]",
		},
		{
			name:       "hitl_denied",
			meta:       ToolMeta{Name: "risky", RequireHITL: true},
			caller:     "agent",
			approver:   func(string) bool { return false },
			wantResult: "[blocked] 用户取消了该工具调用",
		},
		{
			name:       "hitl_approved",
			meta:       ToolMeta{Name: "risky", RequireHITL: true},
			caller:     "agent",
			approver:   func(string) bool { return true },
			wantResult: "ran",
		},
		{
			name:    "panic_recovered",
			meta:    ToolMeta{Name: "panics"},
			caller:  "agent",
			wantErr: "boom",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			registry := NewRegistry()
			if testCase.name != "unknown_tool" {
				fn := func(map[string]any) (any, error) {
					switch testCase.name {
					case "panic_recovered":
						panic("boom")
					case "hitl_approved":
						return "ran", nil
					default:
						return "ok", nil
					}
				}
				if testCase.name == "disabled_tool" {
					if err := registry.Register(testCase.meta, fn); err != nil {
						t.Fatalf("register: %v", err)
					}
				} else {
					registerTestTool(t, registry, testCase.meta, fn)
				}
			}
			if testCase.approver != nil {
				registry.SetApprover(testCase.approver)
			}
			value, err := registry.Invoke(testCase.meta.Name, testCase.params, testCase.caller)
			if testCase.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
					t.Fatalf("want error %q, got %v", testCase.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text, _ := value.(string)
			if !strings.HasPrefix(text, testCase.wantResult) {
				t.Fatalf("result %q, want prefix %q", text, testCase.wantResult)
			}
		})
	}
}

func TestRegistryRateLimitAndAudit(t *testing.T) {
	registry := NewRegistry()
	registerTestTool(t, registry, ToolMeta{
		Name: "limited", RateLimitPerMin: 1, AuditEnabled: true,
	}, func(params map[string]any) (any, error) {
		return "ok", nil
	})
	if _, err := registry.Invoke("limited", map[string]any{"password": "hunter2"}, "agent"); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if _, err := registry.Invoke("limited", nil, "agent"); err == nil || !strings.Contains(err.Error(), "Rate limit exceeded") {
		t.Fatalf("rate limit not enforced: %v", err)
	}
	audit := registry.AuditLog()
	if len(audit) != 2 {
		t.Fatalf("audit entries: %+v", audit)
	}
	if strings.Contains(audit[0].Params, "hunter2") || !strings.Contains(audit[0].Params, "[REDACTED]") {
		t.Fatalf("audit params not redacted: %q", audit[0].Params)
	}
	if audit[0].SchemaValid != "passed" || audit[0].HITLDecision != "" {
		t.Fatalf("audit fields: %+v", audit[0])
	}
	if audit[1].Error == nil || !strings.Contains(*audit[1].Error, "Rate limit") {
		t.Fatalf("audit error: %+v", audit[1])
	}
	if audit[0].Timestamp <= 0 || audit[0].DurationMS < 0 {
		t.Fatalf("audit timing: %+v", audit[0])
	}

	var summary string
	approverCalls := 0
	registry.SetApprover(func(value string) bool { approverCalls++; summary = value; return false })
	registerTestTool(t, registry, ToolMeta{Name: "hitl", RequireHITL: true, RiskLevel: RiskHigh, AuditEnabled: true}, func(map[string]any) (any, error) {
		return "never", nil
	})
	_, _ = registry.Invoke("hitl", map[string]any{"x": 1}, "caller")
	if approverCalls != 1 || !strings.Contains(summary, "caller") || !strings.Contains(summary, "hitl") {
		t.Fatalf("approver summary: %q", summary)
	}
	entries := registry.AuditLog()
	if entries[len(entries)-1].HITLDecision != "user_denied" || !entries[len(entries)-1].HITLTriggered {
		t.Fatalf("hitl audit: %+v", entries[len(entries)-1])
	}
}

func TestRegistryInvokeTimeout(t *testing.T) {
	registry := NewRegistry()
	registerTestTool(t, registry, ToolMeta{Name: "slow", TimeoutSec: 1}, func(map[string]any) (any, error) {
		time.Sleep(2 * time.Second)
		return "late", nil
	})
	start := time.Now()
	_, err := registry.Invoke("slow", nil, "agent")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timed out error: %v", err)
	}
	if time.Since(start) > 1800*time.Millisecond {
		t.Fatalf("timeout not applied promptly")
	}
}

func TestRegistryToolExposureFiltersAndSchemaCopy(t *testing.T) {
	registry := NewRegistry()
	registerTestTool(t, registry, ToolMeta{
		Name: "public", Description: "public tool", RiskLevel: RiskLow,
		ParamSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "default": "x"},
			},
			"required": []any{"query"},
		},
		AllowedAgents: []string{"react_agent"},
	}, func(map[string]any) (any, error) { return "ok", nil })
	if err := registry.Register(ToolMeta{Name: "disabled", Description: "off"}, func(map[string]any) (any, error) {
		return "ok", nil
	}); err != nil {
		t.Fatalf("register disabled: %v", err)
	}
	registerTestTool(t, registry, ToolMeta{
		Name: "private", Description: "private tool", AllowedAgents: []string{"other"},
	}, func(map[string]any) (any, error) { return "ok", nil })

	description := registry.AvailableDescription("react_agent")
	if !strings.Contains(description, "public: public tool [low]") || strings.Contains(description, "disabled") || strings.Contains(description, "private") {
		t.Fatalf("available description: %q", description)
	}
	if registry.AvailableDescription("nobody") != "(no tools available)" {
		t.Fatalf("expected empty description")
	}

	tools := registry.ToOpenAITools("react_agent")
	if len(tools) != 1 {
		t.Fatalf("openai tools: %+v", tools)
	}
	function, _ := tools[0]["function"].(map[string]any)
	parameters, _ := function["parameters"].(map[string]any)
	properties, _ := parameters["properties"].(map[string]any)
	query, _ := properties["query"].(map[string]any)
	if _, exists := query["default"]; exists {
		t.Fatalf("default must be stripped: %+v", query)
	}
	if required, _ := parameters["required"].([]any); len(required) != 1 || required[0] != "query" {
		t.Fatalf("required missing: %+v", parameters)
	}
}

func TestRegistryRestrictRemovesOtherTools(t *testing.T) {
	registry := NewRegistry()
	for _, name := range []string{"a", "b", "c"} {
		registerTestTool(t, registry, ToolMeta{Name: name}, func(map[string]any) (any, error) { return name, nil })
	}
	registry.Restrict([]string{"a", "c"})
	if got := strings.Join(registry.List(), ","); got != "a,c" {
		t.Fatalf("restricted list %q", got)
	}
	if registry.Has("b") {
		t.Fatalf("restricted tool still present")
	}
}

func TestValidateSchemaCases(t *testing.T) {
	cases := []struct {
		name   string
		schema map[string]any
		value  any
		want   string
	}{
		{name: "nil_schema", schema: nil, value: "anything"},
		{name: "object_ok", schema: map[string]any{"type": "object"}, value: map[string]any{}},
		{name: "object_bad", schema: map[string]any{"type": "object"}, value: "x", want: "not of type 'object'"},
		{name: "array_ok", schema: map[string]any{"type": "array"}, value: []any{}},
		{name: "array_bad", schema: map[string]any{"type": "array"}, value: map[string]any{}, want: "not of type 'array'"},
		{name: "string_ok", schema: map[string]any{"type": "string"}, value: "x"},
		{name: "boolean_bad", schema: map[string]any{"type": "boolean"}, value: "true", want: "not of type 'boolean'"},
		{name: "integer_ok", schema: map[string]any{"type": "integer"}, value: float64(2)},
		{name: "integer_fraction", schema: map[string]any{"type": "integer"}, value: 2.5, want: "not of type 'integer'"},
		{name: "number_ok", schema: map[string]any{"type": "number"}, value: 2.5},
		{name: "null_bad", schema: map[string]any{"type": "null"}, value: "x", want: "not of type 'null'"},
		{name: "min_length", schema: map[string]any{"type": "string", "minLength": 2}, value: "∅", want: "string is too short"},
		{name: "max_length", schema: map[string]any{"type": "string", "maxLength": 1}, value: "ab", want: "string is too long"},
		{name: "min_items", schema: map[string]any{"type": "array", "minItems": 2}, value: []any{1}, want: "array is too short"},
		{name: "max_items", schema: map[string]any{"type": "array", "maxItems": 1}, value: []any{1, 2}, want: "array is too long"},
		{name: "items_nested", schema: map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, value: []any{1}, want: "[0]:"},
		{name: "enum_ok", schema: map[string]any{"enum": []any{"a", "b"}}, value: "a"},
		{name: "enum_bad", schema: map[string]any{"enum": []any{"a", "b"}}, value: "c", want: "is not one of"},
		{name: "minimum", schema: map[string]any{"minimum": 3}, value: 2, want: "less than the minimum"},
		{name: "maximum", schema: map[string]any{"maximum": 3}, value: 4, want: "greater than the maximum"},
		{
			name: "required_nested",
			schema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"inner": map[string]any{"type": "object", "required": []any{"x"}}},
			},
			value: map[string]any{"inner": map[string]any{}},
			want:  "inner: 'x' is a required property",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := ValidateSchema(testCase.schema, testCase.value)
			if testCase.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("want %q, got %v", testCase.want, err)
			}
		})
	}
}

func TestRegisteredTodoTools(t *testing.T) {
	toolkit := &Toolkit{Config: configForToolTests(), Workspace: t.TempDir(), NonInteractive: true}
	toolkit.Todo = newTestTodoList(t)
	registry := NewRegistry()
	if err := RegisterCoreTools(registry, toolkit); err != nil {
		t.Fatalf("register: %v", err)
	}
	for _, name := range []string{"todo_add", "todo_update", "todo_list"} {
		if !registry.Has(name) {
			t.Fatalf("missing todo tool %s", name)
		}
	}
	value, err := registry.Invoke("todo_add", map[string]any{"description": "write tests"}, "agent")
	if err != nil || value != "Added todo #1: write tests" {
		t.Fatalf("todo_add: %v %v", value, err)
	}
	value, err = registry.Invoke("todo_update", map[string]any{"item_id": 1, "status": "done"}, "agent")
	if err != nil || value != "Updated todo #1: done" {
		t.Fatalf("todo_update: %v %v", value, err)
	}
	value, err = registry.Invoke("todo_list", map[string]any{}, "agent")
	if err != nil || !strings.Contains(fmt.Sprint(value), "#1 [✓] write tests") {
		t.Fatalf("todo_list: %v %v", value, err)
	}
	if _, err := registry.Invoke("todo_update", map[string]any{"item_id": 1, "status": "bogus"}, "agent"); err == nil {
		t.Fatalf("expected enum validation error")
	}
	if _, err := registry.Invoke("todo_update", map[string]any{"item_id": 99, "status": "done"}, "agent"); err == nil {
		t.Fatalf("expected missing item error")
	}
}
