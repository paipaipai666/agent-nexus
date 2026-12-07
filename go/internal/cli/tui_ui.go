package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

var (
	uiAccent   = lipgloss.AdaptiveColor{Light: "#0F766E", Dark: "#7DD3C7"}
	uiText     = lipgloss.AdaptiveColor{Light: "#1F2937", Dark: "#E6E7EB"}
	uiDim      = lipgloss.AdaptiveColor{Light: "#4B5563", Dark: "#9A9AA5"}
	uiFaint    = lipgloss.AdaptiveColor{Light: "#9CA3AF", Dark: "#5F606B"}
	uiTool     = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#F0B86E"}
	uiSuccess  = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#7FD88F"}
	uiWarning  = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#F5A742"}
	uiError    = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#E06C75"}
	uiUserText = lipgloss.AdaptiveColor{Light: "#111827", Dark: "#F1F2F4"}
)

var (
	uiBrandStyle    = lipgloss.NewStyle().Bold(true).Foreground(uiAccent)
	uiAccentStyle   = lipgloss.NewStyle().Foreground(uiAccent)
	uiTextStyle     = lipgloss.NewStyle().Foreground(uiText)
	uiUserTextStyle = lipgloss.NewStyle().Foreground(uiUserText)
	uiDimStyle      = lipgloss.NewStyle().Foreground(uiDim)
	uiFaintStyle    = lipgloss.NewStyle().Foreground(uiFaint)
	uiToolStyle     = lipgloss.NewStyle().Foreground(uiTool).Bold(true)
	uiSuccessStyle  = lipgloss.NewStyle().Foreground(uiSuccess)
	uiWarningStyle  = lipgloss.NewStyle().Foreground(uiWarning).Bold(true)
	uiErrorStyle    = lipgloss.NewStyle().Foreground(uiError)
	uiThinkingStyle = lipgloss.NewStyle().Foreground(uiDim).Italic(true)
	uiSectionStyle  = lipgloss.NewStyle().Foreground(uiFaint).Bold(true)
	uiModalStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(uiWarning).Padding(1, 2)
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type commandEntry struct {
	name string
	desc string
}

var commandCatalog = []commandEntry{
	{"/help", "toggle command reference"},
	{"/status", "session, model, token and step status"},
	{"/clear", "clear display and conversation context"},
	{"/session", "show session id and workspace"},
	{"/plan", "on | off"},
	{"/effort", "none | low | medium | high"},
	{"/think", "thinking effort alias"},
	{"/stop", "cancel the running task"},
	{"/todo", "show todo list"},
	{"/subagents", "list | cancel ID | send ID TEXT"},
	{"/timeline", "recent session events"},
	{"/context", "RUN_ID STEP_ID"},
	{"/recover", "status | retry | save"},
	{"/undo", "undo the last checkpoint"},
	{"/redo", "redo the next checkpoint"},
	{"/reset", "clear history and context"},
	{"/compact", "compact session memory"},
	{"/new", "create a new session"},
	{"/sessions", "recent sessions in this workspace"},
	{"/resume", "restore a session by id"},
	{"/skills", "list discovered skills"},
	{"/skill", "select a skill by id"},
	{"/memory", "list | search | short | delete | clear | reflect"},
	{"/kb", "list | search | ingest"},
	{"/wiki", "list | stats | query | lint | reviews | text"},
	{"/stats", "trace statistics"},
	{"/logs", "recent trace spans"},
	{"/trace", "show one trace by id"},
	{"/health", "subsystem health"},
	{"/alerts", "recent alerts"},
	{"/audit", "recent tool audit entries"},
	{"/settings", "configuration summary"},
	{"/model", "active model"},
	{"/providers", "configured LLM providers"},
	{"/persona", "persona configuration"},
	{"/plugin", "skills, hooks and MCP discovery"},
	{"/eval", "tasks | suites | run SUITE"},
	{"/attach", "list | add | remove | clear"},
	{"/draft", "show | load | clear | send"},
	{"/quit", "exit"},
}

func (m *bubbleModel) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	if width < 40 {
		width = 40
	}
	height := m.height
	if height <= 0 {
		height = 24
	}
	if height < 10 {
		height = 10
	}
	if m.confirm != nil {
		return fitHeight(m.renderConfirm(width, height), height)
	}
	mainWidth := width
	sidebar := ""
	if width >= 110 {
		sidebarWidth := 30
		mainWidth = width - sidebarWidth - 2
		sidebar = fitHeight(m.renderSidebar(sidebarWidth), height)
	}
	header := m.renderHeader(mainWidth)
	composer := m.renderComposer(mainWidth)
	footer := m.renderFooter(mainWidth)
	bodyHeight := m.bodyHeight(mainWidth)
	body := m.renderBody(mainWidth, bodyHeight)
	main := lipgloss.JoinVertical(lipgloss.Left, header, "", body, composer, footer)
	if sidebar != "" {
		main = lipgloss.JoinHorizontal(lipgloss.Top, main, "  ", sidebar)
	}
	return fitHeight(main, height)
}

