package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func interactiveTerminal() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	return true
}

type bubbleLine struct {
	role    string
	title   string
	content string
	status  string
}

type bubbleEvent struct {
	kind    string
	text    string
	payload map[string]any
}

type bubbleConfirm struct {
	summary        string
	confirmationID string
	runID          string
}

type bubbleModel struct {
	runtime      *app.Runtime
	session      *app.Session
	lines        []bubbleLine
	input        string
	busy         bool
	status       string
	confirm      *bubbleConfirm
	help         bool
	width        int
	height       int
	stream       strings.Builder
	events       chan bubbleEvent
	program      *tea.Program
	attachments  []map[string]any
	draft        string
	scroll       int
	startedAt    time.Time
	spinnerFrame int
}

const (
	lineUser      = "user"
	lineAssistant = "assistant"
	lineTool      = "tool"
	lineResult    = "result"
	lineNotice    = "notice"
	lineThinking  = "thinking"
	lineError     = "error"
)

type spinnerTickMsg struct{}

func spinnerTickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return spinnerTickMsg{} })
}

func runBubbleTUI(sessionID string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	workspace, err := os.Getwd()
	if err != nil {
		return err
	}
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		return err
	}
	defer runtime.Close()
	if runtime.MCP != nil {
		runtime.MCP.Start()
	}
	var session *app.Session
	if sessionID == "" {
		session, err = runtime.CreateSession("", "", workspace)
	} else {
		session, err = runtime.RestoreSession(sessionID, workspace)
	}
	if err != nil {
		return err
	}
	if session.Agent == nil || !session.Agent.Client.IsConfigured() {
		fmt.Println("LLM is not configured. Run `nexus init` first.")
		return nil
	}
	model := &bubbleModel{
		runtime: runtime, session: session, status: "ready",
		events: make(chan bubbleEvent, 128),
	}
	program := tea.NewProgram(model, tea.WithAltScreen())
	model.program = program
	if _, err := program.Run(); err != nil {
		return err
	}
	return nil
}

func (m *bubbleModel) Init() tea.Cmd {
	return m.waitEvents
}

func (m *bubbleModel) waitEvents() tea.Msg {
	event, ok := <-m.events
	if !ok {
		return tea.Quit()
	}
	return event
}

func (m *bubbleModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case spinnerTickMsg:
		if !m.busy {
			return m, nil
		}
		m.spinnerFrame++
		return m, spinnerTickCmd()
	case tea.KeyMsg:
		if m.confirm != nil {
			switch strings.ToLower(msg.String()) {
			case "y":
				m.runtime.ResolveConfirmation(m.confirm.confirmationID, m.confirm.runID, true)
				m.confirm = nil
				m.status = "confirmation sent"
			case "n", "esc":
				m.runtime.ResolveConfirmation(m.confirm.confirmationID, m.confirm.runID, false)
				m.confirm = nil
				m.status = "confirmation denied"
			}
			return m, nil
		}
		if m.help && msg.Type == tea.KeyEsc {
			m.help = false
			m.scroll = 0
			return m, nil
		}
		switch msg.Type {
		case tea.KeyPgUp:
			m.scroll = minInt(m.scroll+8, m.maxScroll())
			return m, nil
		case tea.KeyPgDown:
			m.scroll -= 8
			if m.scroll < 0 {
				m.scroll = 0
			}
			return m, nil
		case tea.KeyHome:
			m.scroll = m.maxScroll()
			return m, nil
		case tea.KeyEnd:
			m.scroll = 0
			return m, nil
		case tea.KeyCtrlC, tea.KeyCtrlQ:
			if m.busy {
				m.session.CancelRun()
				m.status = "cancelling"
				return m, nil
			}
			return m, tea.Quit
		case tea.KeyEnter:
			return m.submit()
		case tea.KeyBackspace:
			runes := []rune(m.input)
			if len(runes) > 0 {
				m.input = string(runes[:len(runes)-1])
			}
		case tea.KeyCtrlN:
			next, err := m.runtime.CreateSession("", "", m.session.Workspace)
			if err != nil {
				m.status = err.Error()
			} else {
				m.session = next
				m.lines = append(m.lines, bubbleLine{role: lineNotice, content: "New session " + next.ID})
			}
		case tea.KeyCtrlP:
			m.session.SetPlanMode(!m.session.PlanModeEnabled())
			m.status = fmt.Sprintf("plan mode %v", m.session.PlanModeEnabled())
		case tea.KeyCtrlE:
			levels := []string{"none", "low", "medium", "high"}
			current := ""
			if m.session.ThinkingEffort != nil {
				current = *m.session.ThinkingEffort
			}
			next := levels[0]
			for index, level := range levels {
				if level == current && index+1 < len(levels) {
					next = levels[index+1]
					break
				}
			}
			m.session.ThinkingEffort = &next
			m.session.Agent.ThinkingEffort = next
			m.status = "thinking effort " + next
		case tea.KeyCtrlL:
			m.lines = nil
		default:
			if msg.Type == tea.KeyRunes {
				m.input += string(msg.Runes)
			} else if msg.Type == tea.KeySpace {
				m.input += " "
			}
		}
	case bubbleEvent:
		m.applyEvent(msg)
		return m, m.waitEvents
	}
	return m, nil
}

