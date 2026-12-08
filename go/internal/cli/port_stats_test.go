package cli

import (
	"agentnexus/internal/eval"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Ports tests/unit/test_cli_stats.py cache-hit cases plus the Go eval stats /
// benchmark commands. The correlation, formatting, and gate helpers from
// test_cli_eval_stats.py, test_cli_eval_common.py and test_benchmark_gate.py
// have no Go counterpart yet, so they skip with the exact gap.

func TestStatsCacheHitSectionPort(t *testing.T) {
	home := setHome(t)
	now := nowSeconds()
	appendSpanFile(t, filepath.Join(home, "traces"), "test.jsonl",
		traceSpan("tr-001", "sp-001", "", "task", now-10, 100,
			map[string]any{"model": "deepseek-v4-flash", "input_tokens": 1000, "output_tokens": 50}),
		traceSpan("tr-001", "sp-002", "sp-001", "llm", now-5, 50,
			map[string]any{
				"model": "deepseek-v4-flash", "input_tokens": 1000, "output_tokens": 50,
				"cache_hit_tokens": 800, "cache_miss_tokens": 200, "cache_hit_rate": 0.8,
			}))

	out, err := runCLI(t, "stats")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	for _, needle := range []string{"Prompt cache hit rate: 80.0%", "Cache hit tokens: 800 / 1000"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("output missing %q:\n%s", needle, out)
		}
	}
}

func TestStatsNoCacheSectionPort(t *testing.T) {
	home := setHome(t)
	now := nowSeconds()
	appendSpanFile(t, filepath.Join(home, "traces"), "test.jsonl",
		traceSpan("tr-001", "sp-001", "", "task", now-10, 100, map[string]any{"model": "deepseek-v4-flash"}),
		traceSpan("tr-001", "sp-002", "sp-001", "llm", now-5, 50,
			map[string]any{"model": "deepseek-v4-flash", "input_tokens": 100, "output_tokens": 50}))

	out, err := runCLI(t, "stats")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if !strings.Contains(out, "Total tasks: 1") {
		t.Fatalf("stats did not run:\n%s", out)
	}
	for _, needle := range []string{"Prompt cache hit rate", "缓存命中率"} {
		if strings.Contains(out, needle) {
			t.Fatalf("output unexpectedly contains %q:\n%s", needle, out)
		}
	}
}

func TestEvalStatsCommandPort(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "eval", "stats")
	if err != nil {
		t.Fatalf("eval stats: %v", err)
	}
	var stats map[string]any
	if err := json.Unmarshal([]byte(out), &stats); err != nil {
		t.Fatalf("eval stats output is not JSON: %v\n%s", err, out)
	}
	if stats["report_count"] != float64(0) {
		t.Fatalf("report_count = %v, want 0", stats["report_count"])
	}
	for _, key := range []string{"task_count", "suite_count"} {
		value, ok := stats[key].(float64)
		if !ok || value <= 0 {
			t.Fatalf("%s = %v, want positive count", key, stats[key])
		}
	}
}

