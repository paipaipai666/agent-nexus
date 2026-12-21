package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"agentnexus/internal/config"
	"agentnexus/internal/domain"
	"agentnexus/internal/hooks"
	"agentnexus/internal/jsonx"
	"agentnexus/internal/llm"
	"agentnexus/internal/memory"
	"agentnexus/internal/prompts"
	"agentnexus/internal/react"
	"agentnexus/internal/tools"
	"agentnexus/internal/trace"
)

type Agent struct {
	Config              *config.Config
	Client              *LLMClient
	Registry            *tools.Registry
	Workspace           string
	MaxSteps            int
	TokenBudget         int
	AgentID             string
	Output              func(string)
	OnEvent             func(*react.Event, *react.State, *react.State)
	ConversationContext string
	SkillContext        string
	MCPContext          string
	MCPContextProvider  func() string
	AttachmentNote      string
	ThinkingEffort      string
	TotalUsage          domain.Usage
	StepCount           int
	degradeCount        int
	runContext          context.Context
	Tracer              *trace.Manager
	TraceContext        *trace.Context
	Todo                *tools.TodoList
	Memory              *memory.Manager
	Hooks               *hooks.Manager
	PlanMode            func() bool
	ContextRecorder     func(step int, messages []domain.Message)
	Images              []map[string]any
	Inbox               <-chan InboxMessage
	memoryContext       memory.TurnMemory
}

type InboxMessage struct {
	Content     string
	Acknowledge func(int)
}

func New(cfg *config.Config, client *LLMClient, registry *tools.Registry, workspace string) *Agent {
	return &Agent{
		Config: cfg, Client: client, Registry: registry, Workspace: workspace,
		MaxSteps: cfg.MaxAgentSteps, AgentID: "react_agent",
		Output: func(string) {},
		Tracer: trace.NewManager(cfg.TracesDir, cfg.TraceRetentionDays),
	}
}

func (a *Agent) TraceID() string {
	if a.TraceContext != nil {
		return a.TraceContext.TraceID
	}
	return ""
}

func (a *Agent) Run(ctx context.Context, question string) (*react.ReActResult, error) {
	a.TotalUsage = domain.Usage{}
	a.StepCount = 0
	a.degradeCount = 0
	a.runContext = ctx
	if a.Tracer != nil {
		a.TraceContext = a.Tracer.Start(question, nil)
		defer a.finishTrace(ctx)
	}

	if a.Hooks != nil {
		result := a.Hooks.Run("user_prompt_submit", map[string]any{"question": question, "session_id": a.TraceID()})
		if result.Blocked {
			return nil, fmt.Errorf("hook blocked prompt: %s", result.Reason)
		}
		_ = a.Hooks.Run("agent_start", map[string]any{"question": question, "session_id": a.TraceID()})
	}
	execCtx := react.NewContext()
	execCtx.Run.Question = question
	execCtx.Run.MaxSteps = a.MaxSteps
	execCtx.Run.MaxJSONRetries = 2
	execCtx.Run.Strategy = react.SelectStrategy(a.Client.Tracker, a.Client.Caps)
	execCtx.Run.ThinkingEnabled = a.Client.Caps.SupportsThinking
	execCtx.Run.CancelChecker = func() bool {
		select {
		case <-ctx.Done():
			return true
		default:
			return false
		}
	}
	execCtx.OnEmit = a.OnEvent

	machine, err := react.NewStateMachine(react.TransferTable)
	if err != nil {
		return nil, err
	}
	answer, steps, err := machine.RunLoop(react.Event{Type: react.EventStart}, execCtx, a.handlers(execCtx))
	a.StepCount = len(execCtx.Steps)
	a.TotalUsage = execCtx.TotalUsage
	if err != nil {
		return nil, err
	}
	if execCtx.FatalError != "" {
		if a.runContext != nil && a.runContext.Err() != nil {
			return nil, a.runContext.Err()
		}
		return nil, fmt.Errorf("%s", execCtx.FatalError)
	}
	if a.TraceContext != nil {
		root := a.TraceContext.Spans[0]
		root.Output = map[string]any{"answer": answer}
		root.Metadata["status"] = "ok"
		if execCtx.Run.CompletionStatus != "" {
			root.Metadata["status"] = execCtx.Run.CompletionStatus
		}
	}
	if a.Hooks != nil {
		_ = a.Hooks.Run("agent_end", map[string]any{
			"answer": answer, "steps": a.StepCount, "agent_id": a.AgentID, "session_id": a.TraceID(),
		})
	}
	return &react.ReActResult{Answer: answer, Steps: steps, Status: execCtx.Run.CompletionStatus, Reason: execCtx.Run.CompletionReason}, nil
}

