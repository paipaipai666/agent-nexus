package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/eval"
)

// Ports tests/unit/test_cli_stats.py cache-hit cases plus the Go eval stats /
// eval commands. The correlation and formatting helpers from
// test_cli_eval_stats.py and test_cli_eval_common.py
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
}