func writeBenchmarkFixtures(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"nfcorpus", "scifact", "arguana"} {
		directory := filepath.Join(root, "beir", name)
		if err := os.MkdirAll(filepath.Join(directory, "qrels"), 0o755); err != nil {
			t.Fatal(err)
		}
		corpus := `{"_id":"d1","title":"Alpha","text":"alpha document"}
{"_id":"d2","title":"Beta","text":"beta document"}
`
		queries := `{"_id":"q1","text":"alpha"}
`
		qrels := "query-id\tcorpus-id\tscore\nq1\td1\t1\n"
		for path, content := range map[string]string{
			filepath.Join(directory, "corpus.jsonl"):      corpus,
			filepath.Join(directory, "queries.jsonl"):     queries,
			filepath.Join(directory, "qrels", "test.tsv"): qrels,
			filepath.Join(directory, ".complete"):         "",
		} {
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

func TestEvalBenchmarkRunReportPort(t *testing.T) {
	home := setHome(t)
	t.Setenv("AGENTNEXUS_BENCHMARK_CACHE", writeBenchmarkFixtures(t))
	out, err := runCLI(t, "eval", "benchmark", "run", "beir-lite")
	if err != nil {
		t.Fatalf("eval benchmark run: %v", err)
	}
	var payload struct {
		Suite   string `json:"suite"`
		Kind    string `json:"kind"`
		Mode    string `json:"mode"`
		Results []struct {
			Dataset  string         `json:"dataset"`
			Mode     string         `json:"mode"`
			NQueries int            `json:"n_queries"`
			Metrics  map[string]any `json:"metrics"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("benchmark output is not JSON: %v\n%s", err, out)
	}
	if payload.Suite != "beir-lite" || payload.Kind != "retrieval-benchmark" || payload.Mode != "dense" {
		t.Fatalf("unexpected payload header: %+v", payload)
	}
	if len(payload.Results) != 3 {
		t.Fatalf("results = %+v, want three BEIR datasets", payload.Results)
	}
	for _, result := range payload.Results {
		if result.Dataset == "" || result.Mode != "dense" || result.NQueries == 0 {
			t.Fatalf("unexpected result row: %+v", result)
		}
		for _, metric := range []string{"hit_rate", "mrr", "ndcg@10"} {
			if _, ok := result.Metrics[metric]; !ok {
				t.Fatalf("metrics missing %q: %+v", metric, result.Metrics)
			}
		}
	}

	matches, err := filepath.Glob(filepath.Join(home, "traces", "evals", "benchmark-*.json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("benchmark report files = %v (err %v), want one", matches, err)
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var stored struct {
		Suite   string `json:"suite"`
		Kind    string `json:"kind"`
		Results []struct {
			Metrics map[string]any `json:"metrics"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("report is not JSON: %v", err)
	}
	if stored.Suite != "beir-lite" || stored.Kind != "retrieval-benchmark" || len(stored.Results) != 3 {
		t.Fatalf("unexpected stored report: %s", raw)
	}
	if stored.Results[0].Metrics["mrr"] != payload.Results[0].Metrics["mrr"] {
		t.Fatalf("stored mrr %v != printed mrr %v", stored.Results[0].Metrics["mrr"], payload.Results[0].Metrics["mrr"])
	}
}

func TestEvalBenchmarkRunUnknownSuitePort(t *testing.T) {
	setHome(t)
	if _, err := runCLI(t, "eval", "benchmark", "run", "does-not-exist"); err == nil {
		t.Fatal("unknown suite should fail")
	} else if !strings.Contains(err.Error(), "unknown benchmark suite") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEvalStatsCorrelationPort(t *testing.T) {
	first := []float64{1, 2, 3, 4, 5}
	second := []float64{2, 4, 6, 8, 10}
	rho, _ := eval.Spearman(first, second)
	if rho != 1 {
		t.Fatalf("spearman = %v", rho)
	}
	r, _ := eval.Pearson(first, second)
	if r != 1 {
		t.Fatalf("pearson = %v", r)
	}
	if rho, p := eval.Spearman([]float64{1, 2}, []float64{1, 2}); rho != 0 || p != 1 {
		t.Fatalf("short spearman = %v %v", rho, p)
	}
	if metrics := eval.ComputePassMetrics(5, 3); metrics["success_rate"] != 0.6 || metrics["pass_at_10"] != nil {
		t.Fatalf("pass metrics = %v", metrics)
	}
	if consistency := eval.TrialConsistency([]float64{1, 2, 3, 4}); consistency["mean"] != 2.5 {
		t.Fatalf("consistency = %v", consistency)
	}
	if saturation := eval.SaturationScore([]float64{1, 1}, nil); saturation["is_saturated"] != true {
		t.Fatalf("saturation = %v", saturation)
	}
}

func TestEvalCommonHelpersPort(t *testing.T) {
	if text := FormatCI(0.5, []float64{0.4, 0.6}); text != "0.500 [0.40-0.60]" {
		t.Fatalf("ci = %q", text)
	}
	if text := FormatCI(0.5, nil); text != "0.500" {
		t.Fatalf("ci nil = %q", text)
	}
	if text := FormatPct(0.625); text != "62.5%" {
		t.Fatalf("pct = %q", text)
	}
	if text := TextSetting(" value ", "default"); text != "value" {
		t.Fatalf("setting = %q", text)
	}
	if text := TextSetting("", "default"); text != "default" {
		t.Fatalf("setting fallback = %q", text)
	}
	if mode := EndpointMode("http://127.0.0.1:8080"); mode != "local" {
		t.Fatalf("local mode = %q", mode)
	}
	if mode := EndpointMode("https://api.example.com"); mode != "remote" {
		t.Fatalf("remote mode = %q", mode)
	}
	if mode := EndpointMode("not a url"); mode != "unknown" {
		t.Fatalf("invalid mode = %q", mode)
	}
	if device := DetectEmbeddingDevice(); device == "" {
		t.Fatal("empty embedding device")
	}
}

func TestLatestBenchmarkReportFiltersSuite(t *testing.T) {
	directory := t.TempDir()
	evals := filepath.Join(directory, "evals")
	if err := os.MkdirAll(evals, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, suite string) {
		payload := map[string]any{"suite": suite, "results": []any{}}
		raw, _ := json.Marshal(payload)
		if err := os.WriteFile(filepath.Join(evals, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("benchmark-20260101-000000.json", "beir-lite")
	write("benchmark-20260102-000000.json", "multihop")
	write("benchmark-20260103-000000.json", "beir-lite")
	path := latestBenchmarkReport(directory, "beir-lite")
	if filepath.Base(path) != "benchmark-20260103-000000.json" {
		t.Fatalf("latest = %s", path)
	}
	if missing := latestBenchmarkReport(directory, "unknown"); missing != "" {
		t.Fatalf("unknown suite = %s", missing)
	}
}