func (a *Agent) finishTrace(ctx context.Context) {
	root := a.TraceContext.Spans[0]
	root.Metadata["steps"] = a.StepCount
	root.Metadata["input_tokens"] = a.TotalUsage.InputTokens
	root.Metadata["output_tokens"] = a.TotalUsage.OutputTokens
	if root.Metadata["status"] == nil {
		root.Metadata["status"] = "error"
		if ctx.Err() != nil {
			root.Metadata["status"] = "cancelled"
		}
	}
	a.Tracer.End(a.TraceContext)
	a.TraceContext = nil
}

func (a *Agent) handlers(ctx *react.Context) map[string]react.Handler {
	return map[string]react.Handler{
		"_on_init":            a.onInit,
		"_on_round":           a.onRound,
		"_on_round_advance":   func(*react.Context, *react.Event) []react.Event { return nil },
		"_on_tools_requested": a.onToolsRequested,
		"_on_answer_ready":    a.checkCompletion,
		"_on_recover":         a.onRecover,
		"_on_vetoed":          a.onVetoed,
		"_on_error_abort":     func(*react.Context, *react.Event) []react.Event { return nil },
		"_on_emit_answer":     a.onEmitAnswer,
	}
}

func (a *Agent) onInit(ctx *react.Context, _ *react.Event) []react.Event {
	ctx.Memory.SessionCaps = a.Client.Tracker
	ctx.Run.Strategy = react.SelectStrategy(a.Client.Tracker, a.Client.Caps)
	if a.Memory != nil {
		a.Memory.Append("user", ctx.Run.Question, nil)
		a.memoryContext = a.Memory.ForTurn(a.context())
	}
	ctx.Tool.Tools = a.toolsFor(ctx.Run.Strategy)
	ctx.Tool.ToolsDesc = a.Registry.AvailableDescription(a.AgentID)
	ctx.Messages = a.buildMessages(ctx, ctx.Run.Question)
	ctx.InitialCount = len(ctx.Messages)
	return nil
}

func (a *Agent) drainInbox(ctx *react.Context) {
	for {
		select {
		case message, ok := <-a.Inbox:
			if !ok {
				return
			}
			ctx.Messages = append(ctx.Messages, domain.Message{Role: "user", Content: "[子代理追加指令] " + message.Content})
			if message.Acknowledge != nil {
				message.Acknowledge(ctx.Run.CurrentStep)
			}
		default:
			return
		}
	}
}

func (a *Agent) onRound(ctx *react.Context, _ *react.Event) []react.Event {
	if ctx.Run.MaxSteps > 0 && ctx.Run.CurrentStep >= ctx.Run.MaxSteps {
		ctx.Run.CompletionStatus, ctx.Run.CompletionReason = "partial", "已达到最大步数，任务尚未完成。"
		a.Output("已达到最大步数，流程终止。")
		if ctx.LastAnswer == nil || *ctx.LastAnswer == "" {
			answer := fmt.Sprintf("（已达到最大步数 %d，共执行 %d 步，任务未完成。请缩小问题范围或分步提问。）",
				ctx.Run.MaxSteps, ctx.Run.CurrentStep)
			ctx.LastAnswer = &answer
		}
		return []react.Event{{Type: react.EventAnswerReady}}
	}
	ctx.Run.CurrentStep++
	a.drainInbox(ctx)
	if a.Memory != nil {
		a.Memory.MaybeCompact(0, "", true)
	}
	completion := a.requestCompletion(ctx)
	if completion.Error != "" && completion.Text == "" {
		a.Output("错误: " + completion.Error)
		return []react.Event{{Type: react.EventFault, Payload: map[string]any{"fatal": true, "detail": completion.Error}}}
	}
	recordRound(ctx, completion)
	decision := a.interpretCompletion(ctx, completion)
	return a.roundEvents(ctx, completion, decision)
}

