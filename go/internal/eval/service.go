package eval

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

//go:embed all:tasks
var taskFiles embed.FS

type Grader struct {
	Type          string           `yaml:"type" json:"type"`
	Name          string           `yaml:"name" json:"name"`
	Weight        float64          `yaml:"weight" json:"weight"`
	Threshold     *float64         `yaml:"threshold" json:"threshold"`
	Rubric        string           `yaml:"rubric" json:"rubric"`
	Assertions    []string         `yaml:"assertions" json:"assertions"`
	RequiredTools []map[string]any `yaml:"required_tools" json:"required_tools"`
	Commands      []string         `yaml:"commands" json:"commands"`
	TestFiles     []string         `yaml:"test_files" json:"test_files"`
	MaxTurns      *int             `yaml:"max_turns" json:"max_turns"`
	MaxTokens     *int             `yaml:"max_tokens" json:"max_tokens"`
	Required      bool             `yaml:"required" json:"required"`
}

type Task struct {
	ID                string         `yaml:"id" json:"id"`
	Description       string         `yaml:"description" json:"description"`
	Category          string         `yaml:"category" json:"category"`
	Difficulty        string         `yaml:"difficulty" json:"difficulty"`
	EvalType          string         `yaml:"eval_type" json:"eval_type"`
	Input             map[string]any `yaml:"input" json:"input"`
	Graders           []Grader       `yaml:"graders" json:"graders"`
	ReferenceSolution string         `yaml:"reference_solution" json:"reference_solution"`
	Environment       map[string]any `yaml:"environment" json:"environment"`
	Tags              []string       `yaml:"tags" json:"tags"`
	MaxTurns          *int           `yaml:"max_turns" json:"max_turns"`
	TimeoutSec        int            `yaml:"timeout_sec" json:"timeout_sec"`
	Path              string         `yaml:"-" json:"path"`
}

type Suite struct {
	Name        string         `yaml:"name" json:"name"`
	EvalType    string         `yaml:"eval_type" json:"eval_type"`
	Description string         `yaml:"description" json:"description"`
	Tags        []string       `yaml:"tags" json:"tags"`
	Version     string         `yaml:"version" json:"version"`
	TaskIDs     []string       `yaml:"task_ids" json:"task_ids"`
	Thresholds  map[string]any `yaml:"thresholds" json:"thresholds"`
	Path        string         `yaml:"-" json:"path"`
}

type RunResult struct {
	Answer       string
	ToolCalls    []string
	Steps        int
	InputTokens  int
	OutputTokens int
	DurationMS   float64
	Error        string
}

type Runner func(ctx context.Context, prompt string, tools []string) RunResult

type Judge func(ctx context.Context, prompt string) (string, error)

type Service struct {
	mu        sync.Mutex
	TracesDir string
	Runner    Runner
	Judge     Judge
	tasks     []Task
	suites    []Suite
	byID      map[string]Task
}

func NewService(tracesDir string, runner Runner, judge Judge) *Service {
	service := &Service{TracesDir: tracesDir, Runner: runner, Judge: judge, byID: map[string]Task{}}
	service.load()
	return service
}

func (s *Service) load() {
	s.tasks = []Task{}
	s.suites = []Suite{}
	s.byID = map[string]Task{}
	_ = fs.WalkDir(taskFiles, "tasks", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			return nil
		}
		raw, err := taskFiles.ReadFile(path)
		if err != nil {
			return nil
		}
		if entry.Name() == "_suite.yaml" || strings.HasSuffix(entry.Name(), "_suite.yaml") {
			var suite Suite
			if yaml.Unmarshal(raw, &suite) == nil && suite.Name != "" {
				suite.Path = path
				s.suites = append(s.suites, suite)
			}
			return nil
		}
		var task Task
		if yaml.Unmarshal(raw, &task) != nil || task.ID == "" {
			return nil
		}
		task.Path = path
		if task.TimeoutSec == 0 {
			task.TimeoutSec = 120
		}
		for index := range task.Graders {
			if task.Graders[index].Name == "" {
				task.Graders[index].Name = task.Graders[index].Type
			}
			if task.Graders[index].Weight == 0 {
				task.Graders[index].Weight = 1
			}
		}
		s.tasks = append(s.tasks, task)
		s.byID[task.ID] = task
		return nil
	})
	sort.Slice(s.tasks, func(i, j int) bool { return s.tasks[i].ID < s.tasks[j].ID })
	sort.Slice(s.suites, func(i, j int) bool { return s.suites[i].Name < s.suites[j].Name })
}

