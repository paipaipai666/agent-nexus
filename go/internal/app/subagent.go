package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"agentnexus/internal/agent"
	"agentnexus/internal/mcp"
	"agentnexus/internal/tools"
)

func registerSubagentTool(registry *tools.Registry, runtime *Runtime, workspace string, session *Session) {
	meta := tools.ToolMeta{
		Name: "subagent_run",
		Description: "把边界清晰、输入充分、可独立完成的子任务委派给子代理并同步等待结果。" +
			"默认 explorer（检索/阅读/归纳）；需要执行命令或验证结果时使用 executor。" +
			"参数: task(任务描述,必填), role(explorer|executor), name(可选子代理名), allowed_tools(可选工具白名单)。" +
			"[不适用] 简单单步任务（直接用具体工具）；需要并行后台任务（尚未支持）。",
		ParamSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task": map[string]any{"type": "string", "description": "子任务描述"},
				"role": map[string]any{"type": "string", "enum": []any{"explorer", "executor"}, "default": "explorer"},
				"name": map[string]any{"type": "string"},
				"allowed_tools": map[string]any{
					"type": "array", "items": map[string]any{"type": "string"},
				},
			},
			"required": []any{"task"},
		},
		RiskLevel: tools.RiskMedium, TimeoutSec: 300, AuditEnabled: true,
		SourceType: "builtin", SourceID: "builtin", Enabled: true, ConcurrencySafe: true,
	}
	_ = registry.Register(meta, func(params map[string]any) (any, error) {
		params["session_id"] = session.ID
		params["run_id"] = session.CurrentRunID()
		return runtime.runSubagent(workspace, params)
	})
	if !runtime.Settings().SubagentCollaborationEnabled {
		return
	}
	startMeta := meta
	startMeta.Name = "subagent_start"
	startMeta.Description = "启动后台子任务并立即返回身份。主代理可以继续工作，随后用 subagent_wait 获取结果。" +
		"参数: task(任务描述,必填), role(explorer|executor), name, allowed_tools。" +
		"[不适用] 需要本轮同步拿到结果（用 subagent_run）。"
	startMeta.TimeoutSec = 30
	_ = registry.Register(startMeta, func(params map[string]any) (any, error) {
		subagentID := "sub_" + randomRunID()
		params["subagent_id"] = subagentID
		params["session_id"] = session.ID
		params["run_id"] = session.CurrentRunID()
		go func() {
			_, _ = runtime.runSubagent(workspace, params)
		}()
		payload, _ := json.Marshal(map[string]any{
			"status": "started", "subagent_id": subagentID, "role": params["role"],
		})
		return string(payload), nil
	})
	waitMeta := tools.ToolMeta{
		Name: "subagent_wait",
		Description: "等待子代理完成并返回状态与答案。参数: subagent_id(可选，默认等待全部), timeout(秒，默认30)。" +
			"等待不调用模型。[不适用] 尚无运行中的子代理。",
		ParamSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"subagent_id": map[string]any{"type": "string"},
				"timeout":     map[string]any{"type": "number", "default": 30, "maximum": 60},
			},
		},
		RiskLevel: tools.RiskLow, TimeoutSec: 65, AuditEnabled: true,
		SourceType: "builtin", SourceID: "builtin", Enabled: true, ReadOnly: true,
	}
	_ = registry.Register(waitMeta, func(params map[string]any) (any, error) {
		target, _ := params["subagent_id"].(string)
		timeout := 30.0
		if value, ok := params["timeout"].(float64); ok && value > 0 {
			timeout = value
		}
		deadline := time.Now().Add(time.Duration(timeout * float64(time.Second)))
		for {
			results := runtime.Subagents("")
			allDone := true
			pendingQuestion := false
			for _, record := range results {
				if target != "" && record["id"] != target {
					continue
				}
				if record["status"] == "running" {
					allDone = false
				}
				if questions, ok := record["questions"].([]map[string]any); ok {
					for _, question := range questions {
						if question["status"] == "pending" {
							pendingQuestion = true
						}
					}
				}
			}
			if allDone || pendingQuestion || time.Now().After(deadline) {
				filtered := []map[string]any{}
				for _, record := range results {
					if target == "" || record["id"] == target {
						filtered = append(filtered, record)
					}
				}
				payload, _ := json.Marshal(map[string]any{"subagents": filtered})
				return string(payload), nil
			}
			time.Sleep(200 * time.Millisecond)
		}
	})
	sendMeta := tools.ToolMeta{
		Name: "subagent_send",
		Description: "向子代理追加指令，或用 question_id 回答其问题。参数: subagent_id(必填), content(必填), question_id(可选)。" +
			"[不适用] 首次发起子任务（用 subagent_start）。",
		ParamSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"subagent_id": map[string]any{"type": "string"},
				"content":     map[string]any{"type": "string", "maxLength": 16000},
				"question_id": map[string]any{"type": "integer", "minimum": 1},
			},
			"required": []any{"subagent_id", "content"},
		},
		RiskLevel: tools.RiskLow, TimeoutSec: 30, AuditEnabled: true,
		SourceType: "builtin", SourceID: "builtin", Enabled: true,
	}
	_ = registry.Register(sendMeta, func(params map[string]any) (any, error) {
		subagentID, _ := params["subagent_id"].(string)
		content, _ := params["content"].(string)
		questionID := 0
		if value, ok := params["question_id"].(float64); ok {
			questionID = int(value)
		}
		if !runtime.sendSubagentMessageWithQuestion(subagentID, content, questionID) {
			return nil, fmt.Errorf("subagent not found: %s", subagentID)
		}
		status := "queued"
		if questionID > 0 {
			status = "answered"
		}
		payload, _ := json.Marshal(map[string]any{
			"status": status, "subagent_id": subagentID, "question_id": questionID,
		})
		return string(payload), nil
	})
}