func (a *Agent) requestCompletion(ctx *react.Context) Completion {
	messages := ctx.Messages
	toolsPayload := []map[string]any(nil)
	responseFormat := map[string]any(nil)
	switch ctx.Run.Strategy {
	case react.StrategyNativeTools:
		toolsPayload = ctx.Tool.Tools
	case react.StrategyJSONMode:
		responseFormat = map[string]any{"type": "json_object"}
	case react.StrategyPromptJSON:
		messages = slices.Clone(messages)
		appendJSONSection(messages)
	}
	if a.Memory != nil && ctx.Run.CurrentStep == 1 {
		a.Memory.RecordUsage(a.memoryContext.Usage)
	}
	if a.ContextRecorder != nil {
		a.ContextRecorder(ctx.Run.CurrentStep, messages)
	}
	thinking := ctx.Run.ThinkingEnabled
	var llmSpan *trace.Span
	if a.Tracer != nil {
		llmSpan = a.Tracer.StartSpan(a.TraceContext, "llm", map[string]any{
			"model": a.Client.Model, "messages_count": len(messages), "strategy": strategyName(ctx.Run.Strategy),
		})
	}
	started := time.Now()
	completion := a.Client.Think(a.context(), messages, toolsPayload, responseFormat, &thinking, a.ThinkingEffort, a.streamHandler(ctx))
	ctx.Emit(react.EventLLMCall, map[string]any{"event": "LLM_CALL", "model": a.Client.Model, "strategy": strategyName(ctx.Run.Strategy), "latency_ms": float64(time.Since(started).Microseconds()) / 1000, "input_tokens": completion.Usage.InputTokens, "output_tokens": completion.Usage.OutputTokens, "cache_hit_tokens": completion.Usage.CacheHitTokens, "finish_reason": completion.FinishReason, "error": completion.Error != ""})
	if a.Tracer != nil {
		toolNames := []string{}
		for _, call := range completion.ToolCalls {
			toolNames = append(toolNames, call.Name)
		}
		a.Tracer.EndSpan(a.TraceContext, llmSpan, map[string]any{
			"text_preview": truncate(completion.Text, 500),
			"tool_count":   len(completion.ToolCalls),
		}, map[string]any{
			"status":            map[bool]string{true: "ok", false: "error"}[completion.Error == ""],
			"model":             a.Client.Model,
			"input_tokens":      completion.Usage.InputTokens,
			"output_tokens":     completion.Usage.OutputTokens,
			"cache_hit_tokens":  completion.Usage.CacheHitTokens,
			"cache_miss_tokens": completion.Usage.CacheMissTokens,
			"tools":             toolNames,
		})
	}
	return completion
}

func recordRound(ctx *react.Context, completion Completion) {
	step := react.AgentStep{
		StepID:           ctx.Run.CurrentStep,
		StrategyUsed:     ctx.Run.Strategy,
		ReasoningContent: completion.Reasoning,
		Content:          completion.Text,
		ToolCalls:        []domain.ToolCall{},
		ToolOutputs:      []map[string]any{},
	}
	ctx.Steps = append(ctx.Steps, step)
	ctx.TotalUsage.Add(completion.Usage)
	ctx.LastResponseText = completion.Text
	ctx.LastReasoning = completion.Reasoning
}

func (a *Agent) interpretCompletion(ctx *react.Context, completion Completion) react.ModelDecision {
	truncated := completion.FinishReason == "length" || completion.FinishReason == "max_tokens"
	if ctx.Run.Strategy != react.StrategyNativeTools {
		return react.InterpretJSON(completion.Text, truncated)
	}
	return react.InterpretNative(react.InterpretNativeInput{
		ResponseText:  completion.Text,
		ReasoningText: completion.Reasoning,
		ToolCalls:     completion.ToolCalls,
		Truncated:     truncated,
		ToolExists:    a.Registry.Has,
	})
}

func (a *Agent) roundEvents(ctx *react.Context, completion Completion, decision react.ModelDecision) []react.Event {
	if decision.Kind == "fault" {
		if decision.FailPendingCalls {
			ctx.Tool.PendingToolCalls = completion.ToolCalls
			return a.failTruncatedToolCalls(ctx)
		}
		return []react.Event{{Type: react.EventFault, Payload: map[string]any{
			"reason": decision.Reason, "detail": decision.Detail, "no_tools_no_text": decision.NoToolsNoText,
		}}}
	}

	if decision.Kind == "answer" {
		if !decision.RecoveredProtocolJSON && isProtocolJSON(ctx.LastResponseText) && !tryFixOK(ctx.LastResponseText) {
			return []react.Event{{Type: react.EventFault, Payload: map[string]any{
				"reason": react.RetryParseError, "detail": "incomplete control response",
			}}}
		}
		ctx.LastAnswer = a.joinPartialAnswer(ctx, decision.Text)
		return []react.Event{{Type: react.EventAnswerReady, Payload: map[string]any{"text": decision.Text}}}
	}

	ctx.Tool.PendingToolCalls = decision.ToolCalls
	if decision.RecoveredProtocolJSON {
		thought := react.SelectVisibleThought(ctx.LastResponseText, ctx.LastReasoning)
		for index := range ctx.Tool.PendingToolCalls {
			ctx.Tool.PendingToolCalls[index].ID = fmt.Sprintf("recovered_%d_%d", ctx.Run.CurrentStep, index)
		}
		a.recordNativeToolCalls(ctx, thought)
	} else if ctx.Run.Strategy == react.StrategyNativeTools {
		a.recordNativeToolCalls(ctx, decision.Thought)
	} else {
		recordStepCalls(ctx)
		if decision.Thought == "" {
			decision.Thought = react.SelectVisibleThought(ctx.LastResponseText, ctx.LastReasoning)
		}
	}
	return []react.Event{{Type: react.EventToolsRequested, Payload: map[string]any{
		"tool_calls": ctx.Tool.PendingToolCalls,
		"thought":    decision.Thought,
		"text":       decision.Text,
		"strategy":   strategyName(ctx.Run.Strategy),
	}}}
}

