package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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

func newTestRuntime(t *testing.T, values map[string]any) *app.Runtime {
	t.Helper()
	home := t.TempDir()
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
	t.Cleanup(runtime.Close)
	return runtime
}

func newTestServer(t *testing.T, runtime *app.Runtime) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(New(runtime, "127.0.0.1", 0, "").Handler())
	t.Cleanup(server.Close)
	return server
}

func sseContent(w io.Writer, content string) {
	delta, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{
			"index": 0, "delta": map[string]any{"role": "assistant", "content": content},
		}},
	})
	fmt.Fprintf(w, "data: %s\n\n", delta)
	finish, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
	})
	fmt.Fprintf(w, "data: %s\n\n", finish)
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func mockLLM(t *testing.T, content string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sseContent(w, content)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func configuredRuntime(t *testing.T, llmURL, model string) *app.Runtime {
	t.Helper()
	return newTestRuntime(t, map[string]any{
		"llm_model_id": model, "llm_base_url": llmURL + "/v1", "llm_api_key": "key",
	})
}

func doJSON(t *testing.T, method, url string, payload any) (int, map[string]any) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	out := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode %s: %v (%s)", url, err, raw)
		}
	}
	return response.StatusCode, out
}

func errorEnvelope(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	raw, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatalf("missing error envelope: %v", body)
	}
	return raw
}

func createSession(t *testing.T, baseURL string) string {
	t.Helper()
	status, body := doJSON(t, http.MethodPost, baseURL+"/api/session", map[string]any{
		"workspace": t.TempDir(),
	})
	if status != http.StatusOK {
		t.Fatalf("session status %d: %v", status, body)
	}
	sessionID, _ := body["session_id"].(string)
	if sessionID == "" {
		t.Fatalf("no session id: %v", body)
	}
	return sessionID
}

func TestCreateSessionAcknowledgesInitialPlanMode(t *testing.T) {
	server := newTestServer(t, newTestRuntime(t, nil))
	sessionURL := server.URL + "/api/session"
	status, body := doJSON(t, http.MethodPost, sessionURL, map[string]any{
		"workspace": t.TempDir(), "plan_mode": true,
	})
	sessionID, _ := body["session_id"].(string)
	if status != http.StatusOK || sessionID == "" || body["plan_mode"] != true {
		t.Fatalf("expected acknowledged plan mode at creation, got %d %v", status, body)
	}
	status, body = doJSON(t, http.MethodGet, sessionURL+"/"+sessionID, nil)
	if status != http.StatusOK || body["plan_mode"] != true {
		t.Fatalf("expected the created session to be in plan mode, got %d %v", status, body)
	}
}

func TestAliveEndpointWithoutProvider(t *testing.T) {
	runtime := newTestRuntime(t, map[string]any{})
	server := newTestServer(t, runtime)

	status, alive := doJSON(t, http.MethodGet, server.URL+"/alive", nil)
	if status != http.StatusOK {
		t.Fatalf("alive status %d: %v", status, alive)
	}
	if len(alive) != 1 || alive["status"] != "alive" {
		t.Fatalf("alive body %v", alive)
	}

	status, health := doJSON(t, http.MethodGet, server.URL+"/health", nil)
	if status != http.StatusServiceUnavailable {
		t.Fatalf("health status %d: %v", status, health)
	}
	if health["status"] != "degraded" {
		t.Fatalf("health body %v", health)
	}
	checks, _ := health["checks"].(map[string]any)
	llm, _ := checks["llm"].(map[string]any)
	if llm["status"] != "degraded" {
		t.Fatalf("llm check %v", checks)
	}
}

func TestErrorEnvelopeShape(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		code    string
		message string
	}{
		{"bad request", http.StatusBadRequest, "bad_request", "invalid input"},
		{"forbidden", http.StatusForbidden, "forbidden", "access denied"},
		{"validation", http.StatusUnprocessableEntity, "validation_error", "unprocessable"},
		{"empty message", http.StatusBadRequest, "bad_request", ""},
		{"unicode message", http.StatusBadRequest, "bad_request", "错误：输入无效"},
		{"internal", http.StatusInternalServerError, "internal_error", "Internal server error"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			writeError(recorder, testCase.status, testCase.code, testCase.message)
			if recorder.Code != testCase.status {
				t.Fatalf("status %d", recorder.Code)
			}
			if contentType := recorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
				t.Fatalf("content type %q", contentType)
			}
			var payload map[string]any
			if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode: %v", err)
			}
			envelope := errorEnvelope(t, payload)
			if len(envelope) != 2 {
				t.Fatalf("envelope keys %v", envelope)
			}
			if envelope["code"] != testCase.code || envelope["message"] != testCase.message {
				t.Fatalf("envelope %v", envelope)
			}
		})
	}
}

