package integration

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
	"sync"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/rag"
)

type captureServer struct {
	mu     sync.Mutex
	bodies []string
	answer string
	server *httptest.Server
}

func newCaptureServer(t *testing.T, answer string) *captureServer {
	t.Helper()
	capture := &captureServer{answer: answer}
	capture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		capture.mu.Lock()
		capture.bodies = append(capture.bodies, string(raw))
		capture.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%q}}]}\n\n", capture.answer)
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(capture.server.Close)
	return capture
}

func (c *captureServer) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.bodies)
}

func (c *captureServer) lastBody() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.bodies) == 0 {
		return ""
	}
	return c.bodies[len(c.bodies)-1]
}

func newRuntime(t *testing.T) (*app.Runtime, string, string, *captureServer) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	workspace := t.TempDir()
	llm := newCaptureServer(t, "pong")
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": "mock", "llm_base_url": llm.server.URL + "/v1", "llm_api_key": "key",
		"max_agent_steps": 3,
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
	return runtime, workspace, home, llm
}

func TestMultiTurnConversationAndVersionFlow(t *testing.T) {
	runtime, workspace, _, _ := newRuntime(t)
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	first := session.RunTurn(t.Context(), "first", "", "", nil, nil)
	if first.Answer != "pong" || first.Status != "finished" {
		t.Fatalf("first: %+v", first)
	}
	second := session.RunTurn(t.Context(), "second", "", "", nil, nil)
	if second.Answer != "pong" || second.Status != "finished" {
		t.Fatalf("second: %+v", second)
	}
	messages, err := session.Version.GetMessages(0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) < 4 {
		t.Fatalf("messages: %+v", messages)
	}
	checkpoints, err := session.Version.ListCheckpoints(10)
	if err != nil || len(checkpoints) < 2 {
		t.Fatalf("checkpoints: %v %v", checkpoints, err)
	}
}

func TestAttachmentImageReachesProvider(t *testing.T) {
	runtime, workspace, _, llm := newRuntime(t)
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	session.Agent.Client.Caps.SupportsVision = true
	imagePath := filepath.Join(workspace, "pixel.png")
	if err := os.WriteFile(imagePath, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00}, 0o644); err != nil {
		t.Fatal(err)
	}
	result := session.RunTurn(t.Context(), "describe", "", "", []map[string]any{{
		"path": imagePath, "name": "pixel.png", "mime": "image/png", "size": 9,
	}}, nil)
	if result.Status != "finished" {
		t.Fatalf("result: %+v", result)
	}
	body := llm.lastBody()
	if !strings.Contains(body, "image_url") || !strings.Contains(body, "data:image/png;base64") {
		t.Fatalf("attachment image missing from provider request: %s", body[:minInt(len(body), 1000)])
	}
}

func TestRAGAndWikiIntegration(t *testing.T) {
	runtime, workspace, _, _ := newRuntime(t)
	_ = workspace
	document, chunks, err := runtime.RAG.IngestText("default", "notes.md",
		"Qdrant uses HNSW indexing for vector search.\n\nBM25 matches exact keywords.", "md", nil)
	if err != nil || document.DocumentID == "" || len(chunks) == 0 {
		t.Fatalf("ingest: %v %v %d", err, document, len(chunks))
	}
	results, err := runtime.RAG.Search("default", "vector indexing", 3, rag.MetadataFilters{}, "section")
	if err != nil || len(results) == 0 {
		t.Fatalf("search: %v %v", results, err)
	}
	page, err := runtime.Wiki.Ingest("Qdrant uses HNSW indexing.", "notes.md", "default", "concept")
	if err != nil || page.PageID == "" {
		t.Fatalf("wiki: %v %v", page, err)
	}
	query, err := runtime.Wiki.Query("HNSW", "default", false)
	if err != nil || query.Answer == "" {
		t.Fatalf("query: %v %v", query, err)
	}
}

func TestPathTraversalDenied(t *testing.T) {
	runtime, workspace, _, _ := newRuntime(t)
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	result, err := session.Agent.Registry.Invoke("file_read", map[string]any{"path": "../../outside.txt"}, "react_agent")
	if err == nil && !strings.Contains(fmt.Sprint(result), "路径越界") {
		t.Fatalf("expected traversal denial, got %v", result)
	}
}

func TestSessionPreviewAndOrder(t *testing.T) {
	runtime, workspace, _, _ := newRuntime(t)
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	session.RunTurn(t.Context(), "hello", "client-1", "", nil, nil)
	receipt := session.SubmissionReceipt("client-1")
	if receipt == nil || receipt["run_id"] == "" {
		t.Fatalf("receipt: %v", receipt)
	}
	encoded, _ := json.Marshal(receipt)
	if !bytes.Contains(encoded, []byte("recovery")) {
		t.Fatalf("receipt missing recovery: %s", encoded)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestDuplicateSubmissionDoesNotReexecute(t *testing.T) {
	runtime, workspace, _, llm := newRuntime(t)
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	first := session.RunTurn(t.Context(), "hello", "client-dup", "", nil, nil)
	if first.RunID == "" {
		t.Fatalf("first: %+v", first)
	}
	calls := llm.count()
	second := session.RunTurn(t.Context(), "hello", "client-dup", "", nil, nil)
	if second.RunID != first.RunID {
		t.Fatalf("duplicate run id changed: %s vs %s", second.RunID, first.RunID)
	}
	if llm.count() != calls {
		t.Fatalf("duplicate re-executed provider: %d -> %d", calls, llm.count())
	}
}

func TestRetrySaveIsIdempotent(t *testing.T) {
	runtime, workspace, _, _ := newRuntime(t)
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	result := session.RunTurn(t.Context(), "hello", "", "", nil, nil)
	if result.Status != "finished" {
		t.Fatalf("run: %+v", result)
	}
	before, _ := session.Version.ListCheckpoints(10)
	recovery, err := session.RetrySave()
	if err != nil || recovery["persisted"] != true {
		t.Fatalf("retry: %v %v", recovery, err)
	}
	after, _ := session.Version.ListCheckpoints(10)
	if len(before) != len(after) {
		t.Fatalf("retry-save added checkpoint: %d -> %d", len(before), len(after))
	}
}

func TestProviderFailureIsPersistedForRecovery(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	workspace := t.TempDir()
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"invalid api key"}}`)
	}))
	defer llm.Close()
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": "mock", "llm_base_url": llm.URL + "/v1", "llm_api_key": "wrong",
		"max_agent_steps": 2,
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
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	result := session.RunTurn(t.Context(), "hello", "", "", nil, nil)
	if result.Status != "failed" || result.Error == "" {
		t.Fatalf("result: %+v", result)
	}
	recovery := session.Recovery()
	if recovery["status"] != "failed" || recovery["failure_code"] != "provider_auth" {
		t.Fatalf("recovery: %+v", recovery)
	}
}

func TestContextUsageSnapshotConsistency(t *testing.T) {
	runtime, workspace, _, _ := newRuntime(t)
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	if result := session.RunTurn(t.Context(), "hello", "", "", nil, nil); result.Status != "finished" {
		t.Fatalf("run: %+v", result)
	}
	usage := session.ContextUsage(10000)
	if usage == nil {
		t.Fatal("no context usage snapshot")
	}
	categories, _ := usage["categories"].(map[string]int)
	used := 0
	for _, value := range categories {
		used += value
	}
	if usage["used_tokens"] != used {
		t.Fatalf("used mismatch: %v %v", usage["used_tokens"], categories)
	}
	if usage["free_tokens"] != 10000-used {
		t.Fatalf("free mismatch: %v", usage)
	}
}