func (a *Agent) onRecover(ctx *react.Context, event *react.Event) []react.Event {
	payload := event.Payload
	if unsupported, ok := payload["unsupported_capability"].(string); ok && (unsupported == "tool_calling" || unsupported == "json_mode") {
		ctx.Memory.SessionCaps.MarkFailed(unsupported, 1)
		return a.degradeAndContinue(ctx)
	}
	if fatal, _ := payload["fatal"].(bool); fatal {
		detail, _ := payload["detail"].(string)
		if detail == "" {
			detail = "LLM call failed"
		}
		a.Output("错误: " + detail)
		ctx.FatalError = detail
		return []react.Event{{Type: react.EventAbort}}
	}
	if noTools, _ := payload["no_tools_no_text"].(bool); noTools {
		if ctx.Run.JSONRetries < ctx.Run.MaxJSONRetries {
			ctx.Run.JSONRetries++
			a.emitRetryNudge(ctx, react.RetryEmptyResponse, "empty native response")
			return []react.Event{{Type: react.EventRoundReady}}
		}
		return []react.Event{{Type: react.EventAbort}}
	}
	reason, _ := payload["reason"].(react.RetryReason)
	detail, _ := payload["detail"].(string)
	switch reason {
	case react.RetryEmptyResponse, react.RetryParseError, react.RetryClassifyError, react.RetryTruncated:
		kind := react.RetryGateDecision(ctx.Run.JSONRetries, ctx.Run.MaxJSONRetries, ctx.Run.Strategy)
		if kind == "round" {
			ctx.Run.JSONRetries++
			a.emitRetryNudge(ctx, reason, detail)
			return []react.Event{{Type: react.EventRoundReady}}
		}
		if len(ctx.Steps) > 0 {
			message := fmt.Sprintf("JSON parse failed: %s", detail)
			if detail == "" {
				message = fmt.Sprintf("JSON parse failed: %d", reason)
			}
			ctx.Steps[len(ctx.Steps)-1].ErrorMessage = &message
		}
		answer := jsonx.ExtractAnswer(ctx.LastResponseText)
		if looksLikeProtocolJSON(ctx.LastResponseText) && answer == strings.TrimSpace(ctx.LastResponseText) {
			answer = "模型未返回可用的最终答案，请重试。"
		}
		ctx.LastAnswer = a.joinPartialAnswer(ctx, answer)
		return []react.Event{{Type: react.EventAnswerReady}}
	}
	return []react.Event{{Type: react.EventAbort}}
}

func (a *Agent) maybeRemindBudget(ctx *react.Context) {
	budget := ctx.Run.TokenBudget
	if budget == nil || *budget <= 0 {
		return
	}
	used := ctx.TotalUsage.InputTokens + ctx.TotalUsage.OutputTokens
	ratio := float64(used) / float64(*budget)
	thresholds := []float64{0.8, 1.0}
	for _, threshold := range thresholds {
		if ratio < threshold {
			continue
		}
		if ctx.Run.TokenReminders >= len(thresholds) {
			return
		}
		ctx.Run.TokenReminders++
		a.Output(fmt.Sprintf("[预算提醒] 已用 %d/%d tokens（%.0f%%）。", used, *budget, ratio*100))
		ctx.Emit(react.EventBudgetReminder, map[string]any{
			"used": used, "budget": *budget, "ratio": ratio,
		})
		ctx.Messages = append(ctx.Messages, domain.Message{
			Role: "user", Content: fmt.Sprintf("[系统提示] 本次任务的 token 预算已用约 %.0f%%。请尽快收敛，给出当前能给出的结论。", ratio*100),
		})
		return
	}
}