func (r *Runtime) runSubagent(parentWorkspace string, params map[string]any) (any, error) {
	task, _ := params["task"].(string)
	if task == "" {
		return nil, fmt.Errorf("task is required")
	}
	role, _ := params["role"].(string)
	if role != "explorer" && role != "executor" {
		role = "explorer"
	}
	name, _ := params["name"].(string)
	if name == "" {
		name = role
	}
	allowed := []string{}
	if values, ok := params["allowed_tools"].([]any); ok {
		for _, value := range values {
			if text, ok := value.(string); ok {
				allowed = append(allowed, text)
			}
		}
	}
	presets := map[string][]string{
		"explorer": {"grep_search", "web_search", "web_fetch", "file_read", "file_list"},
		"executor": {"shell_exec", "file_read", "file_list", "file_write", "grep_search"},
	}
	if len(allowed) == 0 {
		allowed = presets[role]
	}
	select {
	case r.subagentSem <- struct{}{}:
		defer func() { <-r.subagentSem }()
	default:
		return nil, fmt.Errorf("subagent concurrency limit reached")
	}
	subagentID, _ := params["subagent_id"].(string)
	if subagentID == "" {
		subagentID = "sub_" + randomRunID()
	}
	settings := r.Settings()
	timeout := time.Duration(settings.SubagentTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	inbox := make(chan string, 16)
	sessionID, _ := params["session_id"].(string)
	runID, _ := params["run_id"].(string)
	record := map[string]any{
		"id": subagentID, "name": name, "role": role, "task": task,
		"session_id": sessionID, "run_id": runID,
		"status": "running", "started_at": time.Now().UTC().Format(time.RFC3339),
		"messages": []map[string]any{}, "inbox": inbox,
		"questions": []map[string]any{}, "answers": map[int]chan string{}, "next_question": 0,
		"cancel": cancel,
	}
	r.mu.Lock()
	r.subagents[subagentID] = record
	r.mu.Unlock()
	finish := func(status, answer, errorText string) bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return finishSubagent(record, status, answer, errorText)
	}
	client := agent.NewLLMClient(settings)
	childRegistry := tools.NewRegistry()
	childToolkit := tools.NewToolkit(settings, parentWorkspace)
	childToolkit.NonInteractive = true
	if err := tools.RegisterCoreTools(childRegistry, childToolkit); err != nil {
		finish("failed", "", err.Error())
		return nil, err
	}
	if err := tools.RegisterWebTools(childRegistry, childToolkit); err != nil {
		finish("failed", "", err.Error())
		return nil, err
	}
	if r.MCP != nil {
		r.MCP.RegisterTools(childRegistry)
	}
	childRegistry.Restrict(allowed)
	registerChildSubagentTools(childRegistry, r, subagentID)
	if len(childRegistry.List()) == 0 {
		err := fmt.Errorf("no allowed tools available for role %s", role)
		finish("failed", "", err.Error())
		return nil, err
	}
	child := agent.New(settings, client, childRegistry, parentWorkspace)
	child.Inbox = inbox
	child.AgentID = "subagent_" + role
	child.Hooks = r.Hooks
	if r.Skills != nil {
		child.SkillContext = r.Skills.Context("")
	}
	result, err := child.Run(ctx, task)
	answer := ""
	if result != nil && result.Answer != nil {
		answer = *result.Answer
	}
	if err != nil {
		finish("failed", answer, err.Error())
		return nil, err
	}
	if !finish("completed", answer, "") {
		return nil, context.Canceled
	}
	payload := map[string]any{
		"status": "completed", "subagent_id": subagentID, "name": name, "role": role,
		"answer": answer, "steps": child.StepCount,
		"input_tokens": child.TotalUsage.InputTokens, "output_tokens": child.TotalUsage.OutputTokens,
	}
	raw, _ := json.Marshal(payload)
	return string(raw), nil
}

