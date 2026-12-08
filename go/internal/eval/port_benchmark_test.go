package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Ports tests/unit/test_benchmark_gate.py (suite naming) and the report
// baseline math exercised by the benchmark gate. The retrieval metric and
// dataset-loader suites have no Go implementation yet, so they skip with the
// exact gap.

func TestBenchmarkSuiteListPort(t *testing.T) {
	suites := ListBenchmarkSuites()
	if len(suites) == 0 {
		t.Fatal("ListBenchmarkSuites returned nothing")
	}
	byName := map[string]map[string]any{}
	for _, suite := range suites {
		name, _ := suite["name"].(string)
		if name == "" {
			t.Fatalf("suite without a name: %+v", suite)
		}
		if _, exists := byName[name]; exists {
			t.Fatalf("duplicate suite %q in %+v", name, suites)
		}
		byName[name] = suite
	}

	for name, wantDatasets := range map[string]int{"beir-lite": 3, "multihop": 1} {
		suite, ok := byName[name]
		if !ok {
			t.Fatalf("suite %q missing from %+v", name, suites)
		}
		datasets, _ := suite["datasets"].([]string)
		if len(datasets) != wantDatasets {
			t.Fatalf("suite %q datasets = %v, want %d", name, datasets, wantDatasets)
		}
		if description, _ := suite["description"].(string); description == "" {
			t.Fatalf("suite %q has no description", name)
		}
	}
}

func TestBenchmarkMetricsPort(t *testing.T) {
	docScores := map[string]int{"a": 3, "b": 2, "c": 0}
	ranking := []string{"a", "c", "b"}
	if value := NDCGAtK(ranking, docScores, 3); value <= 0 || value > 1 {
		t.Fatalf("ndcg = %v", value)
	}
	if value := NDCGAtK([]string{}, docScores, 10); value != 0 {
		t.Fatalf("empty ndcg = %v", value)
	}
	relevant := map[string]bool{"a": true, "b": true}
	if value := AveragePrecision([]string{"b", "x", "a"}, relevant); math.Abs(value-5.0/6.0) > 1e-9 {
		t.Fatalf("ap = %v", value)
	}
	if value := RecallAtK([]string{"a", "x"}, relevant, 2); value != 0.5 {
		t.Fatalf("recall = %v", value)
	}
	if value := PrecisionAtK([]string{"a", "x"}, relevant, 2); value != 0.5 {
		t.Fatalf("precision = %v", value)
	}
	if value := HitsAtK([]string{"x", "b"}, relevant, 2); value != 1 {
		t.Fatalf("hits = %v", value)
	}
	metrics, count := ScoreRankings(
		map[string][]string{"q1": {"a"}, "q2": {"x"}},
		map[string]map[string]int{"q1": {"a": 1}, "q2": {"b": 1}, "q3": {}},
		10, 1,
	)
	if count != 2 || metrics["ndcg@10"] != 0.5 || metrics["recall@1"] != 0.5 {
		t.Fatalf("metrics = %v count = %d", metrics, count)
	}
}

type benchmarkTestEncoder struct{}

func (benchmarkTestEncoder) Encode(text string, normalize bool) ([]float32, error) {
	lowered := strings.ToLower(text)
	first, second := float32(0), float32(0)
	if strings.Contains(lowered, "alpha") {
		first = 1
	}
	if strings.Contains(lowered, "beta") {
		second = 1
	}
	if normalize && (first != 0 || second != 0) {
		return []float32{first, second}, nil
	}
	return []float32{first, second}, nil
}

