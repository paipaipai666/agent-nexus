package cli

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/observability"
	"agentnexus/internal/trace"
)

func sessionCommand(runtime *app.Runtime, session *app.Session, command string, args []string) (string, bool) {
	switch command {
	case "/plan":
		if len(args) > 0 {
			if len(args) != 1 || !strings.EqualFold(args[0], "on") && !strings.EqualFold(args[0], "off") {
				return "usage: /plan [on|off]", true
			}
			session.SetPlanMode(strings.EqualFold(args[0], "on"))
		}
		return fmt.Sprintf("plan mode %v", session.PlanModeEnabled()), true
	case "/think", "/effort":
		return effortCommand(session, args), true
	case "/memory":
		return runTUIMemoryCommand(runtime, session, args), true
	case "/audit":
		entries := session.Agent.Registry.RecentAudit("", 20)
		lines := []string{}
		for index := len(entries) - 1; index >= 0; index-- {
			entry := entries[index]
			lines = append(lines, fmt.Sprintf("%s %s %s %.1fms", entry.ToolName, entry.Caller, entry.Status, entry.DurationMS))
		}
		if len(lines) == 0 {
			return "no audit records", true
		}
		return strings.Join(lines, "\n"), true
	case "/skill":
		if len(args) != 1 {
			return "usage: /skill ID", true
		}
		entry := runtime.Skills.Use(args[0])
		if entry == nil {
			return "Skill not found: " + args[0], true
		}
		session.Agent.SkillContext = runtime.Skills.Context(entry.QualifiedID())
		return "Using skill " + entry.QualifiedID(), true
	}
	return "", false
}

func effortCommand(session *app.Session, args []string) string {
	const usage = "usage: /effort [default|none|low|medium|high]"
	if len(args) > 1 {
		return usage
	}
	if len(args) == 1 {
		level := args[0]
		switch level {
		case "default":
			session.ThinkingEffort, session.Agent.ThinkingEffort = nil, ""
		case "none", "low", "medium", "high":
			session.ThinkingEffort, session.Agent.ThinkingEffort = &level, level
		default:
			return usage
		}
	}
	if session.ThinkingEffort == nil {
		return "thinking effort default"
	}
	return "thinking effort " + *session.ThinkingEffort
}

func switchTUISession(runtime *app.Runtime, session *app.Session, command string, args []string) (*app.Session, string) {
	if command == "/new" {
		if len(args) != 0 {
			return nil, "usage: /new"
		}
		next, err := runtime.CreateSession("", "", session.Workspace)
		if err != nil {
			return nil, err.Error()
		}
		return next, "New session " + next.ID
	}
	if len(args) != 1 {
		return nil, "usage: /resume ID"
	}
	belongs, err := runtime.MemoryStore.SessionBelongsToWorkspace(args[0], session.Workspace)
	if err != nil {
		return nil, err.Error()
	}
	if !belongs {
		return nil, "Session not found in this directory: " + args[0]
	}
	next, err := runtime.RestoreSession(args[0], session.Workspace)
	if err != nil {
		return nil, err.Error()
	}
	return next, "Resumed session " + next.ID
}

func (m *bubbleModel) handleExtendedSlash(fields []string) (string, bool) {
	command := fields[0]
	args := fields[1:]
	switch command {
	case "/stop":
		if m.session.CancelRun() {
			return "stop requested", true
		}
		return "no running task", true
	case "/todo":
		if m.session.Todo == nil {
			return "no todo list", true
		}
		lines := []string{}
		for _, item := range m.session.Todo.Items {
			lines = append(lines, fmt.Sprintf("#%d [%s] %s", item.ID, item.Status, item.Description))
		}
		if len(lines) == 0 {
			return "todo list is empty", true
		}
		return strings.Join(lines, "\n"), true
	case "/subagents":
		return m.subagentCommand(args), true
	case "/timeline":
		events, err := m.runtime.MemoryStore.ListEvents(m.session.ID, 0, 50)
		if err != nil {
			return err.Error(), true
		}
		lines := []string{}
		for _, event := range events {
			lines = append(lines, fmt.Sprintf("#%d %s %v", event.ID, event.EventType, event.Payload))
		}
		if len(lines) == 0 {
			return "no timeline events", true
		}
		return strings.Join(lines, "\n"), true
	case "/context":
		if len(args) < 2 {
			return "usage: /context RUN_ID STEP_ID", true
		}
		step, _ := strconv.Atoi(args[1])
		snapshot, err := m.runtime.MemoryStore.GetSnapshot(m.session.ID, args[0], step)
		if err != nil || snapshot == nil {
			return "context snapshot not found", true
		}
		return fmt.Sprintf("%v", snapshot["messages"]), true
	}
	if output, ok := m.historyCommand(command, args); ok {
		return output, true
	}
	if output, ok := m.diagnosticCommand(command, args); ok {
		return output, true
	}
	return m.settingsCommand(command, args)
}

