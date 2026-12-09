package eval

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHumanEvalEvaluatorPort(t *testing.T) {
	if _, err := exec.LookPath(pythonBinary()); err != nil {
		t.Skip("python unavailable")
	}
	directory := t.TempDir()
	dataset := filepath.Join(directory, "humaneval.jsonl")
	line := `{"trace_id":"p1","question":"add","expected_answer":"","language":"python","test_cases":["assert add(1, 2) == 3"]}`
	if err := os.WriteFile(dataset, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	evaluator := HumanEvalEvaluator{TimeoutSeconds: 60}
	samples, err := evaluator.LoadDataset(dataset)
	if err != nil || len(samples) != 1 {
		t.Fatalf("samples = %+v err=%v", samples, err)
	}
	report, err := evaluator.EvaluateAll(dataset, map[string]string{
		"p1": "```python\ndef add(a, b):\n    return a + b\n```",
	})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if report.TotalProblems != 1 || report.PassAt1() != 1 || report.AvgScore() != 1 {
		t.Fatalf("report = %+v pass=%v score=%v", report, report.PassAt1(), report.AvgScore())
	}
	if !strings.Contains(report.Summary(), "pass@1: 100.0%") {
		t.Fatalf("summary = %q", report.Summary())
	}
	failing, _ := evaluator.EvaluateAll(dataset, map[string]string{"p1": "def add(a, b):\n    return a - b\n"})
	if failing.PassAt1() != 0 || len(failing.Results) != 1 || failing.Results[0].Error == "" {
		t.Fatalf("failing report = %+v", failing)
	}
	if result := evaluator.Evaluate("x", []string{"pass"}, "rust", 1); !strings.Contains(result.Error, "unsupported") {
		t.Fatalf("unsupported = %+v", result)
	}
	if result := evaluator.Evaluate("", nil, "python", 1); result.Total() != 0 {
		t.Fatalf("empty tests = %+v", result)
	}
	if StripMarkdownFences("```\ncode\n```") != "code" {
		t.Fatal("fence stripping failed")
	}
}

func TestSWEBenchEvaluatorPort(t *testing.T) {
	if _, err := exec.LookPath(pythonBinary()); err != nil {
		t.Skip("python unavailable")
	}
	directory := t.TempDir()
	dataset := filepath.Join(directory, "swebench.jsonl")
	line := `{"trace_id":"i1","question":"fix","language":"python","test_cases":["assert fix() == 1"]}`
	if err := os.WriteFile(dataset, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	evaluator := SWEBenchEvaluator{Inner: HumanEvalEvaluator{TimeoutSeconds: 10}}
	report, err := evaluator.EvaluateAll(dataset, map[string]string{"i1": "def fix():\n    return 1\n"})
	if err != nil || report.TotalProblems != 1 || report.Resolved != 1 || report.ResolveRate() != 1 {
		t.Fatalf("report = %+v err=%v", report, err)
	}
	if !strings.Contains(report.Summary(), "resolve rate: 100.0%") {
		t.Fatalf("summary = %q", report.Summary())
	}
}