func TestBenchmarkRunnerPort(t *testing.T) {
	data := BenchmarkData{
		Suite: "beir", Dataset: "fixture",
		Docs: []BenchmarkDoc{
			{DocID: "d1", Title: "Alpha", Text: "alpha document"},
			{DocID: "d2", Title: "Beta", Text: "beta document"},
		},
		Queries: []BenchmarkQuery{{QueryID: "q1", Text: "alpha"}},
		Qrels:   map[string]map[string]int{"q1": {"d1": 1}},
	}
	for _, mode := range []string{"dense", "hybrid"} {
		result, err := RunBenchmarkRetrieval(data, benchmarkTestEncoder{}, mode, 10, 10, "fixture-model")
		if err != nil {
			t.Fatalf("%s benchmark: %v", mode, err)
		}
		if result.Dataset != "fixture" || result.NDocs != 2 || result.NQueriesWithRels != 1 {
			t.Fatalf("%s result = %+v", mode, result)
		}
		if result.Metrics["ndcg@10"] != 1 || result.Metrics["map"] != 1 {
			t.Fatalf("%s metrics = %v", mode, result.Metrics)
		}
	}
	index := NewBenchmarkIndex(data, benchmarkTestEncoder{})
	if err := index.Build(); err != nil {
		t.Fatalf("build: %v", err)
	}
	ranked, err := index.RetrieveAll([]string{"alpha"}, "dense", 1)
	if err != nil || len(ranked) != 1 || len(ranked[0]) != 1 || ranked[0][0] != "d1" {
		t.Fatalf("ranked = %v err=%v", ranked, err)
	}
	if _, err := index.RetrieveAll([]string{"alpha"}, "unknown", 1); err == nil {
		t.Fatal("unknown mode accepted")
	}
	if contexts := index.ContextsFor([]string{"d1"}); len(contexts) != 1 || !strings.Contains(contexts[0], "alpha") {
		t.Fatalf("contexts = %v", contexts)
	}
}

func TestBenchmarkBEIRPort(t *testing.T) {
	suites := BenchmarkSuites()
	beir := suites["beir-lite"]
	if beir.Name != "beir-lite" || len(beir.Datasets) != 3 || beir.Datasets[0].Display != "NFCorpus" {
		t.Fatalf("suite = %+v", beir)
	}
	if beir.Datasets[0].BEIR == nil || beir.Datasets[0].BEIR.Name != "nfcorpus" {
		t.Fatalf("spec = %+v", beir.Datasets[0])
	}
	multihop := suites["multihop"]
	if len(multihop.Datasets) != 1 || multihop.Datasets[0].Loader != "multihop" {
		t.Fatalf("multihop = %+v", multihop)
	}
}

func TestBenchmarkRGBPort(t *testing.T) {
	query := RGBQuery{
		QueryID: "1", Query: "question", Language: "en",
		Positive: []string{"p1", "p2"}, Negative: []string{"n1", "n2"},
		AnswerGroups: [][]string{{"answer"}},
	}
	docs := query.BuildCorpus(5, 13)
	if len(docs) != 4 || len(query.SampledLabels) != 4 {
		t.Fatalf("docs = %v labels=%v", docs, query.SampledLabels)
	}
	system, user := RGBGenerationPrompt(query, docs, false)
	if !strings.Contains(system, "accurate and reliable") || !strings.Contains(user, "question") {
		t.Fatalf("prompt = %q %q", system, user)
	}
	limiter, err := NewRateLimiter(60000)
	if err != nil {
		t.Fatalf("limiter: %v", err)
	}
	attempts := 0
	result := CallWithRetry(func() (string, error) {
		attempts++
		if attempts < 2 {
			return "", errors.New("transient")
		}
		return "ok", nil
	}, limiter, 3, 0, true)
	if result != "ok" || attempts != 2 {
		t.Fatalf("result=%q attempts=%d", result, attempts)
	}
	if _, err := NewRateLimiter(0); err == nil {
		t.Fatal("zero rate accepted")
	}
}

