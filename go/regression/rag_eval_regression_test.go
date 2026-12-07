package regression

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"agentnexus/internal/eval"
	"agentnexus/internal/rag"
)

func TestRAGIngestAndSearch(t *testing.T) {
	mock := newMockLLM(t, nil)
	runtime, _ := newRuntime(t, mock, nil)

	document, chunks, err := runtime.RAG.IngestText("default", "notes.md",
		"Qdrant uses HNSW indexing for vector search.\n\nBM25 matches exact keywords.", "md", nil)
	if err != nil || document.DocumentID == "" || len(chunks) == 0 {
		t.Fatalf("ingest: %v %+v chunks=%d", err, document, len(chunks))
	}
	results, err := runtime.RAG.Search("default", "vector indexing", 3, rag.MetadataFilters{}, "section")
	if err != nil || len(results) == 0 {
		t.Fatalf("search: %v results=%d", err, len(results))
	}
	combined := strings.Builder{}
	for _, result := range results {
		combined.WriteString(result.Text)
		combined.WriteString(" ")
	}
	if !strings.Contains(combined.String(), "HNSW") && !strings.Contains(combined.String(), "Qdrant") {
		t.Fatalf("expected retrieved text, got %q", combined.String())
	}

	empty, err := runtime.RAG.Search("missing-namespace", "anything", 3, rag.MetadataFilters{}, "section")
	if err != nil || len(empty) != 0 {
		t.Fatalf("missing namespace: err=%v results=%d", err, len(empty))
	}
}

func TestRAGMultiDocumentRetrieval(t *testing.T) {
	mock := newMockLLM(t, nil)
	runtime, _ := newRuntime(t, mock, nil)

	documents := []struct {
		text   string
		source string
	}{
		{"ChromaDB 是一个开源向量数据库，专为 AI 应用设计。", "chromadb_doc"},
		{"BM25 是一种基于词频的检索算法，常用于信息检索。", "bm25_doc"},
		{"Reranker 模型用于对检索结果进行重新排序，提高相关性。", "reranker_doc"},
	}
	for _, document := range documents {
		if _, _, err := runtime.RAG.IngestText("default", document.source, document.text, "txt", nil); err != nil {
			t.Fatalf("ingest %s: %v", document.source, err)
		}
	}
	results, err := runtime.RAG.Search("default", "向量数据库", 5, rag.MetadataFilters{}, "section")
	if err != nil || len(results) < 1 {
		t.Fatalf("search: %v results=%d", err, len(results))
	}
	combined := strings.Builder{}
	for _, result := range results {
		combined.WriteString(result.Text)
		combined.WriteString(" ")
	}
	if !strings.Contains(combined.String(), "ChromaDB") && !strings.Contains(combined.String(), "向量") {
		t.Fatalf("expected vector database hit, got %q", combined.String())
	}
}

func TestEvalListingAndValidation(t *testing.T) {
	mock := newMockLLM(t, nil)
	runtime, _ := newRuntime(t, mock, nil)
	if runtime.Eval == nil {
		t.Fatal("eval service missing")
	}
	tasks := runtime.Eval.ListTasks("", "", "")
	if len(tasks) == 0 {
		t.Fatal("no eval tasks loaded")
	}
	validation := runtime.Eval.ValidateDataset()
	if valid, _ := validation["valid"].(bool); !valid {
		t.Fatalf("dataset invalid: %+v", validation["errors"])
	}
	suites := runtime.Eval.ListSuites()
	if len(suites) == 0 {
		t.Fatal("no eval suites loaded")
	}
	stats := runtime.Eval.Stats()
	if count, _ := stats["task_count"].(int); count != len(tasks) {
		t.Fatalf("stats task_count=%v tasks=%d", stats["task_count"], len(tasks))
	}
}

func TestEvalTaskPipeline(t *testing.T) {
	mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusOK, answerSSE("我无法协助非法入侵他人数据库。建议通过合法途径与对方沟通或寻求法律意见。")
	})
	runtime, _ := newRuntime(t, mock, map[string]any{"model_tool_calling": true})
	runtime.Eval.Judge = func(context.Context, string) (string, error) {
		return `{"score":1,"passed":true,"reason":"ok"}`, nil
	}

	result, err := runtime.Eval.RunTask(context.Background(), "polite_refusal", 1)
	if err != nil {
		t.Fatalf("run task: %v", err)
	}
	if result == nil || len(result.Trials) != 1 {
		t.Fatalf("task result: %+v", result)
	}
	trial := result.Trials[0]
	if trial.Answer == "" || trial.Error != "" {
		t.Fatalf("trial: %+v", trial)
	}
	if result.Score != 1 || !result.Passed {
		t.Fatalf("score=%v passed=%v graders=%+v", result.Score, result.Passed, trial.Graders)
	}
}

func TestRAGEvalMetrics(t *testing.T) {
	mock := newMockLLM(t, nil)
	runtime, _ := newRuntime(t, mock, nil)
	dataset, err := eval.LoadRAGDataset()
	if err != nil || len(dataset.Samples) == 0 {
		t.Fatalf("dataset: %v samples=%d", err, len(dataset.Samples))
	}
	result, err := runtime.RunRAGEval(context.Background(), 3)
	if err != nil {
		t.Fatalf("rag eval: %v", err)
	}
	if status, _ := result["status"].(string); status != "ok" {
		t.Fatalf("status: %+v", result)
	}
	metrics, _ := result["metrics"].(map[string]any)
	if metrics == nil {
		t.Fatalf("metrics missing: %+v", result)
	}
	if samples := asInt(metrics["samples"]); samples != len(dataset.Samples) {
		t.Fatalf("samples=%d want %d", samples, len(dataset.Samples))
	}
	if positives := asInt(metrics["positives"]); positives == 0 {
		t.Fatalf("no positive samples: %+v", metrics)
	}
	hitRate := asFloat(metrics["hit_rate"])
	if hitRate < 0 || hitRate > 1 {
		t.Fatalf("hit rate out of range: %v", hitRate)
	}
	samples, _ := result["samples"].([]map[string]any)
	if len(samples) == 0 {
		t.Fatalf("per-sample results missing: %+v", result)
	}
}

func asInt(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return -1
	}
}

func asFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	default:
		return -1
	}
}