func (a *Agent) maybeWarnLoop(ctx *react.Context) {
	if ctx.Run.LoopWarnCount >= 2 {
		return
	}
	recent := []string{}
	for _, step := range ctx.Steps {
		for _, call := range step.ToolCalls {
			recent = append(recent, call.Name+"|"+fmt.Sprint(call.Arguments))
		}
	}
	if len(recent) < 3 {
		return
	}
	last := recent[len(recent)-3:]
	if last[0] != last[1] || last[1] != last[2] {
		return
	}
	ctx.Run.LoopWarnCount++
	detail := "连续 3 次调用相同工具 '" + strings.SplitN(last[0], "|", 2)[0] + "'"
	a.Output(fmt.Sprintf("[闭环检测 %d/2] %s", ctx.Run.LoopWarnCount, detail))
	ctx.Emit(react.EventLoopWarning, map[string]any{
		"detail": detail, "warn_count": ctx.Run.LoopWarnCount,
	})
	ctx.Messages = append(ctx.Messages, domain.Message{
		Role: "user",
		Content: "[系统提示] 检测到你在重复相同的工具调用，且结果没有实质变化。" +
			"请换一种方式继续，或者基于已有信息给出当前能给出的结论。",
	})
}

func (a *Agent) onVetoed(ctx *react.Context, event *react.Event) []react.Event {
	reason, _ := event.Payload["reason"].(string)
	ctx.Emit(react.EventAnswerVetoed, event.Payload)
	ctx.LastAnswer = nil
	ctx.Messages = append(ctx.Messages, domain.Message{
		Role:    "user",
		Content: "[完成检查] " + reason + " 请在已有授权内推进未完成的工作。检查可用工具与技能，换用独立途径，不要重复已失败的请求或已执行的写操作。确实受阻时说明已尝试的方法、缺失的依据和所需条件。",
	})
	return nil
}

func (a *Agent) onEmitAnswer(ctx *react.Context, _ *react.Event) []react.Event {
	answer := ""
	if ctx.LastAnswer != nil {
		answer = *ctx.LastAnswer
	}
	if answer != "" {
		a.Output("最终答案: " + answer)
	}
	if a.Memory != nil {
		if answer != "" {
			a.Memory.Append("system", "[最终答案] "+answer, nil)
		}
		a.Memory.Conclude(ctx.Run.Question, answer, ctx.Run.CompletionStatus == "" && answer != "")
	}
	ctx.Emit(react.EventAnswerFinalized, map[string]any{"text": answer})
	return nil
}

func (a *Agent) failTruncatedToolCalls(ctx *react.Context) []react.Event {
	thought := react.SelectVisibleThought(ctx.LastResponseText, ctx.LastReasoning)
	a.recordNativeToolCalls(ctx, thought)
	errorText := "工具调用未执行：模型响应达到输出长度上限，工具参数可能被截断。请用更短、完整的参数重新发起调用。"
	for _, call := range ctx.Tool.PendingToolCalls {
		appendToolOutput(ctx, call, errorText, true, false)
		step := &ctx.Steps[len(ctx.Steps)-1]
		step.ToolOutputs[len(step.ToolOutputs)-1]["not_executed"] = true
	}
	ctx.Tool.PendingToolCalls = nil
	return []react.Event{{Type: react.EventRoundReady}}
}

func recordStepCalls(ctx *react.Context) {
	calls := ensureToolCallIDs(ctx.Tool.PendingToolCalls, ctx.Run.CurrentStep)
	ctx.Tool.PendingToolCalls = calls
	if len(ctx.Steps) > 0 {
		ctx.Steps[len(ctx.Steps)-1].ToolCalls = append([]domain.ToolCall(nil), calls...)
	}
}

func (a *Agent) recordNativeToolCalls(ctx *react.Context, thought string) {
	recordStepCalls(ctx)
	calls := ctx.Tool.PendingToolCalls
	if thought != "" {
		ctx.Emit(react.EventAnswerThought, map[string]any{"thought": thought})
		a.Output("思考: " + thought)
	}
	if a.Memory != nil && thought != "" {
		a.Memory.Append("assistant", thought, nil)
	}
	message := domain.Message{Role: "assistant", Content: thought}
	if ctx.LastReasoning != "" {
		message.ReasoningContent = ctx.LastReasoning
	}
	if len(calls) > 0 {
		message.ToolCalls = domain.WireFromToolCalls(calls)
	}
	ctx.Messages = append(ctx.Messages, message)
}

func (a *Agent) degradeAndContinue(ctx *react.Context) []react.Event {
	a.degradeCount++
	if a.degradeCount > 3 {
		a.Output("[策略降级] 超过最大降级次数，终止流程。")
		return []react.Event{{Type: react.EventAbort}}
	}
	ctx.Run.Strategy = react.SelectStrategy(ctx.Memory.SessionCaps, a.Client.Caps)
	a.Output("[策略降级] → " + strategyName(ctx.Run.Strategy))
	if ctx.Run.Strategy != react.StrategyNativeTools {
		newMessages := a.buildMessages(ctx, ctx.Run.Question)
		if ctx.InitialCount <= len(ctx.Messages) {
			ctx.Messages = append(newMessages, ctx.Messages[ctx.InitialCount:]...)
			ctx.InitialCount = len(newMessages)
		}
	}
	return []react.Event{{Type: react.EventRoundReady, Payload: map[string]any{"strategy": strategyName(ctx.Run.Strategy)}}}
}

