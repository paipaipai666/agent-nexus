package server

import (
	"net/http"
	"testing"
)

func TestPortChatProviderGateRejectsWithoutStartingTurn(t *testing.T) {
	runtime := newTestRuntime(t, map[string]any{})
	server := newTestServer(t, runtime)
	sessionID := createSession(t, server.URL)

	status, body := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "hello",
	})
	if status != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %v", status, body)
	}
	envelope := errorEnvelope(t, body)
	if len(envelope) != 2 {
		t.Fatalf("envelope = %v", envelope)
	}
	if envelope["code"] != "provider_not_configured" {
		t.Fatalf("code = %v", envelope["code"])
	}
	if envelope["message"] != "LLM provider is not configured. Run nexus init." {
		t.Fatalf("message = %v", envelope["message"])
	}

	_, events := doJSON(t, http.MethodGet, server.URL+"/api/session/"+sessionID+"/events?limit=100", nil)
	if count, _ := events["count"].(float64); count != 0 {
		t.Fatalf("rejected chat started a turn: %v", events)
	}
	_, recovery := doJSON(t, http.MethodGet, server.URL+"/api/session/"+sessionID+"/recovery", nil)
	if recovery["recovery"] != nil {
		t.Fatalf("rejected chat recorded recovery: %v", recovery)
	}

	status, repeated := doJSON(t, http.MethodPost, server.URL+"/api/chat", map[string]any{
		"session_id": sessionID, "content": "hello again",
	})
	if status != http.StatusConflict || errorEnvelope(t, repeated)["code"] != "provider_not_configured" {
		t.Fatalf("repeated gate = %d %v", status, repeated)
	}
}
