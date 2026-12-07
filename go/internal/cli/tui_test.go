package cli

import (
	"strings"
	"testing"

	"agentnexus/internal/app"
)

func TestDisplayWidthHelpers(t *testing.T) {
	if displayWidth("中文ab") != 6 {
		t.Fatalf("width: %d", displayWidth("中文ab"))
	}
	head, rest := splitWidth("中文ab", 4)
	if head != "中文" || rest != "ab" {
		t.Fatalf("split: %q %q", head, rest)
	}
}

func TestBubbleViewRenders(t *testing.T) {
	model := &bubbleModel{
		session: &app.Session{ID: "session_test"},
		lines:   []bubbleLine{{role: "assistant", content: "hello"}},
		width:   80, height: 24, status: "ready",
	}
	view := model.View()
	if !strings.Contains(view, "AgentNexus") || !strings.Contains(view, "hello") {
		t.Fatalf("view: %q", view)
	}
}