func (m *bubbleModel) renderHeader(width int) string {
	brand := uiBrandStyle.Render("AgentNexus")
	parts := []string{brand}
	model := ""
	if m.runtime != nil {
		model = m.runtime.ModelName()
	}
	if model == "" && m.session != nil && m.session.Agent != nil && m.session.Agent.Client != nil {
		model = m.session.Agent.Client.Model
	}
	if model != "" && width >= 48 {
		parts = append(parts, uiDimStyle.Render(truncateDisplay(model, 28)))
	}
	if m.session != nil && m.session.Workspace != "" && width >= 100 {
		parts = append(parts, uiFaintStyle.Render(compactPath(shortPath(m.session.Workspace), 20)))
	}
	left := strings.Join(parts, uiFaintStyle.Render("  ·  "))
	rightParts := []string{}
	if m.session != nil && m.session.PlanModeEnabled() {
		rightParts = append(rightParts, uiWarningStyle.Render("PLAN"))
	}
	effort := ""
	if m.session != nil {
		effort = effortLabel(m.session)
	}
	if effort != "" && effort != "default" && width >= 60 {
		rightParts = append(rightParts, uiDimStyle.Render("effort "+effort))
	}
	if width >= 72 {
		_, capacity, percent := m.contextStats()
		rightParts = append(rightParts, contextStyle(percent).Render(fmt.Sprintf("%.0f%% of %s", percent, formatTokens(capacity))))
	}
	right := strings.Join(rightParts, uiFaintStyle.Render("  ·  "))
	return joinLeftRight(left, right, width)
}

func (m *bubbleModel) renderFooter(width int) string {
	activity, style := m.activity()
	left := style.Render(activity)
	right := "/help commands  ·  PgUp scroll  ·  Ctrl+C quit"
	if m.busy {
		right = "Ctrl+C cancel  ·  PgUp scroll"
	}
	if m.help {
		right = "Esc close  ·  PgUp/PgDn scroll"
	}
	if m.scroll > 0 && !m.help {
		right = "↑ scrolled  ·  PgDn bottom  ·  Ctrl+C quit"
	}
	if width < 60 {
		right = "/help  ·  PgUp  ·  Ctrl+C"
	}
	return joinLeftRight(left, uiFaintStyle.Render(truncateDisplay(right, maxInt(10, width-displayWidth(activity)-2))), width)
}

func (m *bubbleModel) activity() (string, lipgloss.Style) {
	if m.busy {
		frame := spinnerFrames[m.spinnerFrame%len(spinnerFrames)]
		elapsed := time.Since(m.startedAt).Seconds()
		if m.startedAt.IsZero() {
			elapsed = 0
		}
		return fmt.Sprintf("%s Thinking  %.1fs", frame, elapsed), uiAccentStyle
	}
	if m.status != "" && m.status != "ready" && m.status != "thinking" {
		lowered := strings.ToLower(m.status)
		if strings.Contains(lowered, "error") || strings.Contains(lowered, "failed") || strings.Contains(lowered, "denied") {
			return "✗ " + m.status, uiErrorStyle
		}
		return "● " + m.status, uiWarningStyle
	}
	return "● Ready", uiSuccessStyle
}