func TestChatRequiresConfiguredProvider(t *testing.T) {
	runtime := newTestRuntime(t, map[string]any{})
	server := newTestServer(t, runtime)
	sessionID := createSession(t, server.URL)

	status, body := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "hello",
	})
	if status != http.StatusConflict {
		t.Fatalf("chat status %d: %v", status, body)
	}
	envelope := errorEnvelope(t, body)
	if envelope["code"] != "provider_not_configured" {
		t.Fatalf("error %v", envelope)
	}
	if len(envelope) != 2 {
		t.Fatalf("envelope keys %v", envelope)
	}
	if message, _ := envelope["message"].(string); message == "" {
		t.Fatalf("empty advice message: %v", envelope)
	}
}

func TestWebSocketGeneratesDistinctMissingSubmissionIDs(t *testing.T) {
	runtime := configuredRuntime(t, mockLLM(t, "pong"), "testing-model")
	server := newTestServer(t, runtime)
	ids := map[string]bool{}
	for range 2 {
		sessionID := createSession(t, server.URL)
		wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/ws/agent/" + sessionID
		conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if err := conn.WriteJSON(map[string]any{"type": "send_message", "content": "ping"}); err != nil {
			t.Fatal(err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		var event map[string]any
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatal(err)
		}
		id, _ := event["client_message_id"].(string)
		if event["type"] != "message_ack" || id == "" || ids[id] {
			t.Fatalf("expected a unique submission receipt, got %v", event)
		}
		ids[id] = true
		for event["type"] != "done" {
			if err := conn.ReadJSON(&event); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestChatRejectsUnknownSessionAndMalformedBody(t *testing.T) {
	runtime := newTestRuntime(t, map[string]any{})
	server := newTestServer(t, runtime)

	status, body := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": "missing", "content": "hello",
	})
	if status != http.StatusNotFound {
		t.Fatalf("unknown session status %d: %v", status, body)
	}
	if errorEnvelope(t, body)["code"] != "not_found" {
		t.Fatalf("error %v", body)
	}

	response, err := http.Post(server.URL+"/api/chat", "application/json", strings.NewReader("{not json"))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed status %d", response.StatusCode)
	}
	var payload map[string]any
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if errorEnvelope(t, payload)["code"] != "invalid_request" {
		t.Fatalf("error %v", payload)
	}
}

func TestChatLifecycleAndRecovery(t *testing.T) {
	runtime := configuredRuntime(t, mockLLM(t, "pong"), "mock-lifecycle")
	server := newTestServer(t, runtime)
	sessionID := createSession(t, server.URL)

	status, chat := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "ping",
	})
	if status != http.StatusOK {
		t.Fatalf("chat status %d: %v", status, chat)
	}
	if chat["answer"] != "pong" || chat["status"] != "finished" {
		t.Fatalf("chat body %v", chat)
	}
	runID, _ := chat["run_id"].(string)
	if !strings.HasPrefix(runID, "run_") {
		t.Fatalf("run id %q", runID)
	}

	status, snapshot := doJSON(t, http.MethodGet, server.URL+"/api/chat/"+runID+"/snapshot", nil)
	if status != http.StatusOK {
		t.Fatalf("snapshot status %d: %v", status, snapshot)
	}
	if snapshot["status"] != "finished" || snapshot["answer"] != "pong" || snapshot["persisted"] != true {
		t.Fatalf("snapshot %v", snapshot)
	}

	_, sessionRecovery := doJSON(t, http.MethodGet, server.URL+"/api/session/"+sessionID+"/recovery", nil)
	recovery, _ := sessionRecovery["recovery"].(map[string]any)
	if recovery["run_id"] != runID || recovery["status"] != "finished" || recovery["persisted"] != true {
		t.Fatalf("recovery %v", sessionRecovery)
	}

	_, events := doJSON(t, http.MethodGet, server.URL+"/api/session/"+sessionID+"/events?limit=100", nil)
	if count, _ := events["count"].(float64); count == 0 {
		t.Fatalf("events %v", events)
	}

	_, checkpoints := doJSON(t, http.MethodGet, server.URL+"/api/session/"+sessionID+"/checkpoints", nil)
	checkpointList, _ := checkpoints["checkpoints"].([]any)
	if len(checkpointList) != 1 {
		t.Fatalf("checkpoints %v", checkpoints)
	}
	first, _ := checkpointList[0].(map[string]any)
	if first["question"] != "ping" || first["answer"] != "pong" {
		t.Fatalf("checkpoint %v", first)
	}

	status, cancelled := doJSON(t, http.MethodPost, server.URL+"/api/chat/"+runID+"/cancel", nil)
	if status != http.StatusOK || cancelled["status"] != "cancelled" {
		t.Fatalf("cancel status %d: %v", status, cancelled)
	}
	_, snapshot = doJSON(t, http.MethodGet, server.URL+"/api/chat/"+runID+"/snapshot", nil)
	if snapshot["status"] != "finished" || snapshot["answer"] != "pong" {
		t.Fatalf("cancel changed finished run: %v", snapshot)
	}
}

