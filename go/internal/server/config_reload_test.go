package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func blockingLLM(t *testing.T) (*httptest.Server, chan struct{}) {
	t.Helper()
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Header().Set("Content-Type", "text/event-stream")
		delta, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
			"index": 0, "delta": map[string]any{"role": "assistant", "content": "done"},
		}}})
		finish, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
			"index": 0, "delta": map[string]any{}, "finish_reason": "stop",
		}}})
		_, _ = w.Write([]byte("data: " + string(delta) + "\n\ndata: " + string(finish) + "\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(server.Close)
	return server, release
}

func TestConfigUpdateReturnsConflictWhileTurnRunning(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	llmServer, release := blockingLLM(t)
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": "conflict-model", "llm_base_url": llmServer.URL + "/v1", "llm_api_key": "key",
		"model_tool_calling": true,
	}, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	session, err := runtime.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	httpServer := httptest.NewServer(New(runtime, "127.0.0.1", 0, "").Handler())
	defer httpServer.Close()

	configPath, err := config.ConfigPath()
	if err != nil {
		t.Fatalf("config path: %v", err)
	}
	before, _ := os.ReadFile(configPath)

	done := make(chan struct{})
	go func() {
		defer close(done)
		session.RunTurn(context.Background(), "hi", "", "", nil, nil)
	}()
	for !session.IsRunning() {
		time.Sleep(time.Millisecond)
	}
	response, err := http.DefaultClient.Do(putJSONRequest(t, httpServer.URL+"/api/config", map[string]any{"key": "max_agent_steps", "value": "7"}))
	if err != nil {
		t.Fatalf("put config: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("status %d, want 409", response.StatusCode)
	}
	var payload map[string]any
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	errorPayload, _ := payload["error"].(map[string]any)
	if errorPayload["code"] != "run_in_progress" {
		t.Fatalf("error payload %v", payload)
	}
	after, _ := os.ReadFile(configPath)
	if string(after) != string(before) {
		t.Fatalf("config file changed although the update was rejected:\n%s", string(after))
	}
	close(release)
	<-done

	response, err = http.DefaultClient.Do(putJSONRequest(t, httpServer.URL+"/api/config", map[string]any{"key": "max_agent_steps", "value": "7"}))
	if err != nil {
		t.Fatalf("put config after run: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d, want 200", response.StatusCode)
	}
	if runtime.Settings().MaxAgentSteps != 7 {
		t.Fatalf("max agent steps %d", runtime.Settings().MaxAgentSteps)
	}
	written, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(written), "7") {
		t.Fatalf("config file was not updated: %s", string(written))
	}
	if filepath.Dir(configPath) != home {
		t.Fatalf("config path %q outside home %q", configPath, home)
	}
}

func putJSONRequest(t *testing.T, url string, payload map[string]any) *http.Request {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	request, err := http.NewRequest(http.MethodPut, url, strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	return request
}