func (m *bubbleModel) renderComposer(width int) string {
	lines := []string{}
	if suggestions := m.commandSuggestions(width); len(suggestions) > 0 {
		lines = append(lines, suggestions...)
	}
	if len(m.attachments) > 0 {
		lines = append(lines, uiAccentStyle.Render("┃ ")+uiFaintStyle.Render(fmt.Sprintf("%d attachment(s)", len(m.attachments))))
	}
	contentWidth := maxInt(8, width-5)
	value := m.input
	placeholder := false
	if value == "" {
		placeholder = true
		value = "Ask anything. Type / for commands."
	}
	if displayWidth(value) > contentWidth {
		value = tailDisplay(value, contentWidth)
	}
	text := uiTextStyle.Render(value)
	if placeholder {
		text = uiFaintStyle.Render(value)
	}
	cursor := ""
	if !m.busy {
		cursor = uiAccentStyle.Render("█")
	}
	lines = append(lines, uiAccentStyle.Render("┃")+" "+uiAccentStyle.Render("❯")+" "+text+cursor)
	hints := "/ commands  ·  Ctrl+P plan  ·  Ctrl+E effort  ·  Enter send"
	if m.busy {
		hints = "Ctrl+C cancel  ·  wait for this turn"
	}
	lines = append(lines, uiFaintStyle.Render("╹ ")+uiFaintStyle.Render(truncateDisplay(hints, maxInt(8, width-3))))
	return strings.Join(lines, "\n")
}

func (m *bubbleModel) commandSuggestions(width int) []string {
	value := strings.TrimSpace(m.input)
	if !strings.HasPrefix(value, "/") || strings.Contains(value, " ") {
		return nil
	}
	matches := []commandEntry{}
	for _, entry := range commandCatalog {
		if strings.HasPrefix(entry.name, value) {
			matches = append(matches, entry)
		}
	}
	if len(matches) > 6 {
		matches = matches[:6]
	}
	lines := []string{}
	for _, entry := range matches {
		nameWidth := 20
		line := "  " + uiAccentStyle.Render(fmt.Sprintf("%-*s", nameWidth, entry.name)) + uiDimStyle.Render(truncateDisplay(entry.desc, maxInt(8, width-nameWidth-3)))
		lines = append(lines, line)
	}
	return lines
}

func (m *bubbleModel) bodyContent(width int) []string {
	lines := []string{}
	source := m.lines
	if !m.help && m.busy && m.stream.Len() == 0 {
		lastRole := ""
		if len(source) > 0 {
			lastRole = source[len(source)-1].role
		}
		if lastRole != lineTool && lastRole != lineAssistant {
			source = append(append([]bubbleLine{}, source...), bubbleLine{role: lineAssistant, content: ""})
		}
	}
	if m.help {
		return m.helpLines(width)
	}
	if len(source) == 0 {
		return m.welcomeLines()
	}
	for index, line := range source {
		if line.role == lineUser && len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, "")
		}
		rendered := m.renderLine(line, width)
		lines = append(lines, strings.Split(rendered, "\n")...)
		if line.role == lineAssistant && index+1 < len(source) && source[index+1].role != lineResult && source[index+1].role != lineTool {
			lines = append(lines, "")
		}
	}
	return lines
}

func (m *bubbleModel) renderBody(width, height int) string {
	lines := m.bodyContent(width)
	scroll := m.scroll
	maxScroll := len(lines) - height
	if maxScroll < 0 {
		maxScroll = 0
	}
	if scroll > maxScroll {
		scroll = maxScroll
	}
	if scroll < 0 {
		scroll = 0
	}
	start := len(lines) - height - scroll
	if start < 0 {
		start = 0
	}
	end := start + height
	if end > len(lines) {
		end = len(lines)
	}
	visible := append([]string{}, lines[start:end]...)
	for len(visible) < height {
		visible = append(visible, "")
	}
	return strings.Join(visible, "\n")
}

func (m *bubbleModel) bodyHeight(mainWidth int) int {
	header := m.renderHeader(mainWidth)
	composer := m.renderComposer(mainWidth)
	footer := m.renderFooter(mainWidth)
	height := m.height
	if height <= 0 {
		height = 24
	}
	bodyHeight := height - lipgloss.Height(header) - lipgloss.Height(composer) - lipgloss.Height(footer) - 1
	if bodyHeight < 2 {
		bodyHeight = 2
	}
	return bodyHeight
}

func (m *bubbleModel) maxScroll() int {
	width := m.width
	if width <= 0 {
		width = 80
	}
	if width < 40 {
		width = 40
	}
	mainWidth := width
	if width >= 110 {
		mainWidth = width - 32
	}
	height := m.bodyHeight(mainWidth)
	lines := len(m.bodyContent(mainWidth))
	maxScroll := lines - height
	if maxScroll < 0 {
		return 0
	}
	return maxScroll
}

