package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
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
func integrationUploadFile(url, filename string, content []byte) (int, map[string]any, error) {
	buffer := &bytes.Buffer{}
	writer := multipart.NewWriter(buffer)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return 0, nil, err
	}
	if _, err := part.Write(content); err != nil {
		return 0, nil, err
	}
	if err := writer.Close(); err != nil {
		return 0, nil, err
	}
	request, err := http.NewRequest(http.MethodPost, url+"/api/kb/documents", buffer)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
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

func integrationString(value any) string {
	text, _ := value.(string)
	return text
}

func integrationNumber(value any) int {
	number, _ := value.(float64)
	return int(number)
}

func TestIntegrationUploadSmallFilesAndRunStatus(t *testing.T) {
	httpServer := integrationServer(t)

	cases := []struct {
		name     string
		filename string
		content  []byte
		chunks   bool
	}{
		{"empty", "empty.txt", nil, false},
		{"1kb", "small.txt", bytes.Repeat([]byte("a"), 1024), true},
		{"unicode", "测试文件 (1)[2].txt", []byte("测试内容 hello"), true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			status, body, err := integrationUploadFile(httpServer.URL, testCase.filename, testCase.content)
			if err != nil {
				t.Fatalf("upload: %v", err)
			}
			if status != http.StatusOK {
				t.Fatalf("status = %d body = %v", status, body)
			}
			if integrationString(body["status"]) != "processing" {
				t.Fatalf("upload status = %v", body)
			}
			if integrationString(body["filename"]) != testCase.filename {
				t.Fatalf("filename = %q, want %q", body["filename"], testCase.filename)
			}
			runID := integrationString(body["run_id"])
			if !strings.HasPrefix(runID, "ingest_") {
				t.Fatalf("run_id = %q", runID)
			}

			runStatus, run, err := integrationJSONRequest(http.MethodGet,
				httpServer.URL+"/api/kb/documents/runs/"+runID, nil)
			if err != nil || runStatus != http.StatusOK {
				t.Fatalf("run status = %d err = %v body = %v", runStatus, err, run)
			}
			if integrationString(run["status"]) != "completed" {
				t.Fatalf("run = %v", run)
			}
			if integrationNumber(run["documents_seen"]) != 1 {
				t.Fatalf("documents_seen = %v", run["documents_seen"])
			}
			if testCase.chunks && integrationNumber(run["chunks_written"]) == 0 {
				t.Fatalf("expected chunks, run = %v", run)
			}
			if !testCase.chunks && integrationNumber(run["chunks_written"]) != 0 {
				t.Fatalf("expected no chunks, run = %v", run)
			}
		})
	}

	status, body, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/kb/documents/runs/does-not-exist", nil)
	if err != nil || status != http.StatusNotFound {
		t.Fatalf("unknown run: status = %d err = %v body = %v", status, err, body)
	}
}

func TestIntegrationUploadRejectsMissingField(t *testing.T) {
	httpServer := integrationServer(t)
	buffer := &bytes.Buffer{}
	writer := multipart.NewWriter(buffer)
	if err := writer.WriteField("other", "value"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, httpServer.URL+"/api/kb/documents", buffer)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", response.StatusCode)
	}
}

func TestIntegrationUploadTenMegabyteTextIngestion(t *testing.T) {
	httpServer := integrationServer(t)
	line := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 20) + "\n"
	target := 10 << 20
	content := []byte(strings.Repeat(line, target/len(line)+1)[:target])

	status, body, err := integrationUploadFile(httpServer.URL, "large.txt", content)
	if err != nil || status != http.StatusOK {
		t.Fatalf("upload: status = %d err = %v body = %v", status, err, body)
	}
	runID := integrationString(body["run_id"])
	_, run, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/kb/documents/runs/"+runID, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if integrationString(run["status"]) != "completed" {
		t.Fatalf("run = %v", run)
	}
	if integrationNumber(run["chunks_written"]) == 0 {
		t.Fatalf("expected chunks for 10MB text, run = %v", run)
	}

	status, documents, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/kb/documents", nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("documents: status = %d err = %v", status, err)
	}
	if integrationNumber(documents["total_chunks"]) == 0 {
		t.Fatalf("documents = %v", documents)
	}
	items, _ := documents["documents"].([]any)
	if len(items) == 0 {
		t.Fatalf("documents = %v", documents)
	}
	first, _ := items[0].(map[string]any)
	if integrationString(first["source_uri"]) != "large.txt" {
		t.Fatalf("document = %v", first)
	}
}

