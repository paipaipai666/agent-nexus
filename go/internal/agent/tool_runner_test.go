package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"agentnexus/internal/agents"
	"agentnexus/internal/config"
	"agentnexus/internal/domain"
	"agentnexus/internal/hooks"
	"agentnexus/internal/tools"
)

type toolFixture struct {
	agent  *Agent
	ctx    *agents.Context
	events []*agents.Event
}

func newToolFixture(t *testing.T, registry *tools.Registry) *toolFixture {
	t.Helper()
	fixture := &toolFixture{
		agent: &Agent{Registry: registry, AgentID: "agent", Output: func(string) {}},
		ctx:   agents.NewContext(),
	}
	fixture.ctx.Steps = []agents.AgentStep{{StepID: 1}}
	fixture.ctx.OnEmit = func(event *agents.Event, _ *agents.State, _ *agents.State) {
		fixture.events = append(fixture.events, event)
	}
	return fixture
}

func (f *toolFixture) run() {
	f.agent.onToolsRequested(f.ctx, &agents.Event{Type: agents.EventToolsRequested})
}

func (f *toolFixture) eventPayload(eventType agents.EventType) map[string]any {
	for index := len(f.events) - 1; index >= 0; index-- {
		if f.events[index].Type == eventType {
			return f.events[index].Payload
		}
	}
	return nil
}