func (m *bubbleModel) renderLine(line bubbleLine, width int) string {
	switch line.role {
	case lineUser:
		return renderBlock("┃ ", uiAccentStyle, line.content, width, uiUserTextStyle)
	case lineAssistant:
		return renderAssistant(line.content, width)
	case lineTool:
		glyph := "●"
		style := uiWarningStyle
		if line.status == "ok" {
			glyph = "✓"
			style = uiSuccessStyle
		} else if line.status == "error" {
			glyph = "✗"
			style = uiErrorStyle
		}
		title := truncateDisplay(line.title, maxInt(8, width-8))
		text := style.Render(glyph) + " " + uiToolStyle.Render(title)
		if line.content != "" {
			text += "  " + uiFaintStyle.Render(line.content)
		}
		return text
	case lineResult:
		style := uiDimStyle
		if line.status == "error" {
			style = uiErrorStyle
		}
		return renderBlock("  └ ", uiFaintStyle, line.content, width, style)
	case lineThinking:
		return renderBlock("  ⋯ ", uiFaintStyle, line.content, width, uiThinkingStyle)
	case lineError:
		return renderBlock("  ✗ ", uiErrorStyle, line.content, width, uiErrorStyle)
	default:
		return renderBlock("  · ", uiFaintStyle, line.content, width, uiDimStyle)
	}
}

func (m *bubbleModel) welcomeLines() []string {
	return []string{
		uiTextStyle.Bold(true).Render("Ready when you are."),
		uiDimStyle.Render("A terminal agent for code, knowledge and memory."),
		"",
		uiAccentStyle.Render("❯ ") + uiTextStyle.Render("Ask a question, or type /help to see commands."),
		"",
		uiFaintStyle.Render("/ commands  ·  Ctrl+P plan  ·  Ctrl+E effort  ·  Ctrl+N new session"),
	}
}

func (m *bubbleModel) helpLines(width int) []string {
	lines := []string{
		uiBrandStyle.Render("Command reference"),
		uiFaintStyle.Render("Type a command at the prompt, or press PgUp/PgDn to scroll."),
		"",
	}
	width = maxInt(20, width)
	for _, entry := range commandCatalog {
		if width < 58 {
			lines = append(lines, "  "+uiAccentStyle.Render(entry.name))
			continue
		}
		lines = append(lines, "  "+uiAccentStyle.Render(fmt.Sprintf("%-20s", entry.name))+uiDimStyle.Render(entry.desc))
	}
	lines = append(lines, "", uiSectionStyle.Render("KEYS"))
	keys := [][2]string{
		{"Enter", "send message"}, {"Ctrl+C", "cancel run or quit"}, {"PgUp / PgDn", "scroll transcript"},
		{"Home / End", "jump to top or bottom"}, {"Ctrl+N", "new session"}, {"Ctrl+P", "toggle plan mode"},
		{"Ctrl+E", "cycle thinking effort"}, {"Ctrl+L", "clear display"}, {"Esc", "close help or deny dialog"},
	}
	for _, item := range keys {
		if width < 58 {
			lines = append(lines, "  "+uiTextStyle.Render(item[0]))
			continue
		}
		lines = append(lines, "  "+uiTextStyle.Render(fmt.Sprintf("%-20s", item[0]))+uiDimStyle.Render(item[1]))
	}
	return lines
}