func TestIntegrationUploadFiftyMegabyteFileDoesNotCrash(t *testing.T) {
	httpServer := integrationServer(t)
	// A .pdf payload without a "stream" marker is accepted and parsed to no text,
	// so this exercises the multipart/read path without 100k chunk inserts.
	content := bytes.Repeat([]byte("not-a-pdf "), (50<<20)/10+1)[:50<<20]
	status, body, err := integrationUploadFile(httpServer.URL, "huge.pdf", content)
	if err != nil || status != http.StatusOK {
		t.Fatalf("upload: status = %d err = %v body = %v", status, err, body)
	}
	runID := integrationString(body["run_id"])
	_, run, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/kb/documents/runs/"+runID, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if integrationString(run["status"]) != "failed" {
		t.Fatalf("run = %v", run)
	}
}

func TestIntegrationUploadFailureIsRecorded(t *testing.T) {
	httpServer := integrationServer(t)
	// Invalid docx (not a zip archive) fails during loading but the upload
	// endpoint still acknowledges the run.
	status, body, err := integrationUploadFile(httpServer.URL, "broken.docx", []byte("not a zip archive"))
	if err != nil || status != http.StatusOK {
		t.Fatalf("upload: status = %d err = %v body = %v", status, err, body)
	}
	runID := integrationString(body["run_id"])
	_, run, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/kb/documents/runs/"+runID, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if integrationString(run["status"]) != "failed" {
		t.Fatalf("run = %v", run)
	}
	if integrationString(run["error_message"]) == "" {
		t.Fatalf("expected error message, run = %v", run)
	}
}

func TestIntegrationIngestionRunRegistry(t *testing.T) {
	runtime, _, _, _ := newRuntime(t)
	run, err := runtime.RAG.Catalog.StartIngestionRun("default", "progress.txt")
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	if run.Status != "processing" || run.RunID == "" {
		t.Fatalf("run = %+v", run)
	}
	metadata := map[string]any{
		"progress_stage": "completed", "progress_pct": 100,
		"progress_message": "Done", "duration_ms": 12.5,
	}
	if err := runtime.RAG.Catalog.FinishIngestionRun(run.RunID, "completed", "", 1, 7, metadata); err != nil {
		t.Fatalf("finish run: %v", err)
	}
	stored, err := runtime.RAG.Catalog.GetIngestionRun(run.RunID)
	if err != nil || stored == nil {
		t.Fatalf("get run: %v %v", stored, err)
	}
	if stored.Status != "completed" || stored.DocumentsSeen != 1 || stored.ChunksWritten != 7 {
		t.Fatalf("stored run = %+v", stored)
	}
	if stored.Metadata["progress_stage"] != "completed" || integrationNumber(stored.Metadata["progress_pct"]) != 100 {
		t.Fatalf("metadata = %v", stored.Metadata)
	}
	runs, err := runtime.RAG.Catalog.ListIngestionRuns("", 10)
	if err != nil || len(runs) == 0 {
		t.Fatalf("list runs: %v %v", runs, err)
	}
	found := false
	for _, candidate := range runs {
		if candidate.RunID == run.RunID {
			found = true
		}
	}
	if !found {
		t.Fatalf("run %s missing from %+v", run.RunID, runs)
	}
}