func (a *Agent) emitRetryNudge(ctx *react.Context, reason react.RetryReason, detail string) {
	switch reason {
	case react.RetryEmptyResponse:
		hint := ""
		if a.Client.LastError != "" {
			hint = fmt.Sprintf(" (LLM last_error: %s)", truncate(a.Client.LastError, 200))
		}
		a.Output(fmt.Sprintf("[重试 %d/%d] LLM 返回空响应%s。提示给出答案...", ctx.Run.JSONRetries, ctx.Run.MaxJSONRetries, hint))
		ctx.Messages = append(ctx.Messages, domain.Message{Role: "user", Content: "请根据工具执行结果，直接给出清晰完整的最终答案。"})
	case react.RetryTruncated:
		a.Output(fmt.Sprintf("[续写 %d/%d] 上一次回复达到输出长度上限，从断点继续", ctx.Run.JSONRetries, ctx.Run.MaxJSONRetries))
		ctx.Run.PartialAnswer += ctx.LastResponseText
		ctx.Messages = append(ctx.Messages, domain.Message{
			Role: "user",
			Content: "你的上一次回复因输出长度上限被截断。" +
				"请从断点紧接着继续写完剩余内容：不要重复已写部分，不要缩短，不要总结。" +
				"若在 JSON 字符串中间被截断，只补全剩余 JSON，保持合法。",
		})
	default:
		label := detail
		if label == "" {
			label = fmt.Sprintf("%d", reason)
		}
		a.Output(fmt.Sprintf("[JSON 重试 %d/%d] %s", ctx.Run.JSONRetries, ctx.Run.MaxJSONRetries, label))
		raw := ctx.LastResponseText
		if len([]rune(raw)) > 2000 {
			raw = string([]rune(raw)[:2000]) + "\n...[响应截断]..."
		}
		ctx.Messages = append(ctx.Messages, domain.Message{Role: "assistant", Content: raw})
		ctx.Messages = append(ctx.Messages, domain.Message{
			Role:    "user",
			Content: fmt.Sprintf("你的上一次回复不是合法的 JSON。错误: %s。\n%s", label, prompts.JSONFormatSection()),
		})
	}
}

func (a *Agent) joinPartialAnswer(ctx *react.Context, text string) *string {
	partial := ctx.Run.PartialAnswer
	ctx.Run.PartialAnswer = ""
	body := text
	parsed := jsonx.Parse(body)
	if parsed["type"] == "answer" {
		if answer, ok := parsed["text"].(string); ok {
			body = answer
		}
	}
	if partial != "" {
		body = partial + body
	}
	return &body
}

func (a *Agent) buildMessages(ctx *react.Context, question string) []domain.Message {
	if a.MCPContextProvider != nil {
		a.MCPContext = a.MCPContextProvider()
	}
	extra := []string{}
	if a.Config.Persona.AgentName != "" || a.Config.Persona.Identity != "" || a.Config.Persona.Tone != "" || len(a.Config.Persona.Projects) > 0 {
		if persona := prompts.CompilePersona(a.Config.Persona); persona != "" {
			extra = append(extra, persona)
		}
	}
	if fragments := prompts.CoreFragments(); fragments != "" {
		extra = append(extra, fragments)
	}
	conversation := a.ConversationContext
	if a.Memory != nil {
		conversation = a.memoryConversation()
	}
	if len(extra) > 0 {
		suffix := strings.Join(extra, "\n\n")
		if conversation != "" {
			conversation += "\n\n" + suffix
		} else {
			conversation = suffix
		}
	}
	todoContext := ""
	if a.ToolTodo() != nil {
		todoContext = a.ToolTodo().FormatContext()
	}
	sections := prompts.BuildSections(prompts.Sections{
		Memory:       a.memoryContext.Project,
		Private:      a.memoryContext.Private,
		Skills:       a.SkillContext,
		MCP:          a.MCPContext,
		Conversation: conversation,
		Project:      prompts.ProjectInstructions(a.Workspace, ""),
		Appendix:     strings.TrimSpace(a.Config.AppendSystemPrompt),
		Environment:  prompts.EnvironmentBlock(a.Workspace, time.Now()),
		Todo:         todoContext,
	})
	if a.PlanMode != nil && a.PlanMode() {
		planBlock := "[计划模式 PLAN MODE — 当前会话状态]\n" +
			"当前处于计划模式：你只能使用只读工具（检索/阅读/浏览类）。写入、执行、修改外部状态的工具都会被系统拦截。\n" +
			"完成调研后必须调用 exit_plan_mode 工具，把完整的最终计划文档（Markdown）作为 plan 参数提交；" +
			"计划会完整展示给用户审批，批准后计划模式自动退出。\n" +
			"计划模式下不要使用 todo_add/todo_update。"
		if sections["append_system_prompt"] != "" {
			sections["append_system_prompt"] += "\n\n" + planBlock
		} else {
			sections["append_system_prompt"] = planBlock
		}
	}
	systemRules := prompts.SystemRules(a.Client.Caps.SupportsThinking)
	messages := prompts.AssembleMessages(systemRules, ctx.Tool.ToolsDesc, sections,
		question+a.AttachmentNote, "", ctx.Run.Strategy != react.StrategyNativeTools)
	out := make([]domain.Message, 0, len(messages))
	for _, message := range messages {
		role, _ := message["role"].(string)
		private, _ := message["private"].(bool)
		out = append(out, domain.Message{Role: role, Content: message["content"], Private: private})
	}
	if len(a.Images) > 0 {
		for index := len(out) - 1; index >= 0; index-- {
			if out[index].Role != "user" {
				continue
			}
			text, _ := out[index].Content.(string)
			parts := []any{map[string]any{"type": "text", "text": text}}
			for _, image := range a.Images {
				parts = append(parts, map[string]any{
					"type":      "image_url",
					"image_url": map[string]any{"url": image["data_url"]},
				})
			}
			out[index].Content = parts
			break
		}
	}
	return out
}