func (m *bubbleModel) renderSidebar(width int) string {
	lines := []string{""}
	add := func(style lipgloss.Style, text string) {
		lines = append(lines, style.Render(truncateDisplay(text, width)))
	}
	section := func(name string) {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, uiSectionStyle.Render(strings.ToUpper(name)))
	}
	section("Session")
	sessionID := ""
	if m.session != nil {
		sessionID = m.session.ID
	}
	add(uiTextStyle, compactID(sessionID))
	if m.session != nil && m.session.Workspace != "" {
		add(uiDimStyle, compactPath(shortPath(m.session.Workspace), width))
	}
	section("Model")
	model := ""
	if m.runtime != nil {
		model = m.runtime.ModelName()
	}
	if model == "" && m.session != nil && m.session.Agent != nil && m.session.Agent.Client != nil {
		model = m.session.Agent.Client.Model
	}
	if model == "" {
		model = "not configured"
	}
	add(uiTextStyle, model)
	effort := ""
	if m.session != nil {
		effort = effortLabel(m.session)
	}
	if effort != "" {
		add(uiDimStyle, "effort "+effort)
	}
	section("Context")
	tokens, capacity, percent := m.contextStats()
	add(uiDimStyle, fmt.Sprintf("%s / %s  %.0f%%", formatTokens(tokens), formatTokens(capacity), percent))
	lines = append(lines, renderMeter(percent, 12))
	section("Activity")
	status := "Ready"
	if m.busy {
		status = "Thinking"
	} else if m.status != "" && m.status != "ready" {
		status = m.status
	}
	add(uiTextStyle, status)
	if m.session != nil && m.session.Todo != nil && len(m.session.Todo.Items) > 0 {
		done := 0
		current := ""
		for _, item := range m.session.Todo.Items {
			if item.Status == "done" {
				done++
			}
			if current == "" && item.Status == "in_progress" {
				current = item.Description
			}
		}
		add(uiDimStyle, fmt.Sprintf("todo %d/%d", done, len(m.session.Todo.Items)))
		if current != "" {
			add(uiFaintStyle, current)
		}
	}
	if m.runtime != nil && m.session != nil {
		running := 0
		records := m.runtime.Subagents(m.session.ID)
		for _, record := range records {
			if record["status"] == "running" {
				running++
			}
		}
		if len(records) > 0 {
			add(uiDimStyle, fmt.Sprintf("subagents %d running / %d", running, len(records)))
		}
	}
	if len(m.attachments) > 0 {
		add(uiDimStyle, fmt.Sprintf("attachments %d", len(m.attachments)))
	}
	if m.session != nil && m.session.SelectedSkill != "" {
		add(uiDimStyle, "skill "+m.session.SelectedSkill)
	}
	return strings.Join(lines, "\n")
}

func (m *bubbleModel) renderConfirm(width, height int) string {
	modalWidth := minInt(width-8, 76)
	if modalWidth < 24 {
		modalWidth = 24
	}
	summary := uiTextStyle.Width(modalWidth - 4).Render(m.confirm.summary)
	content := uiWarningStyle.Render("Permission required") + "\n\n" +
		summary + "\n\n" +
		uiDimStyle.Render("[y] allow    [n] deny    [Esc] deny")
	modal := uiModalStyle.Width(modalWidth).Render(content)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, modal)
}

func (m *bubbleModel) contextStats() (int, int, float64) {
	capacity := 128000
	tokens := 0
	if m.session != nil {
		capacity = m.session.ContextMax()
		if m.session.Memory != nil {
			tokens = m.session.Memory.EstimateSTMTokens()
		}
	}
	if capacity <= 0 {
		capacity = 128000
	}
	percent := float64(tokens) * 100 / float64(capacity)
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	return tokens, capacity, percent
}

func renderBlock(prefix string, prefixStyle lipgloss.Style, text string, width int, textStyle lipgloss.Style) string {
	prefixWidth := displayWidth(prefix)
	contentWidth := width - prefixWidth
	if contentWidth < 8 {
		contentWidth = 8
	}
	rendered := textStyle.Width(contentWidth).Render(text)
	parts := strings.Split(rendered, "\n")
	for index := range parts {
		if index == 0 {
			parts[index] = prefixStyle.Render(prefix) + parts[index]
		} else {
			parts[index] = strings.Repeat(" ", prefixWidth) + parts[index]
		}
	}
	return strings.Join(parts, "\n")
}

func renderAssistant(content string, width int) string {
	if strings.TrimSpace(content) == "" {
		return renderBlock("⏺ ", uiAccentStyle, "Thinking…", width, uiThinkingStyle)
	}
	contentWidth := width - 2
	if contentWidth < 8 {
		contentWidth = 8
	}
	out := []string{}
	inCode := false
	appendLine := func(text string, style lipgloss.Style, rail string) {
		railWidth := displayWidth(rail)
		innerWidth := contentWidth - railWidth
		if innerWidth < 4 {
			innerWidth = 4
		}
		rendered := style.Width(innerWidth).Render(text)
		for _, part := range strings.Split(rendered, "\n") {
			if rail == "" {
				out = append(out, part)
			} else {
				out = append(out, uiFaintStyle.Render(rail)+part)
			}
		}
	}
	for _, raw := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			appendLine(raw, uiTextStyle, "│ ")
			continue
		}
		if trimmed == "" {
			out = append(out, "")
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			appendLine(heading, uiAccentStyle.Bold(true), "")
			continue
		}
		appendLine(raw, uiTextStyle, "")
	}
	for index := range out {
		if index == 0 {
			out[index] = uiAccentStyle.Render("⏺ ") + out[index]
		} else {
			out[index] = "  " + out[index]
		}
	}
	return strings.Join(out, "\n")
}

