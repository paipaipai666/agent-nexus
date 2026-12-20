package cli

import (
	"io"
	"net/http"
	"testing"
	"time"
)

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
