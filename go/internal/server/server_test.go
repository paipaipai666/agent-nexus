package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func TestServerChatAndWebSocket(t *testing.T) {
	llmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"pong\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer llmServer.Close()

	home := t.TempDir()
	workspace := t.TempDir()
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": "mock", "llm_base_url": llmServer.URL + "/v1", "llm_api_key": "key",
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
	server := New(runtime, "127.0.0.1", 0, "")
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	sessionResponse := postJSON(t, httpServer.URL+"/api/session", map[string]any{"workspace": workspace})
	sessionID, _ := sessionResponse["session_id"].(string)
	if sessionID == "" {
		t.Fatalf("no session id: %v", sessionResponse)
	}

	chat := postJSON(t, httpServer.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "ping",
	})
	if chat["answer"] != "pong" {
		t.Fatalf("answer %v", chat)
	}
	if chat["status"] != "finished" {
		t.Fatalf("status %v", chat)
	}

	wsURL := "ws" + strings.TrimPrefix(httpServer.URL, "http") + "/api/ws/agent/" + sessionID
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(map[string]any{
		"type": "send_message", "content": "ws ping", "client_message_id": "c1",
	}); err != nil {
		t.Fatalf("ws write: %v", err)
	}
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	answer := ""
	for {
		var event map[string]any
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatalf("ws read: %v", err)
		}
		switch event["type"] {
		case "answer":
			answer, _ = event["content"].(string)
		case "done":
			if answer != "pong" {
				t.Fatalf("answer %q events %v", answer, event)
			}
			goto done
		}
	}
done:
	recent := getJSON(t, httpServer.URL+"/api/sessions/recent?limit=5")
	count, _ := recent["count"].(float64)
	if count < 1 {
		t.Fatalf("recent sessions %v", recent)
	}
	status := getJSON(t, httpServer.URL+"/api/runtime/status?session_id="+sessionID)
	if status["model_id"] != "mock" {
		t.Fatalf("runtime status %v", status)
	}
	session := getJSON(t, httpServer.URL+"/api/session/"+sessionID)
	if session["session_id"] != sessionID {
		t.Fatalf("session %v", session)
	}
	events := getJSON(t, httpServer.URL+"/api/session/"+sessionID+"/events?limit=100")
	if events["count"].(float64) == 0 {
		t.Fatalf("timeline empty")
	}
	checkpoints := getJSON(t, httpServer.URL+"/api/session/"+sessionID+"/checkpoints")
	if checkpoints["checkpoints"] == nil {
		t.Fatalf("checkpoints %v", checkpoints)
	}
}

func TestServerHealthAndConfig(t *testing.T) {
	home := t.TempDir()
	cfg, _ := config.FromMap(map[string]any{}, home)
	_ = cfg.Finalize(home)
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	server := New(runtime, "127.0.0.1", 0, "")
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	alive := getJSON(t, httpServer.URL+"/alive")
	if alive["status"] != "alive" {
		t.Fatalf("alive %v", alive)
	}
	health := getJSON(t, httpServer.URL+"/health")
	if health["checks"] == nil {
		t.Fatalf("health %v", health)
	}
	cfgPayload := getJSON(t, httpServer.URL+"/api/config")
	if cfgPayload["cwd"] == nil {
		t.Fatalf("config %v", cfgPayload)
	}
	providers := getJSON(t, httpServer.URL+"/api/config/llm/providers")
	if providers["providers"] == nil {
		t.Fatalf("providers %v", providers)
	}
	runtimeStatus := getJSON(t, httpServer.URL+"/api/runtime/status")
	if runtimeStatus["model_id"] == nil {
		t.Fatalf("runtime status %v", runtimeStatus)
	}
	versionStatus := getJSON(t, httpServer.URL+"/api/version/status?session_id=missing")
	if versionStatus["error"] == nil {
		t.Fatalf("expected version error %v", versionStatus)
	}
}

func postJSON(t *testing.T, url string, payload map[string]any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(payload)
	response, err := http.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	defer response.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return out
}

func getJSON(t *testing.T, url string) map[string]any {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatalf("get %s: %v", url, err)
	}
	defer response.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return out
}

var _ = os.Getenv
var _ = filepath.Separator

