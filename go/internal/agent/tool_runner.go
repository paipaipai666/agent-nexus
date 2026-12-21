package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"agentnexus/internal/domain"
	"agentnexus/internal/react"
	"agentnexus/internal/tools"
	"agentnexus/internal/trace"
)

func (a *Agent) onToolsRequested(ctx *react.Context, event *react.Event) []react.Event {
	thought, _ := event.Payload["thought"].(string)
	native := event.Payload["strategy"] == react.StrategyNativeTools.String()
	if thought != "" && !native {
		a.Output("思考: " + thought)
	}
	calls := ctx.Tool.PendingToolCalls
	ctx.Tool.PendingToolCalls = nil
	for _, call := range calls {
		ctx.Emit(react.EventToolStart, a.toolPayload(call))
		a.Output(fmt.Sprintf("行动: %s(%s)", call.Name, formatArguments(call.Arguments)))
	}
	a.maybeWarnLoop(ctx)
	todoUpdated := false
	for _, call := range calls {
		if a.runTool(ctx, call) && call.Name == "todo_update" {
			todoUpdated = true
		}
	}
	ctx.Run.JSONRetries = 0
	text, _ := event.Payload["text"].(string)
	if answer := strings.TrimSpace(text); todoUpdated && a.Todo != nil && a.Todo.AllDone() && answer != "" {
		ctx.LastAnswer = &answer
		return []react.Event{{Type: react.EventAnswerReady}}
	}
	if native {
		ctx.Messages = append(ctx.Messages, domain.Message{
			Role: "user",
			Content: "根据以上工具结果决定下一步。任务尚未完成或验证时继续执行；" +
				"任务完成后给出完整答案，说明验证结果或尚未解决的限制。",
		})
	}
	return []react.Event{{Type: react.EventToolsDone}}
}

func (a *Agent) toolPayload(call domain.ToolCall) map[string]any {
	meta, _ := a.Registry.GetMeta(call.Name)
	return map[string]any{
		"name": call.Name, "arguments": call.Arguments, "id": call.ID, "risk_level": string(meta.RiskLevel),
	}
}

func (a *Agent) checkTool(ctx *react.Context, name string) error {
	if ctx.Run.CancelChecker != nil && ctx.Run.CancelChecker() {
		return fmt.Errorf("[CANCELLED] 工具调用已取消")
	}
	if a.PlanMode != nil && a.PlanMode() {
		if meta, ok := a.Registry.GetMeta(name); !ok || !meta.ReadOnly {
			return fmt.Errorf("[PLAN_MODE_BLOCKED] 计划模式下禁止调用写入/执行类工具 '%s'，只允许只读工具。", name)
		}
	}
	return nil
}

func (a *Agent) runTool(ctx *react.Context, call domain.ToolCall) bool {
	start := time.Now()
	var span *trace.Span
	if a.Tracer != nil {
		span = a.Tracer.StartSpan(a.TraceContext, "tool", map[string]any{
			"tool_name": call.Name, "caller": a.AgentID,
		})
	}
	var result any
	err := a.checkTool(ctx, call.Name)
	skipped := err != nil
	if !skipped {
		result, err = a.invokeTool(&call)
	}
	if err != nil {
		result = err.Error()
	} else if call.Name == "subagent_run" {
		ctx.Tool.LastSubagentPayload = subagentPayload(result)
	}
	payload := a.toolPayload(call)
	payload["result"] = result
	var failure tools.ToolError
	if errors.As(err, &failure) {
		payload["error_code"] = string(failure.Code)
		payload["retryable"] = failure.Retryable
	}
	payload["error"] = err != nil
	payload["duration_ms"] = float64(time.Since(start).Microseconds()) / 1000
	ctx.Emit(react.EventToolDone, payload)
	if err == nil && call.Name == "skill_load" {
		ctx.Emit(react.EventSkillLoaded, map[string]any{"skill": call.Arguments["id"], "source": "model"})
	}
	rendered := summarizeToolResult(result)
	if a.Tracer != nil {
		a.Tracer.EndSpan(a.TraceContext, span, map[string]any{"result_summary": truncate(rendered, 500)},
			map[string]any{"status": map[bool]string{true: "ok", false: "error"}[err == nil]})
	}
	a.Output("观察: " + rendered)
	if !skipped && a.Memory != nil && call.Name != "skill_load" && call.Name != "skill_list" {
		a.Memory.Append("tool", toolMemoryContent(call.Name, rendered), nil)
	}
	meta, _ := a.Registry.GetMeta(call.Name)
	appendToolOutput(ctx, call, rendered, err != nil, meta.SourceType == "mcp")
	return err == nil
}

func (a *Agent) invokeTool(call *domain.ToolCall) (any, error) {
	if a.Hooks == nil {
		return a.Registry.InvokeContext(a.context(), call.Name, call.Arguments, a.AgentID)
	}
	before := a.Hooks.Run("before_tool_call", map[string]any{
		"name": call.Name, "arguments": call.Arguments, "session_id": a.TraceID(),
	})
	var result any
	var err error
	if before.Blocked {
		err = fmt.Errorf("Hook blocked tool call: %s", before.Reason)
	} else {
		if args, ok := before.Payload["arguments"].(map[string]any); ok {
			call.Arguments = args
		}
		result, err = a.Registry.InvokeContext(a.context(), call.Name, call.Arguments, a.AgentID)
	}
	event := "after_tool_call"
	if err != nil {
		event = "on_tool_error"
		result = err.Error()
	}
	_ = a.Hooks.Run(event, map[string]any{
		"name": call.Name, "arguments": call.Arguments, "result": result,
		"session_id": a.TraceID(), "error": err != nil,
	})
	return result, err
}

func appendToolOutput(ctx *react.Context, call domain.ToolCall, output string, failed, external bool) {
	ctx.Messages = append(ctx.Messages, domain.Message{Role: "tool", ToolCallID: call.ID, Content: output})
	if len(ctx.Steps) > 0 {
		step := &ctx.Steps[len(ctx.Steps)-1]
		step.ToolOutputs = append(step.ToolOutputs, map[string]any{"tool": call.Name, "output": output, "error": failed, "external": external, "path": call.Arguments["path"]})
	}
}

func subagentPayload(result any) map[string]any {
	switch value := result.(type) {
	case map[string]any:
		return value
	case string:
		var payload map[string]any
		if json.Unmarshal([]byte(value), &payload) == nil {
			return payload
		}
	}
	return nil
}
