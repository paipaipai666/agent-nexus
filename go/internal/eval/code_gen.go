package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type ProblemSample struct {
	TraceID        string   `json:"trace_id"`
	Question       string   `json:"question"`
	ExpectedAnswer string   `json:"expected_answer"`
	Language       string   `json:"language"`
	TestCases      []string `json:"test_cases"`
}

type CodeGenResult struct {
	TraceID    string  `json:"trace_id"`
	Passed     int     `json:"passed"`
	Failed     int     `json:"failed"`
	Error      string  `json:"error"`
	DurationMS float64 `json:"duration_ms"`
}

func (r CodeGenResult) Total() int { return r.Passed + r.Failed }
func (r CodeGenResult) Score() float64 {
	if r.Total() == 0 {
		return 0
	}
	return float64(r.Passed) / float64(r.Total())
}

type HumanEvalReport struct {
	TotalProblems int             `json:"total_problems"`
	Results       []CodeGenResult `json:"results"`
}

func (r HumanEvalReport) PassAt1() float64 {
	if r.TotalProblems == 0 {
		return 0
	}
	passed := 0
	for _, result := range r.Results {
		if result.Failed == 0 && result.Error == "" {
			passed++
		}
	}
	return float64(passed) / float64(r.TotalProblems)
}

func (r HumanEvalReport) AvgScore() float64 {
	if len(r.Results) == 0 {
		return 0
	}
	total := 0.0
	for _, result := range r.Results {
		total += result.Score()
	}
	return total / float64(len(r.Results))
}

func (r HumanEvalReport) Summary() string {
	return fmt.Sprintf("HumanEval: %d problems | pass@1: %.1f%% | avg score: %.1f%%",
		r.TotalProblems, r.PassAt1()*100, r.AvgScore()*100)
}

type HumanEvalEvaluator struct {
	TimeoutSeconds int
}

func (e HumanEvalEvaluator) LoadDataset(path string) ([]ProblemSample, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	samples := []ProblemSample{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var sample ProblemSample
		if err := json.Unmarshal([]byte(line), &sample); err != nil {
			return nil, err
		}
		if sample.Language == "" {
			sample.Language = "python"
		}
		samples = append(samples, sample)
	}
	return samples, nil
}

func StripMarkdownFences(code string) string {
	trimmed := strings.TrimSpace(code)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "```") {
		lines = lines[1:]
	}
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func (e HumanEvalEvaluator) Evaluate(candidateCode string, testCases []string, language string, timeout int) CodeGenResult {
	if language != "" && language != "python" {
		return CodeGenResult{Error: "unsupported language: " + language}
	}
	if len(testCases) == 0 {
		return CodeGenResult{}
	}
	if timeout <= 0 {
		timeout = 30
	}
	code := StripMarkdownFences(candidateCode)
	started := time.Now()
	passed, failed := 0, 0
	errorText := ""
	for _, testCase := range testCases {
		script := code + "\n\n" + testCase
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
		command := exec.CommandContext(ctx, pythonBinary(), "-c", script)
		output, err := command.CombinedOutput()
		cancel()
		if err == nil {
			passed++
			continue
		}
		failed++
		if errorText == "" {
			if ctx.Err() == context.DeadlineExceeded {
				errorText = fmt.Sprintf("timeout after %ds", timeout)
			} else {
				errorText = strings.TrimSpace(string(output))
				if errorText == "" && err != nil {
					errorText = err.Error()
				}
			}
		}
	}
	if len(errorText) > 500 {
		errorText = errorText[:500]
	}
	return CodeGenResult{
		Passed: passed, Failed: failed, Error: errorText,
		DurationMS: float64(time.Since(started).Microseconds()) / 1000,
	}
}

func (e HumanEvalEvaluator) EvaluateAll(datasetPath string, solutions map[string]string) (HumanEvalReport, error) {
	samples, err := e.LoadDataset(datasetPath)
	if err != nil {
		return HumanEvalReport{}, err
	}
	report := HumanEvalReport{TotalProblems: len(samples)}
	for _, sample := range samples {
		code := solutions[sample.TraceID]
		if code == "" {
			report.Results = append(report.Results, CodeGenResult{TraceID: sample.TraceID, Error: "no solution provided"})
			continue
		}
		result := e.Evaluate(code, sample.TestCases, sample.Language, e.TimeoutSeconds)
		result.TraceID = sample.TraceID
		report.Results = append(report.Results, result)
	}
	return report, nil
}

type SWEBenchReport struct {
	TotalProblems int      `json:"total_problems"`
	Resolved      int      `json:"resolved"`
	Unresolved    []string `json:"unresolved"`
}

func (r SWEBenchReport) ResolveRate() float64 {
	if r.TotalProblems == 0 {
		return 0
	}
	return float64(r.Resolved) / float64(r.TotalProblems)
}

func (r SWEBenchReport) Summary() string {
	return fmt.Sprintf("SWE-bench: %d issues | resolve rate: %.1f%% | unresolved: %d",
		r.TotalProblems, r.ResolveRate()*100, len(r.Unresolved))
}

type SWEBenchEvaluator struct {
	Inner HumanEvalEvaluator
}

func (e SWEBenchEvaluator) EvaluateAll(datasetPath string, patches map[string]string) (SWEBenchReport, error) {
	inner, err := e.Inner.EvaluateAll(datasetPath, patches)
	if err != nil {
		return SWEBenchReport{}, err
	}
	report := SWEBenchReport{TotalProblems: inner.TotalProblems}
	for _, result := range inner.Results {
		if result.Failed == 0 && result.Error == "" {
			report.Resolved++
		} else {
			report.Unresolved = append(report.Unresolved, result.TraceID)
		}
	}
	return report, nil
}

func ResolveDatasetPath(path, fallback string) string {
	if path != "" {
		return path
	}
	executable, err := os.Executable()
	if err == nil {
		candidate := filepath.Join(filepath.Dir(executable), fallback)
		if _, statErr := os.Stat(candidate); statErr == nil {
			return candidate
		}
	}
	return fallback
}