func (s *Service) ListTasks(category, difficulty, evalType string) []map[string]any {
	out := []map[string]any{}
	for _, task := range s.tasks {
		if category != "" && task.Category != category {
			continue
		}
		if difficulty != "" && task.Difficulty != difficulty {
			continue
		}
		if evalType != "" && task.EvalType != evalType {
			continue
		}
		out = append(out, map[string]any{
			"id": task.ID, "description": task.Description, "category": task.Category,
			"difficulty": task.Difficulty, "eval_type": task.EvalType,
			"tags": task.Tags, "grader_count": len(task.Graders),
		})
	}
	return out
}

func (s *Service) GetTask(taskID string) *Task {
	task, ok := s.byID[taskID]
	if !ok {
		return nil
	}
	return &task
}

func (s *Service) ValidateDataset() map[string]any {
	errors := []string{}
	seen := map[string]bool{}
	for _, task := range s.tasks {
		if task.ID == "" {
			errors = append(errors, "task missing id")
		}
		if seen[task.ID] {
			errors = append(errors, "duplicate task id: "+task.ID)
		}
		seen[task.ID] = true
		if len(task.Graders) == 0 {
			errors = append(errors, task.ID+": no graders")
		}
		for _, grader := range task.Graders {
			if grader.Weight < 0 {
				errors = append(errors, task.ID+": negative grader weight")
			}
		}
	}
	byCategory := map[string]int{}
	byDifficulty := map[string]int{}
	byType := map[string]int{}
	for _, task := range s.tasks {
		byCategory[task.Category]++
		byDifficulty[task.Difficulty]++
		byType[task.EvalType]++
	}
	return map[string]any{
		"valid": len(errors) == 0, "errors": errors,
		"stats": map[string]any{
			"total": len(s.tasks), "suites": len(s.suites),
			"by_category": byCategory, "by_difficulty": byDifficulty, "by_type": byType,
		},
	}
}

func (s *Service) ListSuites() []map[string]any {
	out := []map[string]any{}
	for _, suite := range s.suites {
		out = append(out, map[string]any{
			"name": suite.Name, "eval_type": suite.EvalType, "description": suite.Description,
			"task_count": len(suite.TaskIDs), "path": suite.Path,
		})
	}
	return out
}

func (s *Service) GetSuite(name string) *Suite {
	for index := range s.suites {
		if s.suites[index].Name == name {
			return &s.suites[index]
		}
	}
	return nil
}

type TrialResult struct {
	TaskID     string           `json:"task_id"`
	TrialIndex int              `json:"trial_index"`
	Answer     string           `json:"answer"`
	Score      float64          `json:"score"`
	Passed     bool             `json:"passed"`
	Graders    []map[string]any `json:"graders"`
	ToolCalls  []string         `json:"tool_calls"`
	Steps      int              `json:"steps"`
	DurationMS float64          `json:"duration_ms"`
	Error      string           `json:"error,omitempty"`
}

type TaskResult struct {
	TaskID      string        `json:"task_id"`
	Description string        `json:"description"`
	Category    string        `json:"category"`
	Trials      []TrialResult `json:"trials"`
	Score       float64       `json:"score"`
	Passed      bool          `json:"passed"`
}

type SuiteResult struct {
	SuiteName   string         `json:"suite_name"`
	EvalType    string         `json:"eval_type"`
	Status      string         `json:"status"`
	Tasks       []TaskResult   `json:"tasks"`
	Metrics     map[string]any `json:"metrics"`
	GeneratedAt string         `json:"generated_at"`
}

func (s *Service) RunTask(ctx context.Context, taskID string, trials int) (*TaskResult, error) {
	task, ok := s.byID[taskID]
	if !ok {
		return nil, fmt.Errorf("Task not found: %s", taskID)
	}
	if trials <= 0 {
		trials = 1
	}
	result := TaskResult{TaskID: task.ID, Description: task.Description, Category: task.Category}
	prompt, _ := task.Input["prompt"].(string)
	tools := stringSlice(task.Input["tools"])
	for index := 0; index < trials; index++ {
		trial := s.runTrial(ctx, task, prompt, tools, index)
		result.Trials = append(result.Trials, trial)
	}
	result.Score = averageTrialScore(result.Trials)
	result.Passed = result.Score >= 0.6
	return &result, nil
}

