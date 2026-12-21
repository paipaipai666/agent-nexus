package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/config"
)

func TestApplyConfigRejectsWhileTurnRunning(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Header().Set("Content-Type", "text/event-stream")
		portSSEContent(w, "done")
	}))
	defer server.Close()
	runtime := portAppRuntime(t, server.URL, "reload-model")
	defer runtime.Close()
	session, err := runtime.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	before := runtime.Settings()
	done := make(chan struct{})
	go func() {
		defer close(done)
		session.RunTurn(context.Background(), "hi", "", "", nil, nil)
	}()
	for !session.IsRunning() {
		time.Sleep(time.Millisecond)
	}
	replacement := *before
	replacement.MaxAgentSteps = 7
	if err := runtime.ApplyConfig(&replacement); !errors.Is(err, ErrSessionRunning) {
		t.Fatalf("ApplyConfig during a turn: %v", err)
	}
	if runtime.Settings() != before {
		t.Fatal("config was swapped while a turn was running")
	}
	close(release)
	<-done
	if err := runtime.ApplyConfig(&replacement); err != nil {
		t.Fatalf("ApplyConfig after the turn finished: %v", err)
	}
	if got := runtime.Settings().MaxAgentSteps; got != 7 {
		t.Fatalf("max agent steps %d, want 7", got)
	}
	if session.Agent.Config.MaxAgentSteps != 7 {
		t.Fatalf("session agent keeps stale config: %d", session.Agent.Config.MaxAgentSteps)
	}
}

func TestApplyConfigRebuildsSessionClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		portSSEContent(w, "done")
	}))
	defer server.Close()
	runtime := portAppRuntime(t, server.URL, "rebuild-model")
	defer runtime.Close()
	session, err := runtime.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	original := session.Agent.Client
	home := t.TempDir()
	replacement, err := config.FromMap(map[string]any{
		"llm_model_id": "rebuild-model-2", "llm_base_url": server.URL + "/v1", "llm_api_key": "key",
		"model_tool_calling": true,
	}, home)
	if err != nil {
		t.Fatalf("replacement config: %v", err)
	}
	if err := replacement.Finalize(home); err != nil {
		t.Fatalf("finalize replacement: %v", err)
	}
	replacement.TavilyAPIKey = t.Name()
	if err := runtime.ApplyConfig(replacement); err != nil {
		t.Fatalf("apply config: %v", err)
	}
	if session.Agent.Client == original {
		t.Fatal("session client was not rebuilt")
	}
	if session.Agent.Client.Model != "rebuild-model-2" {
		t.Fatalf("client model %q", session.Agent.Client.Model)
	}
	if session.Toolkit.Config != replacement || !strings.Contains(session.Agent.Registry.AvailableDescription("react_agent"), "web_search") {
		t.Fatal("existing session did not enable configured tools")
	}
	if err := runtime.ApplyConfig(&config.Config{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(session.Agent.Registry.AvailableDescription("react_agent"), "web_search") {
		t.Fatal("removed credential still advertised")
	}
	if session.Agent.Config != runtime.Settings() {
		t.Fatal("session agent does not observe the new config")
	}
}
