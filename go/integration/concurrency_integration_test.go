package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/server"
)

type integrationBlockingLLM struct {
	started  chan struct{}
	release  chan struct{}
	once     sync.Once
	requests atomic.Int32
}

func newIntegrationBlockingLLM() *integrationBlockingLLM {
	return &integrationBlockingLLM{started: make(chan struct{}), release: make(chan struct{})}
}

func (b *integrationBlockingLLM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.requests.Add(1)
	b.once.Do(func() { close(b.started) })
	select {
	case <-b.release:
	case <-r.Context().Done():
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"pong\"}}]}\n\n")
	fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func TestIntegrationConcurrentUploads(t *testing.T) {
	httpServer := integrationServer(t)
	const uploads = 3
	content := []byte(strings.Repeat("concurrent upload payload line\n", 9000))

	type result struct {
		status int
		body   map[string]any
		err    error
	}
	results := make([]result, uploads)
	var wait sync.WaitGroup
	for index := range uploads {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			status, body, err := integrationUploadFile(httpServer.URL,
				fmt.Sprintf("concurrent_%d.txt", index), content)
			results[index] = result{status: status, body: body, err: err}
		}(index)
	}
	wait.Wait()

	runIDs := map[string]bool{}
	for index, item := range results {
		if item.err != nil || item.status != http.StatusOK {
			t.Fatalf("upload %d: status = %d err = %v body = %v", index, item.status, item.err, item.body)
		}
		if integrationString(item.body["status"]) != "processing" {
			t.Fatalf("upload %d status = %v", index, item.body)
		}
		runID := integrationString(item.body["run_id"])
		if runID == "" || runIDs[runID] {
			t.Fatalf("upload %d run_id = %q (duplicates: %v)", index, runID, runIDs)
		}
		runIDs[runID] = true
	}
	for runID := range runIDs {
		status, run, err := integrationJSONRequest(http.MethodGet,
			httpServer.URL+"/api/kb/documents/runs/"+runID, nil)
		if err != nil || status != http.StatusOK {
			t.Fatalf("run %s: status = %d err = %v", runID, status, err)
		}
		if integrationString(run["status"]) != "completed" {
			t.Fatalf("run %s = %v", runID, run)
		}
	}
}

func TestIntegrationBlockingRunCancelAndHealth(t *testing.T) {
	blocking := newIntegrationBlockingLLM()
	llmServer := httptest.NewServer(blocking)
	t.Cleanup(llmServer.Close)
	t.Cleanup(func() { close(blocking.release) })

	home := t.TempDir()
	workspace := t.TempDir()
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": "blocking-model", "llm_base_url": llmServer.URL + "/v1",
		"llm_api_key": "key", "llm_timeout": 30, "max_agent_steps": 2,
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
	t.Cleanup(runtime.Close)

	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	httpServer := httptest.NewServer(server.New(runtime, "127.0.0.1", 0, "").Handler())
	t.Cleanup(httpServer.Close)

	done := make(chan app.TurnResult, 1)
	go func() {
		done <- session.RunTurn(context.Background(), "blocking question", "", "", nil, nil)
	}()

	select {
	case <-blocking.started:
	case <-time.After(5 * time.Second):
		t.Fatal("model request never started")
	}

	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(httpServer.URL + "/health")
	if err != nil {
		t.Fatalf("health during blocking run: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("health status during blocking run = %d", response.StatusCode)
	}

	busy := session.RunTurn(context.Background(), "second question", "", "", nil, nil)
	if busy.Status != "busy" {
		t.Fatalf("second turn status = %q", busy.Status)
	}

	runID := session.LastRunID()
	if runID == "" || !runtime.CancelRun(runID) {
		t.Fatalf("cancel returned false for run %q", runID)
	}

	select {
	case result := <-done:
		if result.Status != "interrupted" && result.Status != "failed" {
			t.Fatalf("cancel result = %+v", result)
		}
		if !strings.Contains(strings.ToLower(result.Error), "cancel") {
			t.Fatalf("cancel error = %q", result.Error)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocked run did not stop after cancel")
	}
	if session.IsRunning() {
		t.Fatal("session still marked running after cancel")
	}
}