func (s *Service) RunSuite(ctx context.Context, suiteName string, trials int, concurrency int) (*SuiteResult, error) {
	suite := s.GetSuite(suiteName)
	if suite == nil {
		return nil, fmt.Errorf("Suite not found: %s", suiteName)
	}
	if trials <= 0 {
		trials = 1
	}
	if concurrency <= 0 {
		concurrency = 4
	}
	taskIDs := suite.TaskIDs
	if len(taskIDs) == 0 {
		for _, task := range s.tasks {
			if task.Category == suite.Name {
				taskIDs = append(taskIDs, task.ID)
			}
		}
	}
	results := make([]TaskResult, 0, len(taskIDs))
	lock := sync.Mutex{}
	semaphore := make(chan struct{}, concurrency)
	var wait sync.WaitGroup
	for _, taskID := range taskIDs {
		if _, ok := s.byID[taskID]; !ok {
			continue
		}
		wait.Add(1)
		go func(id string) {
			defer wait.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			result, err := s.RunTask(ctx, id, trials)
			if err != nil {
				result = &TaskResult{TaskID: id, Score: 0, Passed: false}
			}
			lock.Lock()
			results = append(results, *result)
			lock.Unlock()
		}(taskID)
	}
	wait.Wait()
	sort.Slice(results, func(i, j int) bool { return results[i].TaskID < results[j].TaskID })
	passed := 0
	totalScore := 0.0
	for _, result := range results {
		if result.Passed {
			passed++
		}
		totalScore += result.Score
	}
	metrics := map[string]any{
		"task_count": len(results), "passed": passed,
		"pass_rate": safeDivide(float64(passed), float64(len(results))),
		"avg_score": safeDivide(totalScore, float64(len(results))),
	}
	for key, value := range suite.Thresholds {
		metrics["threshold_"+key] = value
	}
	report := SuiteResult{
		SuiteName: suite.Name, EvalType: suite.EvalType, Status: "completed",
		Tasks: results, Metrics: metrics,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}
	s.persistReport(report)
	return &report, nil
}

