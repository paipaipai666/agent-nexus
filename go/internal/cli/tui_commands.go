package cli

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"agentnexus/internal/config"
	"agentnexus/internal/observability"
	"agentnexus/internal/rag"
	"agentnexus/internal/trace"
)

func (m *bubbleModel) handleExtendedSlash(fields []string) (string, bool) {
	command := fields[0]
	args := fields[1:]
	switch command {
	case "/think":
		if len(args) > 0 {
			level := args[0]
			switch level {
			case "default":
				m.session.ThinkingEffort = nil
				m.session.Agent.ThinkingEffort = ""
			case "none", "low", "medium", "high":
				m.session.ThinkingEffort = &level
				m.session.Agent.ThinkingEffort = level
			}
		}
		return fmt.Sprintf("thinking effort %v", m.session.ThinkingEffort), true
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
		checkpoint, err := m.session.Version.Undo()
		if err != nil || checkpoint == nil {
			return "no checkpoint to undo", true
		}
		return "undone: " + fmt.Sprint(checkpoint["id"]), true
	case "/redo":
		checkpoint, err := m.session.Version.Redo()
		if err != nil || checkpoint == nil {
			return "no checkpoint to redo", true
		}
		return "redone: " + fmt.Sprint(checkpoint["id"]), true
	case "/reset":
		if err := m.session.Version.Reset(); err != nil {
			return err.Error(), true
		}
		m.session.Memory.ShortTerm.Clear()
		m.lines = nil
		return "session history reset", true
	case "/compact":
		instructions := strings.Join(args, " ")
		saved := m.session.Memory.MaybeCompact(1, instructions, false)
		return fmt.Sprintf("compacted, tokens saved: %d", saved), true
	case "/memory":
		return m.memoryCommand(args), true
	case "/kb":
		return m.kbCommand(args), true
	case "/wiki":
		return m.wikiCommand(args), true
	case "/stats":
		days := 7
		if len(args) > 0 {
			days, _ = strconv.Atoi(args[0])
		}
		stats := observability.ComputeStats(m.runtime.Config.TracesDir, days)
		return fmt.Sprintf("tasks=%v success=%.1f%% tokens=%v/%v tools=%v",
			stats["total_tasks"], floatValue(stats["task_success_rate"])*100,
			stats["total_input_tokens"], stats["total_output_tokens"], stats["tool_total_count"]), true
	case "/logs":
		spans := trace.ReadSpans(m.runtime.Config.TracesDir, 1)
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
		spans := trace.ReadSpans(m.runtime.Config.TracesDir, 0)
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
	case "/audit":
		entries := m.session.Agent.Registry.AuditLog()
		lines := []string{}
		for index := len(entries) - 1; index >= 0 && len(lines) < 20; index-- {
			entry := entries[index]
			lines = append(lines, fmt.Sprintf("%s %s %.1fms", entry.ToolName, entry.Caller, entry.DurationMS))
		}
		if len(lines) == 0 {
			return "no audit records", true
		}
		return strings.Join(lines, "\n"), true
	case "/settings":
		return fmt.Sprintf("model=%s base=%s max_steps=%d",
			m.runtime.ModelName(), m.runtime.Config.LLMBaseURL, m.runtime.Config.MaxAgentSteps), true
	case "/providers":
		lines := []string{}
		for _, provider := range m.runtime.Config.LLMProviders {
			lines = append(lines, provider.Name+" "+provider.BaseURL)
		}
		if len(lines) == 0 {
			return "no providers configured", true
		}
		return strings.Join(lines, "\n"), true
	case "/model":
		return "active model: " + m.runtime.ModelName(), true
	case "/persona":
		return fmt.Sprintf("%v", m.runtime.Config.Persona), true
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
		if m.runtime.CancelSubagent(args[1]) {
			return "cancel requested"
		}
		return "subagent not found"
	}
	if action == "send" && len(args) > 2 {
		if m.runtime.SendSubagentMessage(args[1], strings.Join(args[2:], " ")) {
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

func (m *bubbleModel) memoryCommand(args []string) string {
	action := "list"
	if len(args) > 0 {
		action = args[0]
	}
	longTerm, err := m.runtime.LongTermMemory()
	if err != nil {
		return err.Error()
	}
	switch action {
	case "search":
		results, _ := longTerm.SearchText(strings.Join(args[1:], " "), "", 10, 0.2)
		lines := []string{}
		for _, result := range results {
			lines = append(lines, fmt.Sprintf("[%v] %v", result["category"], result["content"]))
		}
		if len(lines) == 0 {
			return "no memories found"
		}
		return strings.Join(lines, "\n")
	case "short":
		return fmt.Sprintf("%v", m.session.Memory.ShortTerm.Messages())
	case "delete":
		if len(args) > 1 {
			id, _ := strconv.ParseInt(args[1], 10, 64)
			if err := longTerm.Delete(id); err != nil {
				return err.Error()
			}
			return "deleted"
		}
		return "usage: /memory delete ID"
	case "clear":
		if err := longTerm.ClearAll(); err != nil {
			return err.Error()
		}
		return "memory cleared"
	case "reflect":
		days := 30
		if len(args) > 1 {
			days, _ = strconv.Atoi(args[1])
		}
		return fmt.Sprintf("%v", m.runtime.ReflectMemory(days, 50))
	default:
		results, _ := longTerm.ListRecent(10)
		lines := []string{}
		for _, result := range results {
			lines = append(lines, fmt.Sprintf("#%v [%v] %v", result["id"], result["category"], result["content"]))
		}
		if len(lines) == 0 {
			return "no memories"
		}
		return strings.Join(lines, "\n")
	}
}

func (m *bubbleModel) kbCommand(args []string) string {
	action := "list"
	if len(args) > 0 {
		action = args[0]
	}
	namespace := m.runtime.Config.RAGDefaultNamespace
	switch action {
	case "search":
		results, err := m.runtime.RAG.Search(namespace, strings.Join(args[1:], " "), 5, ragFilters(), "section")
		if err != nil {
			return err.Error()
		}
		lines := []string{}
		for _, result := range results {
			lines = append(lines, fmt.Sprintf("%s %.2f", result.Citation, result.Score))
		}
		if len(lines) == 0 {
			return "no relevant knowledge"
		}
		return strings.Join(lines, "\n")
	case "ingest":
		if len(args) < 2 {
			return "usage: /kb ingest PATH"
		}
		document, chunks, err := m.runtime.RAG.IngestFile(namespace, args[1])
		if err != nil {
			return err.Error()
		}
		chunkIDs := make([]string, 0, len(chunks))
		for _, chunk := range chunks {
			chunkIDs = append(chunkIDs, chunk.ChunkID)
		}
		m.runtime.Wiki.OnRAGIngest(chunkIDs)
		return fmt.Sprintf("ingested %s (%d chunks)", document.SourceURI, len(chunks))
	default:
		kb, err := m.runtime.RAG.Catalog.GetKnowledgeBase(namespace)
		if err != nil || kb == nil {
			return "knowledge base is empty"
		}
		count, _ := m.runtime.RAG.Catalog.ChunkCount(kb.KBID)
		return fmt.Sprintf("knowledge base %s: %d chunks", namespace, count)
	}
}

func (m *bubbleModel) wikiCommand(args []string) string {
	action := "list"
	if len(args) > 0 {
		action = args[0]
	}
	namespace := m.runtime.Config.RAGDefaultNamespace
	switch action {
	case "stats":
		stats, _ := m.runtime.Wiki.Stats(namespace)
		return fmt.Sprintf("%v", stats)
	case "query":
		result, err := m.runtime.Wiki.Query(strings.Join(args[1:], " "), namespace, false)
		if err != nil {
			return err.Error()
		}
		return result.Answer
	case "lint":
		results, err := m.runtime.Wiki.Lint(namespace, false)
		if err != nil {
			return err.Error()
		}
		return fmt.Sprintf("%v", results)
	case "reviews":
		items, _ := m.runtime.Wiki.Store.ListReviewItems("pending", 20)
		return fmt.Sprintf("%v", items)
	case "text":
		page, err := m.runtime.Wiki.Ingest(strings.Join(args[1:], " "), "tui://text", namespace, "concept")
		if err != nil {
			return err.Error()
		}
		return "wiki page " + page.PageID
	default:
		pages, _ := m.runtime.Wiki.Store.ListPages(namespace, 20)
		lines := []string{}
		for _, page := range pages {
			lines = append(lines, page.PageID+" ["+page.Confidence+"] "+page.Title)
		}
		if len(lines) == 0 {
			return "no wiki pages"
		}
		return strings.Join(lines, "\n")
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

func ragFilters() rag.MetadataFilters { return rag.MetadataFilters{} }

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