func TestServerKnowledgeWikiSkillsHooksEvalMCP(t *testing.T) {
	home := t.TempDir()
	cfg, _ := config.FromMap(map[string]any{}, home)
	_ = cfg.Finalize(home)
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	server := New(runtime, "127.0.0.1", 0, "")
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	kbModels := getJSON(t, httpServer.URL+"/api/kb/models")
	if kbModels["models"] == nil {
		t.Fatalf("kb models %v", kbModels)
	}
	kbSearch := postJSON(t, httpServer.URL+"/api/kb/search", map[string]any{"query": "anything"})
	if kbSearch["results"] == nil {
		t.Fatalf("kb search %v", kbSearch)
	}

	ingest := postJSON(t, httpServer.URL+"/api/wiki/ingest", map[string]any{
		"source_text": "AgentNexus uses SQLite and JSONL.", "source_uri": "unit-test.md",
		"namespace": "default",
	})
	if ingest["page_id"] == nil {
		t.Fatalf("wiki ingest %v", ingest)
	}
	wikiStats := getJSON(t, httpServer.URL+"/api/wiki/stats?namespace=default")
	if wikiStats["pages"] == nil {
		t.Fatalf("wiki stats %v", wikiStats)
	}
	query := postJSON(t, httpServer.URL+"/api/wiki/query", map[string]any{"question": "SQLite", "namespace": "default"})
	if query["decision"] == nil {
		t.Fatalf("wiki query %v", query)
	}

	skills := getJSON(t, httpServer.URL+"/api/skills")
	if skills["skills"] == nil {
		t.Fatalf("skills %v", skills)
	}
	skillStatus := getJSON(t, httpServer.URL+"/api/skills/status")
	if skillStatus["discovered"] == nil {
		t.Fatalf("skill status %v", skillStatus)
	}

	hooks := getJSON(t, httpServer.URL+"/api/hooks")
	if hooks["hooks"] == nil {
		t.Fatalf("hooks %v", hooks)
	}

	tasks := getJSON(t, httpServer.URL+"/api/eval/tasks")
	if tasks["tasks"] == nil {
		t.Fatalf("eval tasks %v", tasks)
	}
	suites := getJSON(t, httpServer.URL+"/api/eval/suites")
	suiteList, _ := suites["suites"].([]any)
	if len(suiteList) == 0 {
		t.Fatalf("eval suites %v", suites)
	}
	validate := getJSON(t, httpServer.URL+"/api/eval/tasks/validate")
	if validate["valid"] != true {
		t.Fatalf("eval validate %v", validate)
	}

	mcpStatus := getJSON(t, httpServer.URL+"/api/mcp/status")
	if mcpStatus["servers"] == nil {
		t.Fatalf("mcp status %v", mcpStatus)
	}
}

func TestRunRecoverySurvivesRuntimeRestart(t *testing.T) {
	llmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"persisted\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer llmServer.Close()
	home := t.TempDir()
	workspace := t.TempDir()
	values := map[string]any{
		"llm_model_id": "mock", "llm_base_url": llmServer.URL + "/v1", "llm_api_key": "key",
	}
	cfg, err := config.FromMap(values, home)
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
	httpServer := httptest.NewServer(New(runtime, "127.0.0.1", 0, "").Handler())
	session := postJSON(t, httpServer.URL+"/api/session", map[string]any{"workspace": workspace})
	sessionID, _ := session["session_id"].(string)
	chat := postJSON(t, httpServer.URL+"/api/chat", map[string]any{"session_id": sessionID, "content": "hello"})
	runID, _ := chat["run_id"].(string)
	if runID == "" {
		t.Fatalf("no run id: %v", chat)
	}
	httpServer.Close()
	runtime.Close()

	cfg2, _ := config.FromMap(values, home)
	_ = cfg2.Finalize(home)
	runtime2, err := app.NewRuntime(cfg2)
	if err != nil {
		t.Fatalf("runtime2: %v", err)
	}
	defer runtime2.Close()
	httpServer2 := httptest.NewServer(New(runtime2, "127.0.0.1", 0, "").Handler())
	defer httpServer2.Close()
	recovery := getJSON(t, httpServer2.URL+"/api/chat/"+runID+"/snapshot")
	if recovery["answer"] != "persisted" || recovery["status"] != "finished" {
		t.Fatalf("recovery: %v", recovery)
	}
}
