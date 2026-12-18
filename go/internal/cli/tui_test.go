package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func TestSubagentCommandsStayWithinSession(t *testing.T) {
	setHome(t)
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.LLMBaseURL, cfg.LLMModelID, cfg.LLMAPIKey = server.URL, "child-test", "test"
	cfg.SubagentCollaborationEnabled = true
	r, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	owner, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.CreateSession("", "", owner.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := owner.Agent.Registry.Invoke("subagent_run", map[string]any{"task": "wait", "subagent_id": "child"}, "react_agent")
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("subagent stopped before provider call: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not receive request")
	}
	model := bubbleModel{runtime: r, session: other}
	for _, command := range []string{"/subagents send child hello", "/subagents cancel child"} {
		if out, _ := model.handleSlash(command); out != "subagent not found" {
			t.Errorf("%s: %q", command, out)
		}
	}
	model.session = owner
	if out, _ := model.handleSlash("/subagents cancel child"); out != "cancel requested" {
		t.Errorf("owner cancel: %q", out)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("subagent did not exit")
	}
}

func TestPlanAndEffortCommandsValidateBeforeChangingState(t *testing.T) {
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
	s, err := r.CreateSessionWithPlanMode("", "", t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	model := bubbleModel{runtime: r, session: s}
	for _, cmd := range []string{"/plan typo", "/plan off extra"} {
		if out, ok := model.handleSlash(cmd); !ok || !strings.Contains(out, "usage:") || !s.PlanModeEnabled() {
			t.Errorf("%s changed plan mode or did not report usage: %q", cmd, out)
		}
	}
	for _, cmd := range []string{"/think high", "/effort", "/effort invalid", "/think low extra"} {
		out, _ := model.handleSlash(cmd)
		if s.ThinkingEffort == nil || *s.ThinkingEffort != "high" || s.Agent.ThinkingEffort != "high" || !strings.Contains(out, "high") || strings.Contains(out, "0x") {
			t.Errorf("%s returned %q, effort %q", cmd, out, s.Agent.ThinkingEffort)
		}
	}
	if out, _ := model.handleSlash("/effort default"); !strings.Contains(out, "default") || s.ThinkingEffort != nil || s.Agent.ThinkingEffort != "" {
		t.Errorf("failed to restore default effort: %q", out)
	}
}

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