func TestChatEmptyAnswerIsReported(t *testing.T) {
	runtime := configuredRuntime(t, mockLLM(t, ""), "mock-empty")
	server := newTestServer(t, runtime)
	sessionID := createSession(t, server.URL)

	status, chat := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "hello",
	})
	if status != http.StatusOK {
		t.Fatalf("chat status %d: %v", status, chat)
	}
	if chat["status"] != "empty_answer" {
		t.Fatalf("chat body %v", chat)
	}
	runID, _ := chat["run_id"].(string)
	_, snapshot := doJSON(t, http.MethodGet, server.URL+"/api/chat/"+runID+"/snapshot", nil)
	if snapshot["status"] != "empty_answer" {
		t.Fatalf("snapshot %v", snapshot)
	}
}

func TestChatAttachmentValidation(t *testing.T) {
	runtime := configuredRuntime(t, mockLLM(t, "ack"), "mock-attachments")
	server := newTestServer(t, runtime)

	workspace := t.TempDir()
	status, session := doJSON(t, http.MethodPost, server.URL+"/api/session", map[string]any{"workspace": workspace})
	if status != http.StatusOK {
		t.Fatalf("session status %d: %v", status, session)
	}
	sessionID, _ := session["session_id"].(string)

	note := filepath.Join(workspace, "note.txt")
	if err := os.WriteFile(note, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, chat := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "看看这个",
		"attachments": []any{map[string]any{"path": note, "name": "note.txt", "size": 2, "mime": "text/plain"}},
	})
	if status != http.StatusOK || chat["answer"] != "ack" {
		t.Fatalf("attachment chat status %d: %v", status, chat)
	}
	stored, ok := runtime.GetSession(sessionID)
	if !ok {
		t.Fatal("session missing")
	}
	messages, err := stored.Version.GetMessages(0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	userTexts := []string{}
	for _, message := range messages {
		if message["role"] == "user" {
			userTexts = append(userTexts, fmt.Sprint(message["content"]))
		}
	}
	if len(userTexts) != 1 || userTexts[0] != "看看这个" {
		t.Fatalf("user messages %v", userTexts)
	}
	if strings.Contains(userTexts[0], "[附件]") {
		t.Fatalf("attachment note leaked into user message: %q", userTexts[0])
	}

	missing1 := filepath.Join(workspace, "gone1.txt")
	missing2 := filepath.Join(workspace, "gone2.txt")
	status, chat = doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "hi",
		"attachments": []any{
			map[string]any{"path": missing1, "name": "gone1.txt", "size": 1, "mime": "text/plain"},
			map[string]any{"path": missing2, "name": "gone2.txt", "size": 1, "mime": "text/plain"},
		},
	})
	if status != http.StatusInternalServerError {
		t.Fatalf("missing status %d: %v", status, chat)
	}
	message := fmt.Sprint(errorEnvelope(t, chat)["message"])
	if !strings.Contains(message, missing1) || !strings.Contains(message, missing2) {
		t.Fatalf("missing paths not reported: %q", message)
	}

	many := make([]any, 11)
	for index := range many {
		many[index] = map[string]any{"path": note, "name": "note.txt", "size": 2, "mime": "text/plain"}
	}
	status, chat = doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "hi", "attachments": many,
	})
	if status != http.StatusInternalServerError || !strings.Contains(fmt.Sprint(errorEnvelope(t, chat)["message"]), "最多 10 个") {
		t.Fatalf("count limit status %d: %v", status, chat)
	}

	image := filepath.Join(workspace, "big.png")
	if err := os.WriteFile(image, append([]byte{0x89, 'P', 'N', 'G'}, bytes.Repeat([]byte("0"), 5*1024*1024)...), 0o644); err != nil {
		t.Fatal(err)
	}
	status, chat = doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "图",
		"attachments": []any{map[string]any{"path": image, "name": "big.png", "size": 1, "mime": "image/png"}},
	})
	if status != http.StatusInternalServerError || !strings.Contains(fmt.Sprint(errorEnvelope(t, chat)["message"]), "超过 5MB") {
		t.Fatalf("oversize status %d: %v", status, chat)
	}

	status, chat = doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "hi",
		"attachments": []any{map[string]any{"path": workspace, "name": "workspace", "size": 1, "mime": "text/plain"}},
	})
	if status != http.StatusInternalServerError || !strings.Contains(fmt.Sprint(errorEnvelope(t, chat)["message"]), "附件不可用") {
		t.Fatalf("directory status %d: %v", status, chat)
	}
}

