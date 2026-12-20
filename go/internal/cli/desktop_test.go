package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDesktopServiceOnlyAcceptsHost(t *testing.T) {
	handler := desktopHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }), "ephemeral")
	for _, tc := range []struct {
		path, auth string
		want       int
	}{
		{"/alive", "", 204}, {"/api/config", "", 401}, {"/health", "Bearer wrong", 401}, {"/api/runtime/shutdown", "", 401},
		{"/api/ws/agent/a?api_key=ephemeral", "", 204}, {"/api/ws/agent/a?api_key=other", "", 401},
		{"/api/config?api_key=ephemeral", "", 401}, {"/api/config", "Bearer ephemeral", 204},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		r.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s returned %d", r.URL.Path, w.Code)
		}
	}
}

func TestDesktopListenerAndParentExit(t *testing.T) {
	listener, port, err := listenBackend("127.0.0.1", 0)
	if err != nil || port <= 0 {
		t.Fatalf("ephemeral port %d: %v", port, err)
	}
	defer listener.Close()
	server := &http.Server{}
	defer server.Close()
	reader, writer := io.Pipe()
	defer reader.Close()
	go shutdownOnEOF(reader, server)
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	writer.Close()
	select {
	case err := <-done:
		if err != http.ErrServerClosed {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("backend outlived parent")
	}
}
