package cli

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"testing"

	"agentnexus/internal/app"
)

func TestTUIPreviewLayout(t *testing.T) {
	model := &bubbleModel{
		session: &app.Session{ID: "session_8f3a2c1d9e", Workspace: "D:/code/AgentNexus/.orca/worktrees/AgentNexus/pelican"},
		lines: []bubbleLine{
			{role: lineUser, content: "Add a --json flag to the export command and keep the text output as the default."},
			{role: lineAssistant, content: "I'll add the flag to cmd/export.go, wire it through the renderer, and run the package tests."},
			{role: lineTool, title: "file_read", content: "cmd/export.go", status: "ok"},
			{role: lineResult, content: "cmd/export.go (46 lines)", status: "ok"},
			{role: lineTool, title: "file_write", content: "cmd/export.go", status: "ok"},
			{role: lineResult, content: "updated cmd/export.go\n+12 −3", status: "ok"},
			{role: lineAssistant, content: "Done. The flag defaults to false and falls back to text output."},
		},
		width: 120, height: 30, status: "ready",
	}
	view := model.View()
	t.Logf("\n%s", view)
	if strings.Count(view, "\n")+1 != 30 {
		t.Fatalf("height = %d", strings.Count(view, "\n")+1)
	}
	for _, needle := range []string{"AgentNexus", "Add a --json", "file_read", "Done.", "Ready"} {
		if !strings.Contains(view, needle) {
			t.Fatalf("missing %q", needle)
		}
	}
}

func TestTUINarrowLayout(t *testing.T) {
	model := &bubbleModel{
		session: &app.Session{ID: "session_narrow"},
		lines:   []bubbleLine{{role: lineUser, content: "hello"}},
		width:   80, height: 24, status: "ready",
	}
	view := model.View()
	t.Logf("\n%s", view)
	if strings.Count(view, "\n")+1 != 24 {
		t.Fatalf("height = %d", strings.Count(view, "\n")+1)
	}
}

func TestTUIHelpAndConfirmLayout(t *testing.T) {
	model := &bubbleModel{session: &app.Session{ID: "session_help"}, width: 100, height: 30, status: "ready"}
	model.help = true
	model.scroll = 1 << 30
	help := model.View()
	for _, needle := range []string{"Command reference", "/help", "Esc close"} {
		if !strings.Contains(help, needle) {
			t.Fatalf("help missing %q", needle)
		}
	}
	model.help = false
	model.confirm = &bubbleConfirm{summary: "Write cmd/export.go", confirmationID: "c1", runID: "r1"}
	confirm := model.View()
	if !strings.Contains(confirm, "Permission required") || !strings.Contains(confirm, "[y] allow") {
		t.Fatalf("confirm = %q", confirm)
	}
	if strings.Count(confirm, "\n")+1 != 30 {
		t.Fatalf("confirm height = %d", strings.Count(confirm, "\n")+1)
	}
}

func TestTUICommandSuggestionsAndScroll(t *testing.T) {
	model := &bubbleModel{session: &app.Session{ID: "s"}, width: 80, height: 24, status: "ready", input: "/me"}
	if suggestions := model.commandSuggestions(60); len(suggestions) < 1 || !strings.Contains(strings.Join(suggestions, "\n"), "/memory") {
		t.Fatalf("suggestions = %v", suggestions)
	}
	for index := 0; index < 30; index++ {
		model.lines = append(model.lines, bubbleLine{role: lineAssistant, content: fmt.Sprintf("line %d", index)})
	}
	model.scroll = 10
	body := model.renderBody(50, 5)
	if !strings.Contains(body, "line 22") || strings.Contains(body, "line 29") {
		t.Fatalf("scroll body = %q", body)
	}
	model.scroll = 0
	bottom := model.renderBody(50, 5)
	if !strings.Contains(bottom, "line 29") {
		t.Fatalf("bottom body = %q", bottom)
	}
}

func TestTUIWelcomeLayout(t *testing.T) {
	model := &bubbleModel{session: &app.Session{ID: "session_new"}, width: 100, height: 26, status: "ready"}
	view := model.View()
	t.Logf("\n%s", view)
	for _, needle := range []string{"AgentNexus", "Ask a question", "/ commands", "Ready"} {
		if !strings.Contains(view, needle) {
			t.Fatalf("welcome missing %q", needle)
		}
	}
}

func TestTUIHelpToggleAndScrollKeys(t *testing.T) {
	model := &bubbleModel{session: &app.Session{ID: "scroll"}, width: 80, height: 16, status: "ready"}
	for index := 0; index < 40; index++ {
		model.lines = append(model.lines, bubbleLine{role: lineAssistant, content: fmt.Sprintf("row %d", index)})
	}
	model.input = "/help"
	model.submit()
	if !model.help || model.scroll == 0 {
		t.Fatalf("help=%v scroll=%d", model.help, model.scroll)
	}
	model.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if model.scroll >= model.maxScroll() {
		t.Fatalf("PgDown did not move help: scroll=%d max=%d", model.scroll, model.maxScroll())
	}
	model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if model.help || model.scroll != 0 {
		t.Fatalf("escape help=%v scroll=%d", model.help, model.scroll)
	}
}

func TestTUIAssistantMarkdownCodeBlock(t *testing.T) {
	model := &bubbleModel{
		session: &app.Session{ID: "markdown"},
		lines:   []bubbleLine{{role: lineAssistant, content: "Intro\n```go\nfunc main() {}\n```\nAfter"}},
		width:   80, height: 20, status: "ready",
	}
	view := model.View()
	if strings.Contains(view, "```") {
		t.Fatalf("fence leaked into view: %q", view)
	}
	for _, needle := range []string{"Intro", "func main()", "After"} {
		if !strings.Contains(view, needle) {
			t.Fatalf("missing %q", needle)
		}
	}
}