func (s *Service) runTrial(ctx context.Context, task Task, prompt string, tools []string, index int) TrialResult {
	start := time.Now()
	trial := TrialResult{TaskID: task.ID, TrialIndex: index}
	if s.Runner == nil {
		trial.Error = "no evaluation runner configured"
		trial.Graders = []map[string]any{}
		return trial
	}
	timeout := task.TimeoutSec
	if timeout <= 0 {
		timeout = 120
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	result := s.Runner(runCtx, prompt, tools)
	trial.Answer = result.Answer
	trial.ToolCalls = result.ToolCalls
	trial.Steps = result.Steps
	trial.DurationMS = result.DurationMS
	if trial.DurationMS == 0 {
		trial.DurationMS = float64(time.Since(start).Milliseconds())
	}
	trial.Error = result.Error
	graders := []map[string]any{}
	weightedScore := 0.0
	totalWeight := 0.0
	allRequiredPassed := true
	for _, grader := range task.Graders {
		grade := s.gradeTrial(ctx, grader, task, trial)
		graders = append(graders, grade)
		score, _ := grade["score"].(float64)
		weightedScore += score * grader.Weight
		totalWeight += grader.Weight
		if grader.Required {
			passed, _ := grade["passed"].(bool)
			if !passed {
				allRequiredPassed = false
			}
		}
	}
	trial.Graders = graders
	if totalWeight > 0 {
		trial.Score = math.Round(weightedScore/totalWeight*10000) / 10000
	}
	trial.Passed = trial.Score >= 0.6 && allRequiredPassed && trial.Error == ""
	return trial
}

func (s *Service) gradeTrial(ctx context.Context, grader Grader, task Task, trial TrialResult) map[string]any {
	score := 0.0
	passed := false
	detail := ""
	switch grader.Type {
	case "tool_calls":
		required := len(grader.RequiredTools)
		matched := 0
		for _, requiredTool := range grader.RequiredTools {
			name, _ := requiredTool["tool"].(string)
			for _, called := range trial.ToolCalls {
				if called == name {
					matched++
					break
				}
			}
		}
		if required > 0 {
			score = float64(matched) / float64(required)
		} else {
			score = 1
		}
		passed = matched == required
		detail = fmt.Sprintf("%d/%d required tools", matched, required)
	case "transcript":
		maxTurns := 0
		if grader.MaxTurns != nil {
			maxTurns = *grader.MaxTurns
		}
		maxTokens := 0
		if grader.MaxTokens != nil {
			maxTokens = *grader.MaxTokens
		}
		score = 1
		if maxTurns > 0 && trial.Steps > maxTurns {
			score = 0
		}
		if maxTokens > 0 && trial.Steps > maxTokens {
			score = 0
		}
		passed = score == 1
		detail = fmt.Sprintf("steps=%d", trial.Steps)
	case "llm_rubric", "hallucination":
		score, passed, detail = s.gradeRubric(ctx, grader, trial.Answer)
	case "code_execution":
		score, passed, detail = gradeCodeExecution(ctx, grader, trial.Answer)
	default:
		score = 0
		passed = false
		detail = "grader type not supported by Go runner: " + grader.Type
	}
	return map[string]any{
		"type": grader.Type, "name": grader.Name, "score": score,
		"passed": passed, "detail": detail, "weight": grader.Weight,
	}
}

func (s *Service) gradeRubric(ctx context.Context, grader Grader, answer string) (float64, bool, string) {
	if len(grader.Assertions) == 0 {
		return 1, true, "no assertions"
	}
	if s.Judge != nil {
		prompt := "You are an evaluation judge. Given an answer and a list of assertions, " +
			"score how many assertions are satisfied from 0 to 1. Return ONLY JSON " +
			`{"score": <number>, "passed": <bool>, "reason": "<short>"}.` + "\n\nANSWER:\n" +
			answer + "\n\nASSERTIONS:\n- " + strings.Join(grader.Assertions, "\n- ")
		response, err := s.Judge(ctx, prompt)
		if err == nil {
			score, passed, reason := parseJudgeJSON(response)
			if score >= 0 {
				return score, passed, reason
			}
		}
	}
	matched := 0
	for _, assertion := range grader.Assertions {
		if assertionSatisfied(assertion, answer) {
			matched++
		}
	}
	score := float64(matched) / float64(len(grader.Assertions))
	return score, score >= 0.6, fmt.Sprintf("%d/%d assertions matched", matched, len(grader.Assertions))
}

var jsonBlockPattern = regexp.MustCompile(`(?s)\{.*\}`)

func parseJudgeJSON(response string) (float64, bool, string) {
	match := jsonBlockPattern.FindString(response)
	if match == "" {
		return -1, false, ""
	}
	var document struct {
		Score  float64 `json:"score"`
		Passed bool    `json:"passed"`
		Reason string  `json:"reason"`
	}
	if json.Unmarshal([]byte(match), &document) != nil {
		return -1, false, ""
	}
	return document.Score, document.Passed, document.Reason
}

var numberPattern = regexp.MustCompile(`\d+(?:\.\d+)?`)
var wordPattern = regexp.MustCompile(`[\p{L}\p{N}]+`)

func assertionSatisfied(assertion, answer string) bool {
	numbers := numberPattern.FindAllString(assertion, -1)
	if len(numbers) > 0 {
		for _, number := range numbers {
			if !strings.Contains(answer, number) {
				return false
			}
		}
		return true
	}
	lowered := strings.ToLower(answer)
	words := wordPattern.FindAllString(strings.ToLower(assertion), -1)
	if len(words) == 0 {
		return false
	}
	matched := 0
	hanGrams := []string{}
	for _, word := range words {
		runes := []rune(word)
		if len(runes) < 2 {
			continue
		}
		isHan := true
		for _, char := range runes {
			if char < 0x4e00 || char > 0x9fff {
				isHan = false
				break
			}
		}
		if isHan {
			for index := 0; index+1 < len(runes); index++ {
				hanGrams = append(hanGrams, string(runes[index:index+2]))
			}
			continue
		}
		if strings.Contains(lowered, word) {
			matched++
		}
	}
	if len(hanGrams) > 0 {
		hanMatched := 0
		for _, gram := range hanGrams {
			if strings.Contains(lowered, gram) {
				hanMatched++
			}
		}
		return hanMatched >= 2 && hanMatched*100/len(hanGrams) >= 20
	}
	return matched >= 2
}

func averageTrialScore(trials []TrialResult) float64 {
	if len(trials) == 0 {
		return 0
	}
	total := 0.0
	for _, trial := range trials {
		total += trial.Score
	}
	return math.Round(total/float64(len(trials))*10000) / 10000
}

func safeDivide(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

func stringSlice(value any) []string {
	switch v := value.(type) {
	case []string:
		return v
	case []any:
		out := []string{}
		for _, item := range v {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	default:
		return []string{}
	}
}

func (s *Service) reportsDir() string { return filepath.Join(s.TracesDir, "evals") }

func (s *Service) persistReport(report SuiteResult) string {
	directory := s.reportsDir()
	_ = os.MkdirAll(directory, 0o755)
	name := "eval_report_" + time.Now().UTC().Format("20060102_150405") + "_" + report.SuiteName + ".json"
	path := filepath.Join(directory, name)
	raw, _ := json.MarshalIndent(report, "", "  ")
	_ = os.WriteFile(path, raw, 0o644)
	return path
}

func (s *Service) ListReports() []map[string]any {
	entries, err := os.ReadDir(s.reportsDir())
	if err != nil {
		return []map[string]any{}
	}
	out := []map[string]any{}
	names := []string{}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), "eval_report_") && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) > 20 {
		names = names[:20]
	}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(s.reportsDir(), name))
		if err != nil {
			continue
		}
		var document map[string]any
		if json.Unmarshal(raw, &document) == nil {
			document["filename"] = name
			out = append(out, document)
		}
	}
	return out
}