func (m *bubbleModel) historyCommand(command string, args []string) (string, bool) {
	switch command {
	case "/recover":
		action := "status"
		if len(args) > 0 {
			action = args[0]
		}
		if action == "retry" || action == "save" {
			recovery, err := m.session.RetrySave()
			if err != nil {
				return err.Error(), true
			}
			return fmt.Sprintf("%v", recovery), true
		}
		return fmt.Sprintf("%v", m.session.Recovery()), true
	case "/undo":
		checkpoint, err := m.session.Undo()
		if err != nil {
			return err.Error(), true
		}
		if checkpoint == nil {
			return "no checkpoint to undo", true
		}
		return "undone: " + fmt.Sprint(checkpoint["id"]), true
	case "/redo":
		checkpoint, err := m.session.Redo()
		if err != nil {
			return err.Error(), true
		}
		if checkpoint == nil {
			return "no checkpoint to redo", true
		}
		return "redone: " + fmt.Sprint(checkpoint["id"]), true
	case "/reset":
		if err := m.session.ResetHistory(); err != nil {
			return err.Error(), true
		}
		m.lines = nil
		return "session history reset", true
	case "/compact":
		instructions := strings.Join(args, " ")
		saved := m.session.Memory.MaybeCompact(1, instructions, false)
		return fmt.Sprintf("compacted, tokens saved: %d", saved), true
	}
	return "", false
}

func (m *bubbleModel) diagnosticCommand(command string, args []string) (string, bool) {
	switch command {
	case "/stats":
		days := 7
		if len(args) > 0 {
			days, _ = strconv.Atoi(args[0])
		}
		stats := observability.ComputeStats(m.runtime.Settings().TracesDir, days)
		return fmt.Sprintf("tasks=%v success=%.1f%% tokens=%v/%v tools=%v",
			stats["total_tasks"], floatValue(stats["task_success_rate"])*100,
			stats["total_input_tokens"], stats["total_output_tokens"], stats["tool_total_count"]), true
	case "/logs":
		spans := trace.ReadSpans(m.runtime.Settings().TracesDir, 1)
		lines := []string{}
		for index, span := range spans {
			if index >= 20 {
				break
			}
			lines = append(lines, fmt.Sprintf("%s %s %.0fms", span.TraceID, span.Name, span.LatencyMS))
		}
		if len(lines) == 0 {
			return "no trace records", true
		}
		return strings.Join(lines, "\n"), true
	case "/trace":
		if len(args) == 0 {
			return "usage: /trace TRACE_ID", true
		}
		spans := trace.ReadSpans(m.runtime.Settings().TracesDir, 0)
		lines := []string{}
		for _, span := range spans {
			if span.TraceID == args[0] {
				lines = append(lines, span.Name)
			}
		}
		if len(lines) == 0 {
			return "trace not found", true
		}
		return strings.Join(lines, "\n"), true
	case "/health":
		health, _ := m.runtime.Health()
		return fmt.Sprintf("%v", health), true
	case "/alerts":
		home, _ := configHome()
		alerts := observability.ReadAlerts(home, 7, "")
		if len(args) > 0 {
			if days, err := strconv.Atoi(args[0]); err == nil {
				alerts = observability.ReadAlerts(home, days, "")
			}
		}
		if len(alerts) == 0 {
			return "no alerts", true
		}
		lines := []string{}
		for _, alert := range alerts {
			lines = append(lines, fmt.Sprintf("[%s] %s: %s", alert.Severity, alert.AlertType, alert.Message))
		}
		return strings.Join(lines, "\n"), true
	}
	return "", false
}