func (m *bubbleModel) submit() (tea.Model, tea.Cmd) {
	question := strings.TrimSpace(m.input)
	if question == "" {
		return m, nil
	}
	if strings.HasPrefix(question, "/") {
		m.input = ""
		if command, handled := m.handleSlash(question); handled {
			if command != "" {
				m.lines = append(m.lines, bubbleLine{role: lineNotice, content: command})
			}
			return m, nil
		}
		return m, nil
	}
	if m.busy {
		m.status = "turn is still running"
		return m, nil
	}
	m.input = ""
	m.lines = append(m.lines, bubbleLine{role: "user", content: question})
	m.lines = append(m.lines, bubbleLine{role: "assistant", content: ""})
	m.busy = true
	m.status = "thinking"
	m.startedAt = time.Now()
	m.spinnerFrame = 0
	m.scroll = 0
	m.stream.Reset()
	session := m.session
	events := m.events
	go func() {
		attachments := m.attachments
		m.attachments = nil
		result := session.RunTurn(context.Background(), question, "", "", attachments, func(eventType string, payload map[string]any) {
			select {
			case events <- bubbleEvent{kind: eventType, payload: payload}:
			default:
			}
		})
		events <- bubbleEvent{kind: "turn_done", text: result.Answer, payload: map[string]any{"error": result.Error}}
	}()
	return m, spinnerTickCmd()
}

func (m *bubbleModel) handleSlash(question string) (string, bool) {
	fields := strings.Fields(question)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return "", false
	}
	switch fields[0] {
	case "/help":
		m.help = !m.help
		if m.help {
			m.scroll = m.maxScroll()
		} else {
			m.scroll = 0
		}
		return "Help toggled", true
	case "/clear":
		m.lines = nil
		m.session.Agent.ConversationContext = ""
		return "Display and conversation context cleared", true
	case "/quit", "/exit":
		go func() { time.Sleep(20 * time.Millisecond); m.program.Quit() }()
		return "", true
	case "/session":
		return fmt.Sprintf("%s workspace=%s", m.session.ID, m.session.Workspace), true
	case "/status":
		return fmt.Sprintf("plan=%v skill=%s steps=%d input=%d output=%d",
			m.session.PlanModeEnabled(), m.session.SelectedSkill, m.session.Agent.StepCount,
			m.session.Agent.TotalUsage.InputTokens, m.session.Agent.TotalUsage.OutputTokens), true
	case "/plan":
		if len(fields) > 1 {
			m.session.SetPlanMode(strings.EqualFold(fields[1], "on"))
		}
		return fmt.Sprintf("plan mode %v", m.session.PlanModeEnabled()), true
	case "/effort":
		if len(fields) > 1 {
			level := fields[1]
			switch level {
			case "none", "low", "medium", "high":
				m.session.ThinkingEffort = &level
				m.session.Agent.ThinkingEffort = level
			}
		}
		return fmt.Sprintf("thinking effort %v", m.session.ThinkingEffort), true
	case "/skills":
		entries := m.runtime.Skills.Registry.List()
		lines := []string{}
		for _, entry := range entries {
			lines = append(lines, entry.QualifiedID()+"  "+entry.DisplayName)
		}
		if len(lines) == 0 {
			return "No skills discovered", true
		}
		return strings.Join(lines, "\n"), true
	case "/skill":
		if len(fields) < 2 {
			return "usage: /skill ID", true
		}
		entry := m.runtime.Skills.Use(fields[1])
		if entry == nil {
			return "Skill not found: " + fields[1], true
		}
		m.session.Agent.SkillContext = m.runtime.Skills.Context(entry.QualifiedID())
		return "Using skill " + entry.QualifiedID(), true
	case "/new":
		next, err := m.runtime.CreateSession("", "", m.session.Workspace)
		if err != nil {
			return err.Error(), true
		}
		m.session = next
		m.attachments = nil
		m.draft = ""
		return "New session " + next.ID, true
	case "/sessions":
		sessions, _ := m.runtime.MemoryStore.FindRecentSessions(m.session.Workspace, 10, "", 0)
		lines := []string{}
		for _, item := range sessions {
			lines = append(lines, item.SessionID+"  "+item.Preview)
		}
		if len(lines) == 0 {
			return "No previous sessions found", true
		}
		return strings.Join(lines, "\n"), true
	case "/resume":
		if len(fields) < 2 {
			return "usage: /resume ID", true
		}
		belongs, _ := m.runtime.MemoryStore.SessionBelongsToWorkspace(fields[1], m.session.Workspace)
		if !belongs {
			return "Session not found in this directory: " + fields[1], true
		}
		next, err := m.runtime.RestoreSession(fields[1], m.session.Workspace)
		if err != nil {
			return err.Error(), true
		}
		m.session = next
		m.attachments = nil
		m.draft = ""
		return "Resumed session " + next.ID, true
	default:
		if output, handled := m.handleExtendedSlash(fields); handled {
			return output, true
		}
		return "Unknown command. /help for commands.", true
	}
}