func TestVersionHistoryTargetsSession(t *testing.T) {
	runtime := configuredRuntime(t, mockLLM(t, "answer"), "mock-version")
	server := newTestServer(t, runtime)

	first := createSession(t, server.URL)
	second := createSession(t, server.URL)
	for _, phrase := range []string{"first", "second"} {
		status, chat := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
			"session_id": first, "content": phrase,
		})
		if status != http.StatusOK || chat["status"] != "finished" {
			t.Fatalf("chat %s status %d: %v", phrase, status, chat)
		}
	}
	status, log := doJSON(t, http.MethodGet, server.URL+"/api/version/log?session_id="+first, nil)
	if status != http.StatusOK {
		t.Fatalf("log status %d: %v", status, log)
	}
	if total, _ := log["total"].(float64); total != 2 {
		t.Fatalf("log %v", log)
	}
	checkpoints, _ := log["checkpoints"].([]any)
	if len(checkpoints) != 2 {
		t.Fatalf("checkpoints %v", checkpoints)
	}
	newest, _ := checkpoints[0].(map[string]any)
	older, _ := checkpoints[1].(map[string]any)
	if newest["question"] != "second" || older["question"] != "first" {
		t.Fatalf("checkpoint order %v", checkpoints)
	}

	status, undone := doJSON(t, http.MethodPost, server.URL+"/api/version/undo?session_id="+first, nil)
	if status != http.StatusOK {
		t.Fatalf("undo status %d: %v", status, undone)
	}
	checkpoint, _ := undone["checkpoint"].(map[string]any)
	if checkpoint["session_id"] != first || checkpoint["question"] != "first" {
		t.Fatalf("undo %v", undone)
	}
	_, state := doJSON(t, http.MethodGet, server.URL+"/api/version/status?session_id="+second, nil)
	if head, _ := state["head"].(map[string]any); head != nil {
		t.Fatalf("other session changed: %v", state)
	}

	status, redone := doJSON(t, http.MethodPost, server.URL+"/api/version/redo?session_id="+first, nil)
	if status != http.StatusOK {
		t.Fatalf("redo status %d: %v", status, redone)
	}
	if checkpoint, _ := redone["checkpoint"].(map[string]any); checkpoint["question"] != "second" {
		t.Fatalf("redo %v", redone)
	}

	status, _ = doJSON(t, http.MethodPost,
		server.URL+"/api/version/jump?session_id="+first+"&cp_id="+fmt.Sprint(older["id"]), nil)
	if status != http.StatusOK {
		t.Fatalf("jump status %d", status)
	}
	status, _ = doJSON(t, http.MethodPost,
		server.URL+"/api/version/jump?session_id="+second+"&cp_id="+fmt.Sprint(older["id"]), nil)
	if status != http.StatusNotFound {
		t.Fatalf("cross-session jump status %d", status)
	}

	status, reset := doJSON(t, http.MethodPost, server.URL+"/api/version/reset?session_id="+first, nil)
	if status != http.StatusOK || reset["status"] != "reset" {
		t.Fatalf("reset status %d: %v", status, reset)
	}
	_, state = doJSON(t, http.MethodGet, server.URL+"/api/version/status?session_id="+first, nil)
	if head, _ := state["head"].(map[string]any); head != nil {
		t.Fatalf("head after reset %v", state)
	}
}