func TestCompareWithBaselinePort(t *testing.T) {
	service := NewService(t.TempDir(), nil, nil)

	t.Run("missing baseline", func(t *testing.T) {
		result := service.CompareWithBaseline("missing", SuiteResult{Metrics: map[string]any{"pass_rate": 0.9}})
		if result["baseline_exists"] != false || result["regression"] != false {
			t.Fatalf("missing baseline result = %+v", result)
		}
	})

	t.Run("delta math and regression flag", func(t *testing.T) {
		baseline := SuiteResult{SuiteName: "multihop", Metrics: map[string]any{
			"pass_rate": 0.9, "ndcg@10": 0.5,
		}}
		if _, err := service.SaveBaseline("multihop", baseline); err != nil {
			t.Fatalf("save baseline: %v", err)
		}
		current := SuiteResult{SuiteName: "multihop", Metrics: map[string]any{
			"pass_rate": 0.75, "ndcg@10": 0.625, "label": "ignored",
		}}
		result := service.CompareWithBaseline("multihop", current)
		if result["baseline_exists"] != true {
			t.Fatalf("baseline not found: %+v", result)
		}
		if result["regression"] != true {
			t.Fatalf("pass_rate drop 0.15 should regress: %+v", result)
		}
		delta, _ := result["delta"].(map[string]any)
		assertBaselineDiff(t, delta, "pass_rate", -0.15)
		assertBaselineDiff(t, delta, "ndcg@10", 0.125)
		if _, exists := delta["label"]; exists {
			t.Fatalf("non-numeric metric leaked into delta: %+v", delta)
		}
	})

	t.Run("exactly max regression is not flagged", func(t *testing.T) {
		baseline := SuiteResult{SuiteName: "boundary", Metrics: map[string]any{"pass_rate": 0.9}}
		if _, err := service.SaveBaseline("boundary", baseline); err != nil {
			t.Fatalf("save baseline: %v", err)
		}
		result := service.CompareWithBaseline("boundary", SuiteResult{Metrics: map[string]any{"pass_rate": 0.8}})
		if result["regression"] != false {
			t.Fatalf("pass_rate drop 0.1 must not regress (strict < -0.1): %+v", result)
		}
	})

	t.Run("non-numeric baseline value is skipped", func(t *testing.T) {
		baseline := SuiteResult{SuiteName: "stringy", Metrics: map[string]any{"pass_rate": "not-a-number"}}
		if _, err := service.SaveBaseline("stringy", baseline); err != nil {
			t.Fatalf("save baseline: %v", err)
		}
		result := service.CompareWithBaseline("stringy", SuiteResult{Metrics: map[string]any{"pass_rate": 0.5}})
		if result["regression"] != false {
			t.Fatalf("unparsable baseline must not regress: %+v", result)
		}
		if delta, _ := result["delta"].(map[string]any); len(delta) != 0 {
			t.Fatalf("unparsable baseline produced delta: %+v", delta)
		}
	})
}

func TestEvalStatsReportMathPort(t *testing.T) {
	service := NewService(t.TempDir(), nil, nil)
	if err := os.MkdirAll(service.reportsDir(), 0o755); err != nil {
		t.Fatalf("mkdir reports: %v", err)
	}
	for index, passRate := range []float64{0.5, 0.75} {
		raw, err := json.Marshal(map[string]any{"metrics": map[string]any{"pass_rate": passRate}})
		if err != nil {
			t.Fatalf("marshal report: %v", err)
		}
		name := filepath.Join(service.reportsDir(), fmt.Sprintf("eval_report_2026010%d_000000_suite.json", index+1))
		if err := os.WriteFile(name, raw, 0o644); err != nil {
			t.Fatalf("write report: %v", err)
		}
	}

	stats := service.Stats()
	if stats["report_count"] != 2 {
		t.Fatalf("report_count = %v, want 2", stats["report_count"])
	}
	if stats["avg_pass_rate"] != 0.625 {
		t.Fatalf("avg_pass_rate = %v, want 0.625", stats["avg_pass_rate"])
	}
	if stats["task_count"] != len(service.ListTasks("", "", "")) {
		t.Fatalf("task_count = %v, want %d", stats["task_count"], len(service.ListTasks("", "", "")))
	}
	if stats["suite_count"] != len(service.ListSuites()) {
		t.Fatalf("suite_count = %v, want %d", stats["suite_count"], len(service.ListSuites()))
	}
}

func assertBaselineDiff(t *testing.T, delta map[string]any, metric string, want float64) {
	t.Helper()
	entry, ok := delta[metric].(map[string]any)
	if !ok {
		t.Fatalf("delta for %q missing: %+v", metric, delta)
	}
	if entry["diff"] != want {
		t.Fatalf("delta[%q].diff = %v, want %v", metric, entry["diff"], want)
	}
}