func (m *bubbleModel) applyEvent(event bubbleEvent) {
	switch event.kind {
	case "token":
		content, _ := event.payload["content"].(string)
		m.stream.WriteString(content)
		m.updateLastAssistant(m.stream.String())
	case "tool_call":
		name, _ := event.payload["tool_name"].(string)
		detail := toolDetail(event.payload["arguments"])
		if risk, _ := event.payload["risk_level"].(string); risk == "high" {
			if detail != "" {
				detail += "  ·  high risk"
			} else {
				detail = "high risk"
			}
		}
		m.lines = append(m.lines, bubbleLine{role: lineTool, title: name, content: detail, status: "running"})
		m.scroll = 0
	case "tool_result":
		name, _ := event.payload["tool_name"].(string)
		result := fmt.Sprint(event.payload["result"])
		failed, _ := event.payload["error"].(bool)
		status := "ok"
		if failed {
			status = "error"
		}
		for index := len(m.lines) - 1; index >= 0; index-- {
			if m.lines[index].role == lineTool && m.lines[index].title == name && m.lines[index].status == "running" {
				m.lines[index].status = status
				break
			}
		}
		result = capOutput(result, 8, 600)
		if result != "" {
			m.lines = append(m.lines, bubbleLine{role: lineResult, content: result, status: status})
		}
		m.scroll = 0
	case "thinking", "reasoning":
		content, _ := event.payload["content"].(string)
		if strings.TrimSpace(content) != "" {
			m.lines = append(m.lines, bubbleLine{role: lineThinking, content: capOutput(content, 6, 600)})
		}
	case "confirm_request":
		summary, _ := event.payload["summary"].(string)
		confirmationID, _ := event.payload["confirmation_id"].(string)
		runID, _ := event.payload["run_id"].(string)
		m.confirm = &bubbleConfirm{summary: summary, confirmationID: confirmationID, runID: runID}
		m.status = "waiting for confirmation"
	case "answer":
		if content, ok := event.payload["content"].(string); ok && m.stream.Len() == 0 && content != "" {
			m.updateLastAssistant(content)
		}
	case "error":
		message, _ := event.payload["message"].(string)
		m.lines = append(m.lines, bubbleLine{role: lineError, content: message})
	case "turn_done":
		m.busy = false
		m.status = "ready"
		if event.text != "" && m.stream.Len() == 0 {
			m.updateLastAssistant(event.text)
		}
		if errText, _ := event.payload["error"].(string); errText != "" {
			m.lines = append(m.lines, bubbleLine{role: lineError, content: errText})
		}
		m.scroll = 0
	}
}
func (m *bubbleModel) updateLastAssistant(content string) {
	for index := len(m.lines) - 1; index >= 0; index-- {
		if m.lines[index].role == "assistant" {
			m.lines[index].content = content
			return
		}
	}
	m.lines = append(m.lines, bubbleLine{role: "assistant", content: content})
}

func effortLabel(session *app.Session) string {
	if session.ThinkingEffort == nil {
		return "default"
	}
	return *session.ThinkingEffort
}

func displayWidth(text string) int {
	width := 0
	for _, char := range text {
		if char >= 0x1100 && (char <= 0x115f || char >= 0x2e80) {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func splitWidth(text string, width int) (string, string) {
	used := 0
	index := 0
	for position, char := range text {
		charWidth := 1
		if char >= 0x1100 && (char <= 0x115f || char >= 0x2e80) {
			charWidth = 2
		}
		if used+charWidth > width {
			index = position
			break
		}
		used += charWidth
		index = position + 1
	}
	return text[:index], text[index:]
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
