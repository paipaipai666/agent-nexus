package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentnexus/internal/config"
)

func TestConnectProviderRequiresInferenceBeforeActivatingModel(t *testing.T) {
	t.Setenv("AGENTNEXUS_HOME", t.TempDir())
	const key = "fixture-valid-key"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("expected inference request, got %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(r.Header.Get("Authorization")))
			return
		}
		var request struct {
			Model string `json:"model"`
			Tools []any  `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "fixture/model" || len(request.Tools) != 0 {
			t.Errorf("unexpected inference request: %+v, %v", request, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		sseContent(w, "ready")
	}))
	t.Cleanup(provider.Close)
	server := newTestServer(t, newTestRuntime(t, nil))
	connect := server.URL + "/api/config/llm/connect"
	request := map[string]any{"name": "Fixture", "base_url": provider.URL + "/v1", "api_key": "fixture-invalid-key", "model_id": "fixture/model"}
	status, body := doJSON(t, http.MethodPost, connect, request)
	if status != http.StatusUnauthorized || errorEnvelope(t, body)["code"] != "provider_auth" {
		t.Fatalf("expected actionable authentication failure, got %d %v", status, body)
	}
	if strings.Contains(errorEnvelope(t, body)["message"].(string), "fixture-invalid-key") {
		t.Fatal("provider response disclosed a credential")
	}
	_, providers := doJSON(t, http.MethodGet, server.URL+"/api/config/llm/providers", nil)
	if providers["active_model"] != "" || len(providers["providers"].([]any)) != 0 {
		t.Fatal("failed inference changed the active model or provider list")
	}

	request["api_key"] = key
	status, body = doJSON(t, http.MethodPost, connect, request)
	if status != http.StatusOK || body["active_model"] != "Fixture/fixture/model" {
		t.Fatalf("expected connected active model, got %d %v", status, body)
	}
	_, providers = doJSON(t, http.MethodGet, server.URL+"/api/config/llm/providers", nil)
	if providers["active_model"] != "Fixture/fixture/model" {
		t.Fatal("verified model was not activated in the running server")
	}
	loaded, err := config.Load()
	if err != nil || loaded.ActiveModel != "Fixture/fixture/model" {
		t.Fatalf("verified model was not persisted: %v", err)
	}
}

func TestConnectProviderDoesNotFollowCredentialBearingRedirects(t *testing.T) {
	t.Setenv("AGENTNEXUS_HOME", t.TempDir())
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("provider probe followed a redirect")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(target.Close)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(provider.Close)
	server := newTestServer(t, newTestRuntime(t, nil))
	status, body := doJSON(t, http.MethodPost, server.URL+"/api/config/llm/connect", map[string]any{
		"base_url": provider.URL + "/v1", "api_key": "fixture-key", "model_id": "fixture",
	})
	if status != http.StatusBadGateway || errorEnvelope(t, body)["code"] != "provider_reply_failed" {
		t.Fatalf("redirect should fail without activation, got %d %v", status, body)
	}
}

func TestConnectProviderAllowsLocalModelWithoutAPIKey(t *testing.T) {
	t.Setenv("AGENTNEXUS_HOME", t.TempDir())
	const question = "Reply to the first chat."
	const answer = "local model reply"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" {
			t.Errorf("expected an anonymous chat completion request, got %s", r.URL.Path)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var request struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "fixture/local" {
			t.Errorf("unexpected local inference request: %+v, %v", request, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, message := range request.Messages {
			if content, ok := message.Content.(string); message.Role == "user" && ok && strings.Contains(content, question) {
				sseContent(w, answer)
				return
			}
		}
		sseContent(w, "ready")
	}))
	t.Cleanup(provider.Close)
	runtime := newTestRuntime(t, nil)
	server := newTestServer(t, runtime)
	status, created := doJSON(t, http.MethodPost, server.URL+"/api/session", map[string]any{"workspace": t.TempDir()})
	sessionID, _ := created["session_id"].(string)
	if status != http.StatusOK || sessionID == "" {
		t.Fatalf("create session: %d %v", status, created)
	}
	status, connected := doJSON(t, http.MethodPost, server.URL+"/api/config/llm/connect", map[string]any{
		"name": "Local", "base_url": provider.URL + "/v1", "api_key": "", "model_id": "fixture/local",
	})
	if status != http.StatusOK || connected["status"] != "connected" {
		t.Fatalf("connect local provider: %d %v", status, connected)
	}
	status, chat := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{"session_id": sessionID, "content": question})
	if status != http.StatusOK || chat["status"] != "finished" || chat["answer"] != answer {
		t.Fatalf("first chat with anonymous provider: %d %v", status, chat)
	}
	session, ok := runtime.GetSession(sessionID)
	if !ok || !session.Agent.Client.IsConfigured() {
		t.Fatal("the runtime does not consider the working local model configured")
	}
}
