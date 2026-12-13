package cli

import (
	"context"
	"strings"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func TestHistoryCommandsRejectActiveTurn(t *testing.T) {
	setHome(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	r, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	session, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	model := &bubbleModel{session: session, lines: []bubbleLine{{role: "user", content: "prior"}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := false
	session.RunTurn(ctx, "stop", "id", "", nil, func(kind string, payload map[string]any) {
		if kind != "run_started" {
			return
		}
		started = true
		cancel()
		for _, cmd := range []string{"/undo", "/redo", "/reset"} {
			if got, ok := model.handleExtendedSlash([]string{cmd}); !ok || got != app.ErrSessionRunning.Error() {
				t.Errorf("%s during run: %s", cmd, got)
			}
		}
	})
	if !started || len(model.lines) != 1 {
		t.Fatalf("started=%v display=%v", started, model.lines)
	}
	if got, ok := model.handleExtendedSlash([]string{"/reset"}); !ok || got != "session history reset" || len(model.lines) != 0 {
		t.Fatalf("idle reset: %s, display=%v", got, model.lines)
	}
}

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