func (s *Service) CompareReports(baseline, candidate string) (map[string]any, error) {
	first, err := s.loadReport(baseline)
	if err != nil {
		return nil, err
	}
	second, err := s.loadReport(candidate)
	if err != nil {
		return nil, err
	}
	delta := map[string]any{}
	firstMetrics, _ := first["metrics"].(map[string]any)
	secondMetrics, _ := second["metrics"].(map[string]any)
	keys := map[string]bool{}
	for key := range firstMetrics {
		keys[key] = true
	}
	for key := range secondMetrics {
		keys[key] = true
	}
	for key := range keys {
		a, aok := toFloat(firstMetrics[key])
		b, bok := toFloat(secondMetrics[key])
		if aok && bok {
			delta[key] = map[string]any{
				"baseline": a, "candidate": b, "diff": math.Round((b-a)*10000) / 10000,
			}
		}
	}
	return map[string]any{"baseline": baseline, "candidate": candidate, "delta": delta}, nil
}

func (s *Service) loadReport(name string) (map[string]any, error) {
	if strings.Contains(name, "..") || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return nil, fmt.Errorf("Invalid filename: %s", name)
	}
	path := filepath.Join(s.reportsDir(), name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("Report not found: %s", name)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, err
	}
	return document, nil
}

func toFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case json.Number:
		parsed, err := v.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(v, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func (s *Service) baselinePath(suiteName string) string {
	return filepath.Join(s.reportsDir(), "baselines", suiteName+".json")
}

func (s *Service) SaveBaseline(suiteName string, report SuiteResult) (string, error) {
	path := s.baselinePath(suiteName)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	raw, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func (s *Service) LoadBaseline(suiteName string) map[string]any {
	raw, err := os.ReadFile(s.baselinePath(suiteName))
	if err != nil {
		return nil
	}
	var document map[string]any
	if json.Unmarshal(raw, &document) != nil {
		return nil
	}
	return document
}

func (s *Service) CompareWithBaseline(suiteName string, current SuiteResult) map[string]any {
	baseline := s.LoadBaseline(suiteName)
	if baseline == nil {
		return map[string]any{"suite_name": suiteName, "baseline_exists": false, "regression": false}
	}
	baseMetrics, _ := baseline["metrics"].(map[string]any)
	delta := map[string]any{}
	regression := false
	maxRegression := 0.1
	for key, value := range current.Metrics {
		baseValue, ok := toFloat(baseMetrics[key])
		currentValue, currentOK := toFloat(value)
		if !ok || !currentOK {
			continue
		}
		diff := math.Round((currentValue-baseValue)*10000) / 10000
		delta[key] = map[string]any{"baseline": baseValue, "current": currentValue, "diff": diff}
		if strings.Contains(key, "pass_rate") && diff < -maxRegression {
			regression = true
		}
	}
	return map[string]any{
		"suite_name": suiteName, "baseline_exists": true,
		"regression": regression, "delta": delta, "current": current,
	}
}

func (s *Service) Stats() map[string]any {
	reports := s.ListReports()
	passRates := []float64{}
	for _, report := range reports {
		metrics, _ := report["metrics"].(map[string]any)
		if value, ok := toFloat(metrics["pass_rate"]); ok {
			passRates = append(passRates, value)
		}
	}
	average := 0.0
	if len(passRates) > 0 {
		for _, value := range passRates {
			average += value
		}
		average /= float64(len(passRates))
	}
	return map[string]any{
		"task_count": len(s.tasks), "suite_count": len(s.suites),
		"report_count": len(reports), "avg_pass_rate": math.Round(average*10000) / 10000,
	}
}

type RAGSample struct {
	Question          string   `json:"question"`
	GroundTruth       string   `json:"ground_truth"`
	ReferenceContexts []string `json:"reference_contexts"`
}

type RAGDataset struct {
	KnowledgeBase []string    `json:"knowledge_base"`
	Samples       []RAGSample `json:"samples"`
}

//go:embed rag_eval.json
var ragEvalJSON []byte

func LoadRAGDataset() (RAGDataset, error) {
	var dataset RAGDataset
	err := json.Unmarshal(ragEvalJSON, &dataset)
	return dataset, err
}

func (s *Service) ListBaselines() []map[string]any {
	entries, err := os.ReadDir(filepath.Join(s.reportsDir(), "baselines"))
	if err != nil {
		return []map[string]any{}
	}
	out := []map[string]any{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.reportsDir(), "baselines", entry.Name()))
		if err != nil {
			continue
		}
		var document map[string]any
		if json.Unmarshal(raw, &document) == nil {
			out = append(out, map[string]any{
				"suite_name": strings.TrimSuffix(entry.Name(), ".json"),
				"path":       filepath.Join(s.reportsDir(), "baselines", entry.Name()),
				"metrics":    document["metrics"],
			})
		}
	}
	return out
}