func (a *Agent) memoryConversation() string {
	entries := a.Memory.ShortTerm.All()
	if len(entries) == 0 {
		return ""
	}
	summary := a.Memory.ShortTerm.Summary()
	nTurns := 3
	if summary != "" {
		nTurns = 2
	}
	turns := collectRecentTurns(entries, nTurns)
	if len(turns) == 0 {
		return ""
	}
	if summary != "" {
		return "== 对话历史摘要 ==\n" + summary + "\n\n== 最近对话 ==\n" + formatTurnsForContext(turns) + "\n\n"
	}
	return "== 近期对话 ==\n" + formatTurnsForContext(turns) + "\n\n"
}

func collectRecentTurns(entries []memory.Entry, limit int) [][]memory.Entry {
	turns := [][]memory.Entry{}
	current := []memory.Entry{}
	for _, entry := range entries {
		switch {
		case entry.Role == "user":
			if len(current) > 0 {
				turns = append(turns, current)
			}
			current = []memory.Entry{entry}
		case entry.Role == "system" && strings.HasPrefix(entry.Content, "["):
			if len(current) > 0 {
				current = append(current, entry)
				turns = append(turns, current)
				current = nil
			}
		case len(current) > 0:
			current = append(current, entry)
		}
	}
	if len(current) > 0 {
		turns = append(turns, current)
	}
	if limit > 0 && len(turns) > limit {
		turns = turns[len(turns)-limit:]
	}
	return turns
}

func formatTurnsForContext(turns [][]memory.Entry) string {
	labels := map[string]string{"user": "用户", "assistant": "助手", "tool": "工具"}
	lines := []string{}
	for _, turn := range turns {
		for _, entry := range turn {
			if displayOnly, _ := entry.Metadata["display_only"].(bool); displayOnly {
				continue
			}
			if entry.Role == "system" && strings.HasPrefix(entry.Content, "[最终答案]") {
				answer := strings.TrimSpace(strings.TrimPrefix(entry.Content, "[最终答案]"))
				if answer != "" {
					lines = append(lines, "助手: "+answer)
				}
				continue
			}
			if entry.Role == "system" {
				continue
			}
			content := entry.Content
			if entry.Role == "tool" {
				content = formatToolForContext(content, 2000)
			}
			label := labels[entry.Role]
			if label == "" {
				label = entry.Role
			}
			lines = append(lines, label+": "+content)
		}
	}
	return strings.Join(lines, "\n")
}

func toolMemoryContent(name, rendered string) string {
	if name == "" {
		return rendered
	}
	return "[" + name + "] " + rendered
}

func stripToolTag(content string) string {
	if !strings.HasPrefix(content, "[") {
		return content
	}
	end := strings.Index(content, "]")
	if end <= 1 {
		return content
	}
	name := content[1:end]
	for _, char := range name {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') &&
			(char < '0' || char > '9') && char != '_' && char != '-' {
			return content
		}
	}
	return strings.TrimSpace(content[end+1:])
}

