package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"agentnexus/internal/server"
)

// integrationServer starts the real HTTP API on top of a temporary runtime.
func integrationServer(t *testing.T) *httptest.Server {
	t.Helper()
	runtime, _, _, _ := newRuntime(t)
	httpServer := httptest.NewServer(server.New(runtime, "127.0.0.1", 0, "").Handler())
	t.Cleanup(httpServer.Close)
	return httpServer
}

// integrationJSONRequest performs a JSON request and decodes an object response.
func integrationJSONRequest(method, url string, payload any) (int, map[string]any, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return response.StatusCode, nil, err
	}
	decoded := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &decoded); err != nil {
			decoded = map[string]any{"raw": string(raw)}
		}
	}
	return response.StatusCode, decoded, nil
}

// integrationUploadFile posts a multipart document upload.
func integrationString(value any) string {
	text, _ := value.(string)
	return text
}

func integrationNumber(value any) int {
	number, _ := value.(float64)
	return int(number)
}
