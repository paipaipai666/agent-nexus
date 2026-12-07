package security

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/server"
)

func TestServerConfigRedactsSecrets(t *testing.T) {
	cfg := config.Default()
	cfg.LLMAPIKey = "sk-super-secret"
	cfg.JudgeAPIKey = "judge-super-secret"
	cfg.TavilyAPIKey = "tvly-super-secret"
	cfg.LLMProviders = []config.LLMProvider{{
		Name: "default", APIKey: "provider-super-secret",
		Models: []config.ModelEntry{{ModelID: "test/model"}},
	}}

	srv := server.New(&app.Runtime{Config: &cfg}, "127.0.0.1", 0, "")
	httpServer := httptest.NewServer(srv.Handler())
	defer httpServer.Close()

	response, err := http.Get(httpServer.URL + "/api/config")
	if err != nil {
		t.Fatalf("GET /api/config: %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	text := string(body)
	for _, secret := range []string{
		"sk-super-secret", "judge-super-secret", "tvly-super-secret", "provider-super-secret",
	} {
		if strings.Contains(text, secret) {
			t.Fatalf("secret %q leaked in config payload: %s", secret, text)
		}
	}
	if !strings.Contains(text, "****") {
		t.Fatalf("config payload did not mask api keys: %s", text)
	}
}

func TestServerRejectsShellBlacklistMutation(t *testing.T) {
	cfg := config.Default()
	srv := server.New(&app.Runtime{Config: &cfg}, "127.0.0.1", 0, "")
	httpServer := httptest.NewServer(srv.Handler())
	defer httpServer.Close()

	request, err := http.NewRequest(http.MethodPut, httpServer.URL+"/api/config",
		strings.NewReader(`{"key":"shell_blacklist","value":[]}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("PUT /api/config: %v", err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("shell_blacklist mutation status %d: %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "security-sensitive") {
		t.Fatalf("unexpected rejection message: %s", body)
	}
}

func TestServerWebSocketRequiresAuthToken(t *testing.T) {
	cfg := config.Default()
	srv := server.New(&app.Runtime{Config: &cfg}, "127.0.0.1", 0, "top-secret-token")
	httpServer := httptest.NewServer(srv.Handler())
	defer httpServer.Close()

	for _, query := range []string{"", "?api_key=wrong"} {
		response, err := http.Get(httpServer.URL + "/api/ws/agent/session" + query)
		if err != nil {
			t.Fatalf("GET websocket%s: %v", query, err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("websocket%s status = %d, want 401", query, response.StatusCode)
		}
	}
}