func toolDetail(arguments any) string {
	mapping, _ := arguments.(map[string]any)
	for _, key := range []string{"path", "command", "query", "pattern", "url", "name"} {
		if value, ok := mapping[key]; ok {
			text := strings.TrimSpace(fmt.Sprint(value))
			if text != "" {
				return truncateDisplay(text, 64)
			}
		}
	}
	return ""
}

func renderMeter(percent float64, width int) string {
	if width < 1 {
		width = 1
	}
	filled := int(percent*float64(width)/100 + 0.5)
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	return contextStyle(percent).Render(strings.Repeat("█", filled)) + uiFaintStyle.Render(strings.Repeat("░", width-filled))
}

func contextStyle(percent float64) lipgloss.Style {
	if percent >= 100 {
		return uiErrorStyle
	}
	if percent >= 80 {
		return uiWarningStyle
	}
	return uiAccentStyle
}

func formatTokens(value int) string {
	if value >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(value)/1000000)
	}
	if value >= 1000 {
		return fmt.Sprintf("%.1fk", float64(value)/1000)
	}
	return fmt.Sprintf("%d", value)
}

func shortPath(value string) string {
	if value == "" {
		return "."
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if value == home {
			return "~"
		}
		if strings.HasPrefix(value, home+string(filepath.Separator)) {
			return "~" + value[len(home):]
		}
	}
	return value
}

func compactPath(value string, width int) string {
	if displayWidth(value) <= width {
		return value
	}
	normalized := strings.ReplaceAll(value, "\\", "/")
	parts := strings.Split(normalized, "/")
	result := ""
	for index := len(parts) - 1; index >= 0; index-- {
		part := parts[index]
		if part == "" {
			continue
		}
		candidate := part
		if result != "" {
			candidate = part + "/" + result
		}
		prefix := "…/"
		if index == 0 {
			prefix = ""
		}
		if displayWidth(prefix+candidate) > width && result != "" {
			break
		}
		result = candidate
	}
	if result == "" {
		return truncateDisplay(value, width)
	}
	if displayWidth(result) < displayWidth(normalized) && displayWidth("…/"+result) <= width {
		return "…/" + result
	}
	return truncateDisplay("…/"+result, width)
}

func compactID(value string) string {
	if value == "" {
		return "no session"
	}
	if len(value) > 18 {
		return value[:13] + "…"
	}
	return value
}

func joinLeftRight(left, right string, width int) string {
	leftWidth := lipgloss.Width(left)
	rightWidth := lipgloss.Width(right)
	if rightWidth == 0 {
		return left
	}
	gap := width - leftWidth - rightWidth
	if gap < 1 {
		if leftWidth >= width {
			return left
		}
		return left + strings.Repeat(" ", width-leftWidth)
	}
	return left + strings.Repeat(" ", gap) + right
}

func fitHeight(view string, height int) string {
	lines := strings.Split(view, "\n")
	if height < 1 {
		return ""
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func truncateDisplay(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if displayWidth(text) <= width {
		return text
	}
	if width <= 1 {
		return "…"
	}
	head, _ := splitWidth(text, width-1)
	return head + "…"
}

func tailDisplay(text string, width int) string {
	if width <= 0 || displayWidth(text) <= width {
		return text
	}
	if width <= 1 {
		return "…"
	}
	runes := []rune(text)
	used := 0
	start := len(runes)
	for start > 0 {
		size := 1
		if runes[start-1] >= 0x1100 && (runes[start-1] <= 0x115f || runes[start-1] >= 0x2e80) {
			size = 2
		}
		if used+size > width-1 {
			break
		}
		used += size
		start--
	}
	return "…" + string(runes[start:])
}

func capOutput(text string, maxLines, maxChars int) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	hidden := 0
	if maxLines > 0 && len(lines) > maxLines {
		hidden = len(lines) - maxLines
		lines = lines[:maxLines]
	}
	text = strings.Join(lines, "\n")
	if maxChars > 0 && len([]rune(text)) > maxChars {
		runes := []rune(text)
		text = string(runes[:maxChars]) + "…"
	}
	if hidden > 0 {
		text += fmt.Sprintf("\n… %d lines hidden", hidden)
	}
	return text
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