func (m *bubbleModel) settingsCommand(command string, args []string) (string, bool) {
	switch command {
	case "/settings":
		return fmt.Sprintf("model=%s base=%s max_steps=%d",
			m.runtime.ModelName(), m.runtime.Settings().LLMBaseURL, m.runtime.Settings().MaxAgentSteps), true
	case "/providers":
		lines := []string{}
		for _, provider := range m.runtime.Settings().LLMProviders {
			lines = append(lines, provider.Name+" "+provider.BaseURL)
		}
		if len(lines) == 0 {
			return "no providers configured", true
		}
		return strings.Join(lines, "\n"), true
	case "/model":
		return "active model: " + m.runtime.ModelName(), true
	case "/persona":
		return fmt.Sprintf("%v", m.runtime.Settings().Persona), true
	case "/plugin":
		return m.pluginCommand(), true
	case "/eval":
		return m.evalCommand(args), true
	case "/attach":
		return m.attachmentCommand(args), true
	case "/draft":
		return m.draftCommand(args), true
	}
	return "", false
}

func (m *bubbleModel) subagentCommand(args []string) string {
	action := "list"
	if len(args) > 0 {
		action = args[0]
	}
	if action == "cancel" && len(args) > 1 {
		status, found := m.runtime.CancelSessionSubagent(m.session.ID, args[1])
		if !found {
			return "subagent not found"
		}
		if status == "cancelled" {
			return "cancel requested"
		}
		return "subagent already " + status
	}
	if action == "send" && len(args) > 2 {
		if m.runtime.SendSessionSubagentMessage(m.session.ID, args[1], strings.Join(args[2:], " ")) {
			return "message sent"
		}
		return "subagent not found"
	}
	records := m.runtime.Subagents(m.session.ID)
	lines := []string{}
	for _, record := range records {
		lines = append(lines, fmt.Sprintf("%v [%v] %v", record["id"], record["status"], record["task"]))
	}
	if len(lines) == 0 {
		return "no subagents"
	}
	return strings.Join(lines, "\n")
}

const memoryCommandHelp = "read|write on|off | list | short | delete ID | clear | reflect [days]"

func memoryAccessCommand(session *app.Session, args []string) string {
	if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
		return "usage: /memory read|write on|off"
	}
	manager := session.Memory
	read, write := manager.CanRead(), manager.CanWrite()
	if args[0] == "read" {
		read = args[1] == "on"
	} else {
		write = args[1] == "on"
	}
	manager.SetAccess(read, write)
	return fmt.Sprintf("memory read=%t write=%t", read, write)
}