func (r *Runtime) Subagents(sessionID string) []map[string]any {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := []map[string]any{}
	for _, record := range r.subagents {
		if sessionID != "" {
			recordSession, _ := record["session_id"].(string)
			if recordSession != sessionID {
				continue
			}
		}
		copy := map[string]any{}
		for key, value := range record {
			if key == "cancel" || key == "inbox" || key == "answers" || key == "next_question" || key == "session_id" || key == "run_id" {
				continue
			}
			copy[key] = value
		}
		out = append(out, copy)
	}
	return out
}

func (r *Runtime) CancelSubagent(subagentID string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record := r.subagents[subagentID]
	if record == nil {
		return "", false
	}
	cancel, _ := record["cancel"].(context.CancelFunc)
	if finishSubagent(record, "cancelled", "", "") && cancel != nil {
		cancel()
	}
	status, _ := record["status"].(string)
	return status, true
}

func finishSubagent(record map[string]any, status, answer, errorText string) bool {
	if record["status"] != "running" {
		return false
	}
	record["status"] = status
	record["answer"] = answer
	record["error"] = errorText
	record["finished_at"] = time.Now().UTC().Format(time.RFC3339)
	delete(record, "cancel")
	return true
}

func mcpContext(manager *mcp.Manager) string {
	status := manager.Status()
	servers, _ := status["servers"].([]mcp.ServerState)
	lines := []string{}
	for _, server := range servers {
		if len(server.ToolNames) == 0 && server.ResourceCount == 0 && server.PromptCount == 0 {
			continue
		}
		line := "MCP " + server.Name + " (" + server.Transport + "): tools=" + strings.Join(server.ToolNames, ", ")
		if server.ResourceCount > 0 {
			line += " resources=" + itoa(server.ResourceCount)
		}
		if server.PromptCount > 0 {
			line += " prompts=" + itoa(server.PromptCount)
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	return "== MCP 上下文 ==\n" + strings.Join(lines, "\n")
}

func (r *Runtime) SendSubagentMessage(subagentID, content string) bool {
	r.mu.Lock()
	record := r.subagents[subagentID]
	if record == nil || record["status"] != "running" {
		r.mu.Unlock()
		return false
	}
	inbox, _ := record["inbox"].(chan string)
	r.mu.Unlock()
	r.appendSubagentMessage(subagentID, "user", content)
	if inbox != nil {
		select {
		case inbox <- content:
		default:
		}
	}
	return true
}

func (r *Runtime) SubagentMessages(subagentID string) []map[string]any {
	r.mu.RLock()
	defer r.mu.RUnlock()
	record := r.subagents[subagentID]
	if record == nil {
		return []map[string]any{}
	}
	messages, _ := record["messages"].([]map[string]any)
	return append([]map[string]any(nil), messages...)
}

func registerChildSubagentTools(registry *tools.Registry, runtime *Runtime, subagentID string) {
	if !runtime.Settings().SubagentCollaborationEnabled {
		return
	}
	reportMeta := tools.ToolMeta{
		Name:        "subagent_report",
		Description: "向主代理汇报阶段进展，返回持久化回执。参数: content(必填), request_id(可选)。",
		ParamSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"content":    map[string]any{"type": "string", "maxLength": 16000},
				"request_id": map[string]any{"type": "string", "maxLength": 128},
			},
			"required": []any{"content"},
		},
		RiskLevel: tools.RiskLow, TimeoutSec: 30, AuditEnabled: true,
		SourceType: "builtin", SourceID: "builtin", Enabled: true, ReadOnly: true,
	}
	_ = registry.Register(reportMeta, func(params map[string]any) (any, error) {
		content, _ := params["content"].(string)
		runtime.appendSubagentMessage(subagentID, "report", content)
		return "[subagent_report] 已向主代理汇报。", nil
	})
	askMeta := tools.ToolMeta{
		Name:        "subagent_ask",
		Description: "向主代理提问并等待答复。参数: content(必填), timeout(秒，默认120)。",
		ParamSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"content": map[string]any{"type": "string", "maxLength": 16000},
				"timeout": map[string]any{"type": "number", "default": 120, "maximum": 120},
			},
			"required": []any{"content"},
		},
		RiskLevel: tools.RiskLow, TimeoutSec: 125, AuditEnabled: true,
		SourceType: "builtin", SourceID: "builtin", Enabled: true, ReadOnly: true,
	}
	_ = registry.Register(askMeta, func(params map[string]any) (any, error) {
		content, _ := params["content"].(string)
		timeout := 120.0
		if value, ok := params["timeout"].(float64); ok && value > 0 {
			timeout = value
		}
		return runtime.askParent(subagentID, content, time.Duration(timeout*float64(time.Second))), nil
	})
}