func ListBenchmarkSuites() []map[string]any {
	return []map[string]any{
		{"name": "beir-lite", "description": "Small BEIR retrieval benchmark (NFCorpus / SciFact / ArguAna).", "datasets": []string{"NFCorpus", "SciFact", "ArguAna"}},
		{"name": "multihop", "description": "MultiHop-RAG retrieval benchmark.", "datasets": []string{"MultiHopRAG"}},
	}
}

var fencedCodePattern = regexp.MustCompile("(?s)```(?:python|py)?\\s*\\n(.*?)```")

func gradeCodeExecution(ctx context.Context, grader Grader, answer string) (float64, bool, string) {
	code := ""
	matches := fencedCodePattern.FindAllStringSubmatch(answer, -1)
	for _, match := range matches {
		code += match[1] + "\n"
	}
	if strings.TrimSpace(code) == "" {
		code = answer
	}
	if len(grader.TestFiles) == 0 {
		return 1, true, "no test files"
	}
	passedTests := 0
	failures := []string{}
	for _, test := range grader.TestFiles {
		script := "from typing import *\n" + code + "\nprint(bool(" + test + "))\n"
		runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		command := exec.CommandContext(runCtx, pythonBinary(), "-c", script)
		output, err := command.CombinedOutput()
		cancel()
		if err == nil && strings.Contains(strings.ToLower(string(output)), "true") {
			passedTests++
		} else {
			text := strings.TrimSpace(string(output))
			if len(text) > 200 {
				text = text[:200]
			}
			failures = append(failures, text)
		}
	}
	score := float64(passedTests) / float64(len(grader.TestFiles))
	return score, passedTests == len(grader.TestFiles), fmt.Sprintf("%d/%d tests passed %s", passedTests, len(grader.TestFiles), strings.Join(failures, " | "))
}

func pythonBinary() string {
	for _, name := range []string{"python", "python3", "py"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return "python"
}