func TestVersionRequiresUnambiguousSession(t *testing.T) {
	runtime := newTestRuntime(t, map[string]any{})
	server := newTestServer(t, runtime)
	id := createSession(t, server.URL)
	session, _ := runtime.GetSession(id)
	head, err := session.Version.Commit("original", "answer", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"status", "log", "undo", "redo", "jump", "reset", "compact"} {
		method := http.MethodPost
		if action == "status" || action == "log" {
			method = http.MethodGet
		}
		for _, query := range []string{"", "?session_id=", "?session_id=" + id + "&session_id=other"} {
			status, _ := doJSON(t, method, server.URL+"/api/version/"+action+query, nil)
			if status != http.StatusBadRequest {
				t.Errorf("%s%s returned %d", action, query, status)
			}
		}
	}
	if got, _ := session.Version.Status()["head"].(map[string]any); got["id"] != head {
		t.Fatal("ambiguous request changed the session head")
	}
	status, _ := doJSON(t, http.MethodPost, server.URL+"/api/version/compact?session_id="+id, map[string]any{"session_id": "other"})
	if status != http.StatusBadRequest {
		t.Fatalf("conflicting compact session returned %d", status)
	}
}

func TestVersionRequiresKnownSession(t *testing.T) {
	runtime := newTestRuntime(t, map[string]any{})
	server := newTestServer(t, runtime)

	getPaths := []string{
		"/api/version/status?session_id=missing",
		"/api/version/log?session_id=missing",
	}
	for _, path := range getPaths {
		status, body := doJSON(t, http.MethodGet, server.URL+path, nil)
		if status != http.StatusNotFound || errorEnvelope(t, body)["code"] != "not_found" {
			t.Fatalf("%s status %d: %v", path, status, body)
		}
	}
	for _, path := range []string{
		"/api/version/compact?session_id=missing",
		"/api/version/undo?session_id=missing",
		"/api/version/redo?session_id=missing",
		"/api/version/reset?session_id=missing",
		"/api/version/jump?session_id=missing&cp_id=x",
	} {
		status, body := doJSON(t, http.MethodPost, server.URL+path, nil)
		if status != http.StatusNotFound || errorEnvelope(t, body)["code"] != "not_found" {
			t.Fatalf("%s status %d: %v", path, status, body)
		}
	}
}

func TestRestoreMissingSessionDoesNotCreateOne(t *testing.T) {
	runtime := newTestRuntime(t, map[string]any{})
	server := newTestServer(t, runtime)
	createSession(t, server.URL)
	createSession(t, server.URL)

	status, body := doJSON(t, http.MethodPost, server.URL+"/api/session/restore", map[string]any{"skill": "missing"})
	if status != http.StatusNotFound {
		t.Fatalf("restore status %d: %v", status, body)
	}
	_, sessions := doJSON(t, http.MethodGet, server.URL+"/api/sessions", nil)
	if count, _ := sessions["count"].(float64); count != 2 {
		t.Fatalf("sessions %v", sessions)
	}
}

func TestCompactReportsTokenSavings(t *testing.T) {
	runtime := newTestRuntime(t, map[string]any{})
	server := newTestServer(t, runtime)
	sessionID := createSession(t, server.URL)

	status, body := doJSON(t, http.MethodPost, server.URL+"/api/version/compact", map[string]any{
		"session_id": sessionID, "custom_instructions": "保留未完成步骤",
	})
	if status != http.StatusOK {
		t.Fatalf("compact status %d: %v", status, body)
	}
	if _, ok := body["tokens_saved"]; !ok {
		t.Fatalf("compact body %v", body)
	}
}