func formatToolForContext(content string, limit int) string {
	observation := stripToolTag(content)
	if index := strings.Index(observation, "Observation: "); index >= 0 {
		observation = observation[index+len("Observation: "):]
	}
	observation = strings.Join(strings.Fields(observation), " ")
	if len([]rune(observation)) > limit {
		observation = string([]rune(observation)[:limit]) + fmt.Sprintf("\n...[已截断，原始长度 %d 字符]", len([]rune(observation)))
	}
	return "[工具] " + observation
}

func (a *Agent) ToolTodo() *tools.TodoList {
	return a.Todo
}

func (a *Agent) toolsFor(strategy react.CallingStrategy) []map[string]any {
	if strategy != react.StrategyNativeTools {
		return []map[string]any{}
	}
	return a.Registry.ToOpenAITools(a.AgentID)
}

func appendJSONSection(messages []domain.Message) {
	if len(messages) == 0 {
		return
	}
	last := &messages[len(messages)-1]
	content, ok := last.Content.(string)
	if !ok {
		return
	}
	if strings.Contains(content, "== 输出格式") || strings.Contains(content, "== 杈撳嚭鏍煎紡") {
		return
	}
	last.Content = content + "\n\n" + prompts.JSONFormatSection()
}

func (a *Agent) streamHandler(ctx *react.Context) llm.TokenFunc {
	if ctx.Run.Strategy != react.StrategyNativeTools {
		return nil
	}
	return func(text string, reasoning bool) {
		eventType := react.EventStreamToken
		if reasoning {
			eventType = react.EventStreamReasoning
		}
		ctx.Emit(eventType, map[string]any{"token": text})
	}
}

func ensureToolCallIDs(calls []domain.ToolCall, step int) []domain.ToolCall {
	out := make([]domain.ToolCall, 0, len(calls))
	used := make(map[string]bool, len(calls))
	for _, call := range calls {
		used[strings.TrimSpace(call.ID)] = false
	}
	for index, call := range calls {
		id := strings.TrimSpace(call.ID)
		if id == "" || used[id] {
			base := fmt.Sprintf("call_%d_%d", step, index)
			id = base
			for suffix := 1; ; suffix++ {
				if _, reserved := used[id]; !reserved {
					break
				}
				id = fmt.Sprintf("%s_%d", base, suffix)
			}
		}
		used[id] = true
		call.ID = id
		out = append(out, call)
	}
	return out
}

func summarizeToolResult(result any) string {
	switch value := result.(type) {
	case map[string]any:
		message, _ := value["message"].(string)
		if strings.TrimSpace(message) == "" {
			return jsonx.PyString(value)
		}
		preview, _ := value["preview"].(map[string]any)
		if preview == nil {
			return message
		}
		text, _ := preview["text"].(string)
		if strings.TrimSpace(text) == "" {
			return message
		}
		return message + "\n\nDiff preview:\n" + text
	case string:
		return value
	default:
		return jsonx.PyString(value)
	}
}

func strategyName(strategy react.CallingStrategy) string {
	switch strategy {
	case react.StrategyNativeTools:
		return react.StrategyNativeTools.String()
	case react.StrategyJSONMode:
		return "JSON_MODE"
	case react.StrategyPromptJSON:
		return "PROMPT_JSON"
	case react.StrategyPlainText:
		return "PLAIN_TEXT"
	default:
		return ""
	}
}

func isProtocolJSON(text string) bool {
	if parsed, ok := jsonx.TryFix(text); ok {
		if object, isObject := parsed.(map[string]any); isObject {
			if _, hasAnswer := object["answer"]; hasAnswer {
				return true
			}
			_, hasTool := object["tool"]
			_, hasParams := object["params"]
			return hasTool && hasParams
		}
	}
	normalized := jsonx.Normalize(text)
	for _, marker := range []string{`{"thought":`, `{"answer":`, `{"tool":`, `{"params":`} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func tryFixOK(text string) bool {
	_, ok := jsonx.TryFix(text)
	return ok
}

func looksLikeProtocolJSON(text string) bool {
	parsed := jsonx.Parse(text)
	kind, _ := parsed["type"].(string)
	if kind == "tool_call" || kind == "answer" {
		return true
	}
	normalized := jsonx.Normalize(strings.TrimSpace(text))
	for _, marker := range []string{`"thought"`, `"answer"`, `"tool"`, `"params"`} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func formatArguments(arguments map[string]any) string {
	parts := make([]string, 0, len(arguments))
	for key, value := range arguments {
		parts = append(parts, fmt.Sprintf("%s=%v", key, value))
	}
	return strings.Join(parts, ", ")
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func (a *Agent) context() context.Context {
	if a.runContext != nil {
		return a.runContext
	}
	return context.Background()
}