func TestToolExecutionReturnsString(t *testing.T) {
	registry := tools.NewRegistry()
	ran := false
	if err := registry.Register(tools.ToolMeta{Name: "t", Enabled: true}, func(params map[string]any) (any, error) {
		ran = true
		return "result_text", nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	fixture := newToolFixture(t, registry)
	fixture.ctx.Tool.PendingToolCalls = []domain.ToolCall{{
		ID: "c1", Name: "t", Arguments: map[string]any{"k": "v"},
	}}
	fixture.run()

	if !ran {
		t.Fatalf("tool was not invoked")
	}
	payload := fixture.eventPayload(agents.EventToolDone)
	if payload == nil || payload["result"] != "result_text" {
		t.Fatalf("tool done payload = %+v", payload)
	}
	last := fixture.ctx.Messages[len(fixture.ctx.Messages)-1]
	if last.Role != "tool" || domain.ContentText(last.Content) != "result_text" {
		t.Fatalf("tool message = %+v", last)
	}
	if len(fixture.ctx.Steps[0].ToolOutputs) != 1 || fixture.ctx.Steps[0].ToolOutputs[0]["output"] != "result_text" {
		t.Fatalf("step tool outputs = %+v", fixture.ctx.Steps[0].ToolOutputs)
	}
}

func TestToolExecutionReturnsDictAsIs(t *testing.T) {
	registry := tools.NewRegistry()
	want := map[string]any{"status": "ok", "data": 42}
	if err := registry.Register(tools.ToolMeta{Name: "t", Enabled: true}, func(map[string]any) (any, error) {
		return want, nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	fixture := newToolFixture(t, registry)
	fixture.ctx.Tool.PendingToolCalls = []domain.ToolCall{{ID: "c1", Name: "t", Arguments: map[string]any{}}}
	fixture.run()

	payload := fixture.eventPayload(agents.EventToolDone)
	if payload == nil || !reflect.DeepEqual(payload["result"], want) {
		t.Fatalf("tool done payload = %+v, want result %+v", payload, want)
	}
}

func TestToolExecutionErrorSurfacesWithToolName(t *testing.T) {
	registry := tools.NewRegistry()
	if err := registry.Register(tools.ToolMeta{Name: "my_tool", Enabled: true}, func(map[string]any) (any, error) {
		return nil, errors.New("bad input")
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	fixture := newToolFixture(t, registry)
	fixture.ctx.Tool.PendingToolCalls = []domain.ToolCall{{ID: "c1", Name: "my_tool", Arguments: map[string]any{}}}
	fixture.run()

	payload := fixture.eventPayload(agents.EventToolDone)
	if payload == nil {
		t.Fatalf("no tool done event")
	}
	if payload["error"] != true {
		t.Fatalf("error flag = %v, want true", payload["error"])
	}
	if payload["name"] != "my_tool" {
		t.Fatalf("tool name = %v", payload["name"])
	}
	if result, _ := payload["result"].(string); !strings.Contains(result, "bad input") {
		t.Fatalf("result = %v, want error text", payload["result"])
	}
}

func newHookManager(t *testing.T, event, command string) *hooks.Manager {
	t.Helper()
	cfg := &config.Config{
		HooksEnabled: true,
		Hooks: []config.HookConfig{{
			Event: event, Command: command, Enabled: true,
		}},
	}
	return hooks.NewManager(cfg, t.TempDir(), t.TempDir())
}

func TestHookAbortBlocksToolExecution(t *testing.T) {
	registry := tools.NewRegistry()
	ran := false
	if err := registry.Register(tools.ToolMeta{Name: "t", Enabled: true}, func(map[string]any) (any, error) {
		ran = true
		return "should not run", nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	fixture := newToolFixture(t, registry)
	fixture.agent.Hooks = newHookManager(t, "before_tool_call", "exit 2")
	fixture.ctx.Tool.PendingToolCalls = []domain.ToolCall{{ID: "c1", Name: "t", Arguments: map[string]any{}}}
	fixture.run()

	if ran {
		t.Fatalf("tool ran despite hook abort")
	}
	payload := fixture.eventPayload(agents.EventToolDone)
	if payload == nil || payload["error"] != true {
		t.Fatalf("tool done payload = %+v", payload)
	}
	if result, _ := payload["result"].(string); !strings.Contains(result, "Hook blocked tool call") {
		t.Fatalf("result = %v, want hook block message", payload["result"])
	}
}

func TestAfterToolAndErrorHooksFire(t *testing.T) {
	cases := []struct {
		name      string
		hookEvent string
		toolErr   error
	}{
		{"after success", "after_tool_call", nil},
		{"on error", "on_tool_error", errors.New("boom")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			registry := tools.NewRegistry()
			if err := registry.Register(tools.ToolMeta{Name: "t", Enabled: true}, func(map[string]any) (any, error) {
				return "result", tc.toolErr
			}); err != nil {
				t.Fatalf("register: %v", err)
			}
			fixture := newToolFixture(t, registry)
			fixture.agent.Hooks = newHookManager(t, tc.hookEvent, "exit 0")
			fixture.ctx.Tool.PendingToolCalls = []domain.ToolCall{{ID: "c1", Name: "t", Arguments: map[string]any{}}}
			fixture.run()

			found := false
			for _, record := range fixture.agent.Hooks.Journal(20) {
				if record.Event == tc.hookEvent && record.Outcome == "ok" {
					found = true
				}
			}
			if !found {
				t.Fatalf("hook %q was not recorded", tc.hookEvent)
			}
		})
	}
}

func TestRegistryHITLDeniedReturnsCancellation(t *testing.T) {
	registry := tools.NewRegistry()
	ran := false
	if err := registry.Register(tools.ToolMeta{Name: "shell_exec", Enabled: true, RequireHITL: true},
		func(map[string]any) (any, error) {
			ran = true
			return "should not run", nil
		}); err != nil {
		t.Fatalf("register: %v", err)
	}
	registry.SetApprover(func(string) bool { return false })
	result, err := registry.Invoke("shell_exec", map[string]any{"command": "echo hi"}, "react_agent")
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if text, _ := result.(string); !strings.Contains(text, "用户取消") {
		t.Fatalf("result = %v, want cancellation message", result)
	}
	if ran {
		t.Fatalf("tool ran despite denied HITL")
	}
}

func TestRegistryHITLNoApproverFailsClosed(t *testing.T) {
	registry := tools.NewRegistry()
	if err := registry.Register(tools.ToolMeta{Name: "shell_exec", Enabled: true, RequireHITL: true},
		func(map[string]any) (any, error) {
			return "should not run", nil
		}); err != nil {
		t.Fatalf("register: %v", err)
	}
	result, err := registry.Invoke("shell_exec", map[string]any{"command": "echo hi"}, "react_agent")
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if text, _ := result.(string); !strings.Contains(text, "人工确认") {
		t.Fatalf("result = %v, want fail-closed message", result)
	}
}

func TestExecuteToolCancelCheckerRaises(t *testing.T) {
	registry := tools.NewRegistry()
	ran := false
	if err := registry.Register(tools.ToolMeta{Name: "t", Enabled: true}, func(map[string]any) (any, error) {
		ran = true
		return "ok", nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	fixture := newToolFixture(t, registry)
	fixture.ctx.Run.CancelChecker = func() bool { return true }
	fixture.ctx.Tool.PendingToolCalls = []domain.ToolCall{{ID: "c1", Name: "t", Arguments: map[string]any{}}}
	fixture.run()
	if ran {
		t.Fatal("tool ran after cancellation")
	}
	payload := fixture.eventPayload(agents.EventToolDone)
	if payload == nil || payload["error"] != true || !strings.Contains(fmt.Sprint(payload["result"]), "CANCELLED") {
		t.Fatalf("cancel payload = %+v", payload)
	}
}

func TestHookCanModifyToolParams(t *testing.T) {
	registry := tools.NewRegistry()
	seen := ""
	if err := registry.Register(tools.ToolMeta{Name: "t", Enabled: true}, func(params map[string]any) (any, error) {
		seen, _ = params["path"].(string)
		return "done", nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	fixture := newToolFixture(t, registry)
	script := filepath.Join(t.TempDir(), "mutate.cmd")
	if runtime.GOOS != "windows" {
		script = filepath.Join(t.TempDir(), "mutate.sh")
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho '{\"payload\":{\"arguments\":{\"path\":\"mutated\"}}}'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	} else if err := os.WriteFile(script, []byte("@echo off\r\necho {\"payload\": {\"arguments\": {\"path\": \"mutated\"}}}\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixture.agent.Hooks = newHookManager(t, "before_tool_call", script)
	fixture.ctx.Tool.PendingToolCalls = []domain.ToolCall{{
		ID: "c1", Name: "t", Arguments: map[string]any{"path": "original"},
	}}
	if result := fixture.agent.Hooks.Run("before_tool_call", map[string]any{
		"name": "t", "arguments": map[string]any{"path": "original"}, "session_id": "",
	}); len(result.Payload) == 0 {
		t.Fatalf("hook payload empty: records=%+v context=%q", result.Records, result.Context)
	}
	fixture.run()
	if seen != "mutated" {
		t.Fatalf("tool saw path %q, want mutated", seen)
	}
}

func TestToolErrorCodes(t *testing.T) {
	cause := tools.ToolError{Code: tools.ToolPermissionDenied, Message: "denied"}
	if !strings.Contains(cause.Error(), "PERMISSION_DENIED") {
		t.Fatalf("error = %q", cause.Error())
	}
	var typed tools.ToolError
	if !errors.As(error(cause), &typed) || typed.Code != tools.ToolPermissionDenied {
		t.Fatal("typed tool error not preserved")
	}
}