func TestSubmissionReceiptSurvivesRestart(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	llmURL := mockLLM(t, "completed once")
	values := map[string]any{
		"llm_model_id": "mock-submission", "llm_base_url": llmURL + "/v1", "llm_api_key": "key",
	}
	build := func() *app.Runtime {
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
		return runtime
	}

	runtime := build()
	httpServer := httptest.NewServer(New(runtime, "127.0.0.1", 0, "").Handler())
	status, session := doJSON(t, http.MethodPost, httpServer.URL+"/api/session", map[string]any{"workspace": workspace})
	if status != http.StatusOK {
		t.Fatalf("session status %d: %v", status, session)
	}
	sessionID, _ := session["session_id"].(string)

	dial := func(baseURL string) *websocket.Conn {
		wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/api/ws/agent/" + sessionID
		conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("ws dial: %v", err)
		}
		conn.SetReadDeadline(time.Now().Add(15 * time.Second))
		return conn
	}
	readUntil := func(conn *websocket.Conn, eventType string) map[string]any {
		for {
			var event map[string]any
			if err := conn.ReadJSON(&event); err != nil {
				t.Fatalf("ws read: %v", err)
			}
			if event["type"] == eventType {
				return event
			}
		}
	}

	conn := dial(httpServer.URL)
	if err := conn.WriteJSON(map[string]any{
		"type": "send_message", "content": "work", "client_message_id": "request-one",
	}); err != nil {
		t.Fatalf("ws write: %v", err)
	}
	done := readUntil(conn, "done")
	if done["answer"] != "completed once" {
		t.Fatalf("done %v", done)
	}
	runID, _ := done["run_id"].(string)
	conn.Close()
	httpServer.Close()
	runtime.Close()

	restarted := build()
	defer restarted.Close()
	restartedServer := httptest.NewServer(New(restarted, "127.0.0.1", 0, "").Handler())
	defer restartedServer.Close()

	status, receipt := doJSON(t, http.MethodGet,
		restartedServer.URL+"/api/session/"+sessionID+"/submissions/request-one", nil)
	if status != http.StatusOK {
		t.Fatalf("receipt status %d: %v", status, receipt)
	}
	recovery, _ := receipt["recovery"].(map[string]any)
	if recovery["run_id"] != runID || recovery["answer"] != "completed once" || recovery["persisted"] != true {
		t.Fatalf("receipt %v", receipt)
	}

	conflict := dial(restartedServer.URL)
	defer conflict.Close()
	if err := conflict.WriteJSON(map[string]any{
		"type": "send_message", "content": "different request", "client_message_id": "request-one",
	}); err != nil {
		t.Fatalf("ws write: %v", err)
	}
	rejected := readUntil(conflict, "submission_rejected")
	if rejected["code"] != "submission_conflict" {
		t.Fatalf("rejected %v", rejected)
	}
}

func TestWebSocketRequiresConfiguredToken(t *testing.T) {
	runtime := newTestRuntime(t, map[string]any{})
	server := httptest.NewServer(New(runtime, "127.0.0.1", 0, "secret-token").Handler())
	defer server.Close()
	sessionID := createSession(t, server.URL)
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/ws/agent/" + sessionID

	conn, response, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		conn.Close()
		t.Fatal("expected unauthorized handshake")
	}
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("handshake response %v err %v", response, err)
	}

	conn, _, err = websocket.DefaultDialer.Dial(wsURL+"?api_key=secret-token", nil)
	if err != nil {
		t.Fatalf("authorized dial: %v", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteJSON(map[string]any{"type": "ping"}); err != nil {
		t.Fatalf("ping: %v", err)
	}
	var event map[string]any
	if err := conn.ReadJSON(&event); err != nil {
		t.Fatalf("pong read: %v", err)
	}
	if event["type"] != "pong" {
		t.Fatalf("event %v", event)
	}
}

func TestRecentSessionsPagination(t *testing.T) {
	runtime := configuredRuntime(t, mockLLM(t, "answer"), "mock-recent")
	server := newTestServer(t, runtime)

	sessionIDs := []string{}
	for index := 0; index < 3; index++ {
		sessionID := createSession(t, server.URL)
		sessionIDs = append(sessionIDs, sessionID)
		status, chat := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
			"session_id": sessionID, "content": "message " + fmt.Sprint(index),
		})
		if status != http.StatusOK || chat["status"] != "finished" {
			t.Fatalf("chat %d status %d: %v", index, status, chat)
		}
	}

	status, page := doJSON(t, http.MethodGet, server.URL+"/api/sessions/recent?limit=2&offset=0", nil)
	if status != http.StatusOK {
		t.Fatalf("recent status %d: %v", status, page)
	}
	sessions, _ := page["sessions"].([]any)
	if len(sessions) != 2 || page["has_more"] != true {
		t.Fatalf("first page %v", page)
	}
	status, page = doJSON(t, http.MethodGet, server.URL+"/api/sessions/recent?limit=2&offset=2", nil)
	if status != http.StatusOK {
		t.Fatalf("recent status %d: %v", status, page)
	}
	if count, _ := page["count"].(float64); count != 1 {
		t.Fatalf("second page %v", page)
	}
	if page["has_more"] != false {
		t.Fatalf("second page has_more %v", page)
	}
	if len(sessionIDs) != 3 {
		t.Fatalf("sessions %v", sessionIDs)
	}
}