func runTUIMemoryCommand(runtime *app.Runtime, session *app.Session, args []string) string {
	manager := session.Memory
	action := "list"
	if len(args) > 0 {
		action = args[0]
	}
	switch action {
	case "read", "write":
		return memoryAccessCommand(session, args)
	case "short":
		return fmt.Sprintf("%v", manager.ShortTerm.Messages())
	case "delete":
		if len(args) != 2 {
			return "usage: /memory delete ID"
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil || id <= 0 {
			return "usage: /memory delete ID"
		}
		if err := manager.LongTerm.Delete(id); err != nil {
			return err.Error()
		}
		return "deleted"
	case "clear":
		if len(args) != 1 {
			return "usage: /memory clear"
		}
		if err := manager.LongTerm.ClearAll(); err != nil {
			return err.Error()
		}
		return "memory cleared"
	case "reflect":
		if !manager.CanRead() || !manager.CanWrite() {
			return "memory is paused"
		}
		days := 30
		if len(args) > 1 {
			value, err := strconv.Atoi(args[1])
			if len(args) != 2 || err != nil || value <= 0 {
				return "usage: /memory reflect [days]"
			}
			days = value
		}
		return fmt.Sprintf("%v", runtime.ReflectWorkspace(session.Workspace, days, 50))
	case "list":
		results, err := manager.LongTerm.ListRecent(10)
		if err != nil {
			return err.Error()
		}
		lines := []string{}
		for _, result := range results {
			lines = append(lines, fmt.Sprintf("#%v [%v] %v", result["id"], result["category"], result["content"]))
		}
		if len(lines) == 0 {
			return "no memories"
		}
		return strings.Join(lines, "\n")
	default:
		return "usage: /memory " + memoryCommandHelp
	}
}

func (m *bubbleModel) evalCommand(args []string) string {
	action := "tasks"
	if len(args) > 0 {
		action = args[0]
	}
	switch action {
	case "run":
		if len(args) < 2 {
			return "usage: /eval run SUITE"
		}
		result, err := m.runtime.Eval.RunSuite(m.sessionContext(), args[1], 1, 1)
		if err != nil {
			return err.Error()
		}
		return fmt.Sprintf("%+v", result)
	case "suites":
		return fmt.Sprintf("%v", m.runtime.Eval.ListSuites())
	default:
		tasks := m.runtime.Eval.ListTasks("", "", "")
		lines := []string{}
		for index, task := range tasks {
			if index >= 20 {
				break
			}
			lines = append(lines, fmt.Sprintf("%v %v", task["id"], task["name"]))
		}
		return strings.Join(lines, "\n")
	}
}

func (m *bubbleModel) pluginCommand() string {
	lines := []string{}
	if m.runtime.Skills != nil {
		lines = append(lines, fmt.Sprintf("skills: %d", len(m.runtime.Skills.Registry.List())))
	}
	if m.runtime.Hooks != nil {
		loaded, errors := m.runtime.Hooks.Discover(false)
		lines = append(lines, fmt.Sprintf("hooks: %d (%d errors)", len(loaded), len(errors)))
	}
	if m.runtime.MCP != nil {
		lines = append(lines, fmt.Sprintf("mcp: %d servers", len(m.runtime.MCP.ListResources(""))))
	}
	return strings.Join(lines, "\n")
}

func configHome() (string, error) { return config.HomeDir() }

func (m *bubbleModel) sessionContext() context.Context { return context.Background() }

func (m *bubbleModel) attachmentCommand(args []string) string {
	action := "list"
	if len(args) > 0 {
		action = args[0]
	}
	switch action {
	case "add":
		if len(args) < 2 {
			return "usage: /attach add PATH"
		}
		path := strings.Trim(strings.Join(args[1:], " "), `"'`)
		abs, err := filepath.Abs(path)
		if err != nil {
			return err.Error()
		}
		info, err := os.Stat(abs)
		if err != nil {
			return err.Error()
		}
		size := info.Size()
		if size > 5*1024*1024 {
			return "attachment exceeds 5MB"
		}
		mime := mime.TypeByExtension(filepath.Ext(abs))
		if mime == "" {
			mime = "application/octet-stream"
		}
		m.attachments = append(m.attachments, map[string]any{
			"path": abs, "name": filepath.Base(abs), "size": size, "mime": mime,
		})
		return fmt.Sprintf("attached %s (%d)", filepath.Base(abs), len(m.attachments))
	case "remove":
		if len(args) < 2 {
			return "usage: /attach remove INDEX"
		}
		index, _ := strconv.Atoi(args[1])
		if index < 1 || index > len(m.attachments) {
			return "attachment not found"
		}
		m.attachments = append(m.attachments[:index-1], m.attachments[index:]...)
		return "attachment removed"
	case "clear":
		m.attachments = nil
		return "attachments cleared"
	default:
		if len(m.attachments) == 0 {
			return "no attachments"
		}
		lines := []string{}
		for index, attachment := range m.attachments {
			lines = append(lines, fmt.Sprintf("%d. %v (%v bytes)", index+1, attachment["name"], attachment["size"]))
		}
		return strings.Join(lines, "\n")
	}
}

func (m *bubbleModel) draftCommand(args []string) string {
	action := "show"
	if len(args) > 0 {
		action = args[0]
	}
	switch action {
	case "load":
		if len(args) < 2 {
			return "usage: /draft load PATH"
		}
		path := strings.Trim(strings.Join(args[1:], " "), `"'`)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err.Error()
		}
		m.draft = string(raw)
		return fmt.Sprintf("draft loaded (%d chars)", len([]rune(m.draft)))
	case "clear":
		m.draft = ""
		return "draft cleared"
	case "send":
		if strings.TrimSpace(m.draft) == "" {
			return "draft is empty"
		}
		m.input = m.draft
		m.draft = ""
		return "draft moved to input; press Enter to send"
	default:
		if m.draft == "" {
			return "draft is empty"
		}
		return m.draft
	}
}