func (r *Runtime) appendSubagentMessage(subagentID, role, content string, questionID ...int) {
	r.mu.Lock()
	record := r.subagents[subagentID]
	if record == nil {
		r.mu.Unlock()
		return
	}
	messages, _ := record["messages"].([]map[string]any)
	messageID := len(messages) + 1
	entry := map[string]any{
		"id": messageID, "role": role, "content": content,
		"ts": time.Now().UTC().Format(time.RFC3339),
	}
	if len(questionID) > 0 && questionID[0] > 0 {
		entry["question_id"] = questionID[0]
	}
	record["messages"] = append(messages, entry)
	sessionID, _ := record["session_id"].(string)
	runID, _ := record["run_id"].(string)
	r.mu.Unlock()
	if sessionID != "" && runID != "" {
		qid := 0
		if len(questionID) > 0 {
			qid = questionID[0]
		}
		_, _ = r.MemoryStore.RecordCollaborationMessage(sessionID, runID, subagentID, role, content, qid)
	}
}

func (r *Runtime) askParent(subagentID, content string, timeout time.Duration) string {
	r.mu.Lock()
	record := r.subagents[subagentID]
	if record == nil {
		r.mu.Unlock()
		return "[subagent_ask] 子代理上下文不存在。"
	}
	next, _ := record["next_question"].(int)
	next++
	record["next_question"] = next
	answers, _ := record["answers"].(map[int]chan string)
	if answers == nil {
		answers = map[int]chan string{}
		record["answers"] = answers
	}
	channel := make(chan string, 1)
	answers[next] = channel
	questions, _ := record["questions"].([]map[string]any)
	questions = append(questions, map[string]any{
		"question_id": next, "content": content, "status": "pending",
		"created_at": time.Now().UTC().Format(time.RFC3339),
	})
	record["questions"] = questions
	r.mu.Unlock()
	r.appendSubagentMessage(subagentID, "question", content, next)
	select {
	case answer := <-channel:
		r.mu.Lock()
		if questions, ok := r.subagents[subagentID]["questions"].([]map[string]any); ok {
			for index := range questions {
				if questions[index]["question_id"] == next {
					questions[index]["status"] = "answered"
					questions[index]["answer"] = answer
				}
			}
		}
		r.mu.Unlock()
		return "[subagent_ask] 主代理答复: " + answer
	case <-time.After(timeout):
		r.mu.Lock()
		if questions, ok := r.subagents[subagentID]["questions"].([]map[string]any); ok {
			for index := range questions {
				if questions[index]["question_id"] == next {
					questions[index]["status"] = "timeout"
				}
			}
		}
		r.mu.Unlock()
		return "[subagent_ask] 等待主代理答复超时。"
	}
}

func (r *Runtime) sendSubagentMessageWithQuestion(subagentID, content string, questionID int) bool {
	if questionID <= 0 {
		return r.SendSubagentMessage(subagentID, content)
	}
	r.mu.Lock()
	record := r.subagents[subagentID]
	if record == nil {
		r.mu.Unlock()
		return false
	}
	answers, _ := record["answers"].(map[int]chan string)
	channel := answers[questionID]
	r.mu.Unlock()
	if channel == nil {
		return false
	}
	select {
	case channel <- content:
		r.mu.Lock()
		if current := r.subagents[subagentID]; current != nil {
			if answerMap, ok := current["answers"].(map[int]chan string); ok {
				delete(answerMap, questionID)
			}
		}
		r.mu.Unlock()
		r.appendSubagentMessage(subagentID, "answer", content, questionID)
		return true
	default:
		return false
	}
}
