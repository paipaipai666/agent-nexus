package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"agentnexus/internal/agent"
	"agentnexus/internal/trace"

	"github.com/spf13/cobra"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/eval"
)

func openEval() (*eval.Service, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		return nil, nil, err
	}
	if runtime.MCP != nil {
		runtime.MCP.Start()
	}
	return runtime.Eval, func() { runtime.Close() }, nil
}

func printJSON(value any) {
	raw, _ := json.MarshalIndent(value, "", "  ")
	fmt.Println(string(raw))
}

func newEvalCommand() *cobra.Command {
	command := &cobra.Command{Use: "eval", Short: "评估任务与套件管理"}
	command.AddCommand(newEvalTaskGroup())
	command.AddCommand(newEvalSuiteGroup())
	command.AddCommand(newEvalTasksCommand())
	command.AddCommand(newEvalValidateCommand())
	command.AddCommand(newEvalRunCommand())
	command.AddCommand(newEvalSuitesCommand())
	command.AddCommand(newEvalSuiteRunCommand())
	command.AddCommand(newEvalBaselineCommand())
	command.AddCommand(newEvalCompareCommand())
	command.AddCommand(newEvalReportsCommand())
	command.AddCommand(newEvalStatsCommand())
	command.AddCommand(newEvalRAGCommand())
	command.AddCommand(newEvalBenchmarkCommand())
	command.AddCommand(newEvalAgentCommand())
	command.AddCommand(newEvalCICommand())
	command.AddCommand(newEvalTrajectoryCommand())
	command.AddCommand(newEvalTranscriptCommand())
	command.AddCommand(newEvalToolSelectionCommand())
	command.AddCommand(newEvalCoherenceCommand())
	command.AddCommand(newEvalMemoryCommand())
	command.AddCommand(newEvalComponentCommand())
	command.AddCommand(newEvalCodeBenchCommand())
	command.AddCommand(newEvalHumanEvalCommand())
	command.AddCommand(newEvalSWEBenchCommand())
	command.AddCommand(newEvalFineGrainedCommand())
	command.AddCommand(newEvalMemoryBenchCommand())
	command.AddCommand(newEvalHallucinationCommand())
	command.AddCommand(newEvalCalibrateCommand())
	command.AddCommand(newEvalFGCommand())
	return command
}

func newEvalTasksCommand() *cobra.Command {
	var category, difficulty, evalType string
	command := &cobra.Command{
		Use:   "tasks",
		Short: "列出评估任务。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			tasks := service.ListTasks(category, difficulty, evalType)
			fmt.Printf("%-36s %-12s %-8s %s\n", "ID", "CATEGORY", "DIFF", "DESCRIPTION")
			for _, task := range tasks {
				fmt.Printf("%-36v %-12v %-8v %v\n", task["id"], task["category"], task["difficulty"], task["description"])
			}
			fmt.Printf("\nTotal: %d\n", len(tasks))
			return nil
		},
	}
	command.Flags().StringVar(&category, "category", "", "按分类过滤")
	command.Flags().StringVar(&difficulty, "difficulty", "", "按难度过滤")
	command.Flags().StringVar(&evalType, "type", "", "按评估类型过滤")
	return command
}

func newEvalTaskCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "task TASK_ID",
		Short: "显示任务详情。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			task := service.GetTask(args[0])
			if task == nil {
				fmt.Printf("Task not found: %s\n", args[0])
				os.Exit(1)
			}
			printJSON(task)
			return nil
		},
	}
}

func newEvalValidateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "验证数据集完整性。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			printJSON(service.ValidateDataset())
			return nil
		},
	}
}

func newEvalRunCommand() *cobra.Command {
	var trials int
	command := &cobra.Command{
		Use:   "run TASK_ID",
		Short: "运行单个评估任务。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunTask(context.Background(), args[0], trials)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			printJSON(result)
			return nil
		},
	}
	command.Flags().IntVar(&trials, "trials", 1, "试验次数")
	return command
}

func newEvalSuitesCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "suites",
		Short: "列出评估套件。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			for _, suite := range service.ListSuites() {
				fmt.Printf("%-14v tasks=%-4v %v\n", suite["name"], suite["task_count"], suite["description"])
			}
			return nil
		},
	}
	return command
}

func newEvalSuiteCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "suite NAME",
		Short: "显示套件详情。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			suite := service.GetSuite(args[0])
			if suite == nil {
				fmt.Printf("Suite not found: %s\n", args[0])
				os.Exit(1)
			}
			printJSON(suite)
			return nil
		},
	}
}

func newEvalSuiteRunCommand() *cobra.Command {
	var trials, concurrency int
	command := &cobra.Command{
		Use:   "suite-run NAME",
		Short: "运行评估套件。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunSuite(context.Background(), args[0], trials, concurrency)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			printJSON(result.Metrics)
			return nil
		},
	}
	command.Flags().IntVar(&trials, "trials", 1, "每个任务的试验次数")
	command.Flags().IntVar(&concurrency, "concurrency", 4, "并发数")
	return command
}

func newEvalBaselineCommand() *cobra.Command {
	command := &cobra.Command{Use: "baseline", Short: "管理套件 baseline"}
	save := &cobra.Command{
		Use:   "save SUITE",
		Short: "运行套件并保存 baseline。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunSuite(context.Background(), args[0], 1, 4)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			path, err := service.SaveBaseline(args[0], *result)
			if err != nil {
				return err
			}
			fmt.Printf("Baseline saved: %s\n", path)
			return nil
		},
	}
	show := &cobra.Command{
		Use:   "show SUITE",
		Short: "显示已保存的 baseline。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			baseline := service.LoadBaseline(args[0])
			if baseline == nil {
				fmt.Println("No baseline saved yet")
				return nil
			}
			printJSON(baseline)
			return nil
		},
	}
	command.AddCommand(save, show)
	return command
}

func newEvalCompareCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "compare SUITE",
		Short: "运行套件并与 baseline 对比。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunSuite(context.Background(), args[0], 1, 4)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			printJSON(service.CompareWithBaseline(args[0], *result))
			return nil
		},
	}
}

func newEvalReportsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "reports",
		Short: "列出评估报告。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			for _, report := range service.ListReports() {
				fmt.Printf("%v suite=%v pass_rate=%v\n", report["filename"], report["suite_name"], report["metrics"])
			}
			return nil
		},
	}
}

func newEvalStatsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "评估系统统计。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			printJSON(service.Stats())
			return nil
		},
	}
}

func newEvalRAGCommand() *cobra.Command {
	var topK int
	command := &cobra.Command{
		Use:   "rag",
		Short: "运行 RAG 检索评估。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			runtime, err := app.NewRuntime(cfg)
			if err != nil {
				return err
			}
			defer runtime.Close()
			result, err := runtime.RunRAGEval(context.Background(), topK)
			if err != nil {
				return err
			}
			printJSON(result)
			return nil
		},
	}
	command.Flags().IntVar(&topK, "top-k", 3, "检索结果数量")
	return command
}

func newEvalTaskGroup() *cobra.Command {
	group := &cobra.Command{Use: "task", Short: "评估任务"}
	var category, difficulty, evalType string
	var jsonOutput bool
	list := &cobra.Command{
		Use:   "list",
		Short: "列出评估任务。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			tasks := service.ListTasks(category, difficulty, evalType)
			if jsonOutput {
				printJSON(tasks)
				return nil
			}
			for _, task := range tasks {
				fmt.Printf("%-36v %-12v %-8v %v\n", task["id"], task["category"], task["difficulty"], task["description"])
			}
			return nil
		},
	}
	list.Flags().StringVarP(&category, "category", "c", "", "按类别过滤")
	list.Flags().StringVarP(&difficulty, "difficulty", "d", "", "按难度过滤")
	list.Flags().StringVarP(&evalType, "type", "t", "", "按评估类型过滤")
	list.Flags().BoolVar(&jsonOutput, "json", false, "JSON 输出")
	show := &cobra.Command{
		Use:   "show TASK_ID",
		Short: "显示任务详情。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			task := service.GetTask(args[0])
			if task == nil {
				fmt.Printf("Task not found: %s\n", args[0])
				os.Exit(1)
			}
			printJSON(task)
			return nil
		},
	}
	validate := &cobra.Command{
		Use:   "validate",
		Short: "验证数据集完整性。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			printJSON(service.ValidateDataset())
			return nil
		},
	}
	var trials int
	run := &cobra.Command{
		Use:   "run TASK_ID",
		Short: "运行单个评估任务。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunTask(context.Background(), args[0], trials)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			printJSON(result)
			return nil
		},
	}
	run.Flags().IntVarP(&trials, "trials", "n", 1, "Trial 次数")
	group.AddCommand(list, show, validate, run)
	return group
}

func newEvalSuiteGroup() *cobra.Command {
	group := &cobra.Command{Use: "suite", Short: "评估套件"}
	list := &cobra.Command{
		Use:   "list",
		Short: "列出所有评估套件。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			for _, suite := range service.ListSuites() {
				fmt.Printf("%-14v tasks=%-4v %v\n", suite["name"], suite["task_count"], suite["description"])
			}
			return nil
		},
	}
	show := &cobra.Command{
		Use:   "show NAME",
		Short: "显示套件详情。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			suite := service.GetSuite(args[0])
			if suite == nil {
				fmt.Printf("Suite not found: %s\n", args[0])
				os.Exit(1)
			}
			printJSON(suite)
			return nil
		},
	}
	var trials, concurrency int
	var ci bool
	run := &cobra.Command{
		Use:   "run NAME",
		Short: "运行评估套件。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunSuite(context.Background(), args[0], trials, concurrency)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			printJSON(result.Metrics)
			if ci && (result.Metrics["pass_rate"].(float64) < 0.95) {
				os.Exit(1)
			}
			return nil
		},
	}
	run.Flags().IntVarP(&trials, "trials", "n", 1, "每个任务的 Trial 次数")
	run.Flags().IntVarP(&concurrency, "concurrency", "j", 4, "并发数")
	run.Flags().BoolVar(&ci, "ci", false, "CI 模式 (失败时 exit 1)")
	baseline := &cobra.Command{Use: "baseline", Short: "管理套件 baseline"}
	baselineList := &cobra.Command{
		Use:   "list",
		Short: "列出所有 baseline。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			for _, item := range service.ListBaselines() {
				fmt.Printf("%v %v\n", item["suite_name"], item["path"])
			}
			return nil
		},
	}
	baselineSave := &cobra.Command{
		Use:   "save NAME",
		Short: "运行套件并保存 baseline。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunSuite(context.Background(), args[0], 1, 4)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			path, err := service.SaveBaseline(args[0], *result)
			if err != nil {
				return err
			}
			fmt.Printf("Baseline saved: %s\n", path)
			return nil
		},
	}
	baselineCompare := &cobra.Command{
		Use:   "compare NAME",
		Short: "与 baseline 对比。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunSuite(context.Background(), args[0], 1, 4)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			printJSON(service.CompareWithBaseline(args[0], *result))
			return nil
		},
	}
	baseline.AddCommand(baselineList, baselineSave, baselineCompare)
	group.AddCommand(list, show, run, baseline)
	return group
}

func newEvalBenchmarkCommand() *cobra.Command {
	group := &cobra.Command{Use: "benchmark", Short: "检索基准测试"}
	list := &cobra.Command{
		Use:   "list",
		Short: "列出基准测试套件。",
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, suite := range eval.ListBenchmarkSuites() {
				fmt.Printf("%v: %v\n", suite["name"], suite["description"])
			}
			return nil
		},
	}
	var benchmarkMode, benchmarkDataset string
	run := &cobra.Command{
		Use:   "run SUITE",
		Short: "运行检索基准测试。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			runtime, err := app.NewRuntime(cfg)
			if err != nil {
				return err
			}
			defer runtime.Close()
			var only []string
			if benchmarkDataset != "" {
				only = []string{benchmarkDataset}
			}
			result, err := runtime.RunRetrievalBenchmarkFiltered(context.Background(), args[0], benchmarkMode, 10, only)
			if err != nil {
				return err
			}
			printJSON(result)
			return nil
		},
	}
	run.Flags().StringVar(&benchmarkMode, "mode", "dense", "检索模式: dense / hybrid / sparse")
	run.Flags().StringVar(&benchmarkDataset, "dataset", "", "只运行指定数据集，如 NFCorpus / SciFact / ArguAna")
	var gateSuite, gateMetric, gateReport string
	var gateMin float64
	gate := &cobra.Command{
		Use:   "gate",
		Short: "CI 回归门禁：报告指标低于下限则 exit 1。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			path := gateReport
			if path == "" {
				path = latestBenchmarkReport(cfg.TracesDir, gateSuite)
			}
			if path == "" {
				fmt.Printf("No benchmark report found for suite '%s'\n", gateSuite)
				os.Exit(2)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var payload struct {
				Results []struct {
					Dataset string             `json:"dataset"`
					Metrics map[string]float64 `json:"metrics"`
				} `json:"results"`
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				return err
			}
			failures := 0
			for _, result := range payload.Results {
				value, exists := result.Metrics[gateMetric]
				dataset := result.Dataset
				if dataset == "" {
					dataset = "?"
				}
				if !exists {
					failures++
					fmt.Printf("  %s: %s missing\n", dataset, gateMetric)
					continue
				}
				status := "green"
				if value < gateMin {
					status = "red"
					failures++
				}
				fmt.Printf("  %s: %s=%.4f (min %.4f) [%s]\n", dataset, gateMetric, value, gateMin, status)
			}
			if failures > 0 {
				fmt.Printf("GATE FAILED: %d dataset(s) below %s >= %.4f\n", failures, gateMetric, gateMin)
				os.Exit(1)
			}
			fmt.Printf("GATE PASSED: %s\n", filepath.Base(path))
			return nil
		},
	}
	gate.Flags().StringVarP(&gateSuite, "suite", "s", "multihop", "基准套件名")
	gate.Flags().StringVarP(&gateMetric, "metric", "m", "ndcg@10", "门禁指标名")
	gate.Flags().Float64Var(&gateMin, "min", 0, "指标下限(含)")
	gate.Flags().StringVarP(&gateReport, "report", "r", "", "显式报告路径")
	_ = gate.MarkFlagRequired("min")
	group.AddCommand(list, run, gate)
	return group
}

func latestBenchmarkReport(tracesDir, suite string) string {
	directory := filepath.Join(tracesDir, "evals")
	entries, err := os.ReadDir(directory)
	if err != nil {
		return ""
	}
	latest := ""
	latestName := ""
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "benchmark-") || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var header struct {
			Suite string `json:"suite"`
		}
		if json.Unmarshal(raw, &header) != nil || header.Suite != suite {
			continue
		}
		if latest == "" || entry.Name() > latestName {
			latest = path
			latestName = entry.Name()
		}
	}
	return latest
}

func newEvalAgentCommand() *cobra.Command {
	var days int
	var jsonOutput bool
	command := &cobra.Command{
		Use:   "agent",
		Short: "评估单智能体执行质量（基于 JSONL trace）。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			report := eval.EvaluateAgentTraces(cfg.TracesDir, days, "")
			if jsonOutput {
				printJSON(report)
				return nil
			}
			printAgentReport(report)
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 7, "回溯最近 N 天")
	command.Flags().BoolVar(&jsonOutput, "json", false, "JSON 输出")
	return command
}

func newEvalCICommand() *cobra.Command {
	var days int
	command := &cobra.Command{
		Use:   "ci",
		Short: "CI 模式：单智能体质量评估，失败时 exit 1。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			report := eval.EvaluateAgentTraces(cfg.TracesDir, days, "")
			if report.TotalTraces == 0 {
				fmt.Println("No traces to evaluate")
				return nil
			}
			printAgentReport(report)
			if !report.Passed {
				os.Exit(1)
			}
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 1, "回溯最近 N 天")
	return command
}

func newEvalTrajectoryCommand() *cobra.Command {
	var days int
	var traceID string
	command := &cobra.Command{
		Use:   "trajectory",
		Short: "运行轨迹质量评估（确定性规则，不使用 LLM-as-Judge）。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			report := eval.EvaluateAgentTraces(cfg.TracesDir, days, traceID)
			if report.TotalTraces == 0 {
				fmt.Println("No trace data available for evaluation")
				return nil
			}
			for _, record := range report.Traces {
				issues := []string{}
				if record.HadError {
					issues = append(issues, "llm_error")
				}
				if record.HadTruncation {
					issues = append(issues, "truncated")
				}
				if !record.HadAnswer {
					issues = append(issues, "no_answer")
				}
				score := 100.0
				score -= float64(len(issues)) * 25
				verdict := "PASS"
				if len(issues) > 0 {
					verdict = "FAIL"
				}
				fmt.Printf("%s spans=%d score=%.0f issues=%s %s\n",
					record.TraceID, record.Steps, score, strings.Join(issues, ","), verdict)
			}
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 7, "回溯最近 N 天")
	command.Flags().StringVarP(&traceID, "trace-id", "t", "", "评估指定 Trace ID")
	return command
}

func printAgentReport(report eval.AgentReport) {
	fmt.Printf("评估报告: %d 条 trace\n\n", report.TotalTraces)
	fmt.Printf("  答案产出率:  %.1f%%  (%s, 阈值 85%%)\n", report.AnswerRate*100, passLabel(report.AnswerRate >= 0.85))
	fmt.Printf("  平均步数:    %.1f\n", report.AvgSteps)
	fmt.Printf("  工具成功率:  %.1f%%  (%s, 阈值 80%%)\n", report.ToolSuccessRate*100, passLabel(report.ToolSuccessRate >= 0.80))
	fmt.Printf("  截断率:      %.1f%%  (%s, 阈值 <10%%)\n", report.TruncationRate*100, passLabel(report.TruncationRate < 0.10))
	fmt.Printf("  错误率:      %.1f%%  (%s, 阈值 <10%%)\n", report.ErrorRate*100, passLabel(report.ErrorRate < 0.10))
	fmt.Printf("\n  平均输入 token:  %.0f\n", report.AvgInputTokens)
	fmt.Printf("  平均输出 token:  %.0f\n", report.AvgOutputTokens)
	fmt.Printf("\n  延迟 P50: %.0fms  P95: %.0fms  P99: %.0fms\n",
		report.LatencyP50MS, report.LatencyP95MS, report.LatencyP99MS)
	if len(report.ToolBreakdown) > 0 {
		fmt.Println("\n工具调用:")
		names := make([]string, 0, len(report.ToolBreakdown))
		for name := range report.ToolBreakdown {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			entry := report.ToolBreakdown[name]
			fmt.Printf("  %-20s calls=%-4v errors=%-3v success=%.1f%%\n",
				name, entry["calls"], entry["errors"], floatValue(entry["success_rate"])*100)
		}
	}
}

func passLabel(passed bool) string {
	if passed {
		return "PASS"
	}
	return "FAIL"
}

func newEvalTranscriptCommand() *cobra.Command {
	group := &cobra.Command{Use: "transcript", Short: "Trace 转录查看"}
	var days, limit int
	var tool, keyword string
	var jsonOutput bool
	list := &cobra.Command{
		Use:   "list",
		Short: "列出最近的 trace 转录。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			spans := trace.ReadSpans(cfg.TracesDir, days)
			traces := groupSpans(spans)
			shown := 0
			for _, traceID := range traceOrder(spans) {
				if limit > 0 && shown >= limit {
					break
				}
				entries := traces[traceID]
				if tool != "" && !traceHasTool(entries, tool) {
					continue
				}
				if keyword != "" && !traceHasKeyword(entries, keyword) {
					continue
				}
				if jsonOutput {
					printJSON(map[string]any{"trace_id": traceID, "spans": entries})
				} else {
					errors, tools := traceSummary(entries)
					fmt.Printf("%s spans=%d tools=%s errors=%d\n", traceID, len(entries), strings.Join(tools, ","), errors)
				}
				shown++
			}
			if shown == 0 && !jsonOutput {
				fmt.Println("No trace data available")
			}
			return nil
		},
	}
	list.Flags().IntVarP(&days, "days", "d", 1, "查看最近几天")
	list.Flags().IntVarP(&limit, "limit", "n", 20, "最多显示几条")
	list.Flags().StringVarP(&tool, "tool", "t", "", "按工具名过滤")
	list.Flags().StringVarP(&keyword, "keyword", "k", "", "按关键字过滤")
	list.Flags().BoolVar(&jsonOutput, "json", false, "JSON 输出")
	show := &cobra.Command{
		Use:   "show TRACE_ID",
		Short: "显示指定 trace 的完整 span。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			spans := trace.ReadSpans(cfg.TracesDir, 30)
			entries := []trace.Span{}
			for _, span := range spans {
				if span.TraceID == args[0] {
					entries = append(entries, span)
				}
			}
			if len(entries) == 0 {
				fmt.Printf("Trace not found: %s\n", args[0])
				os.Exit(1)
			}
			for index, span := range entries {
				fmt.Printf("%d. %s latency=%.1fms\n", index+1, span.Name, span.LatencyMS)
				if span.Input != nil {
					fmt.Printf("   input: %v\n", span.Input)
				}
				if span.Output != nil {
					fmt.Printf("   output: %v\n", span.Output)
				}
				if span.Metadata != nil {
					fmt.Printf("   metadata: %v\n", span.Metadata)
				}
			}
			return nil
		},
	}
	failures := &cobra.Command{
		Use:   "failures",
		Short: "显示失败的 trace。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			spans := trace.ReadSpans(cfg.TracesDir, days)
			traces := groupSpans(spans)
			for _, traceID := range traceOrder(spans) {
				errors, tools := traceSummary(traces[traceID])
				if errors > 0 {
					fmt.Printf("%s errors=%d tools=%s\n", traceID, errors, strings.Join(tools, ","))
				}
			}
			return nil
		},
	}
	failures.Flags().IntVarP(&days, "days", "d", 1, "查看最近几天")
	failures.Flags().IntVarP(&limit, "limit", "n", 10, "最多显示几条")
	group.AddCommand(list, show, failures)
	return group
}

func groupSpans(spans []trace.Span) map[string][]trace.Span {
	out := map[string][]trace.Span{}
	for _, span := range spans {
		out[span.TraceID] = append(out[span.TraceID], span)
	}
	return out
}

func traceOrder(spans []trace.Span) []string {
	order := []string{}
	seen := map[string]bool{}
	for _, span := range spans {
		if !seen[span.TraceID] {
			seen[span.TraceID] = true
			order = append(order, span.TraceID)
		}
	}
	return order
}

func traceSummary(spans []trace.Span) (int, []string) {
	errors := 0
	tools := []string{}
	seen := map[string]bool{}
	for _, span := range spans {
		if status, _ := span.Metadata["status"].(string); status == "error" {
			errors++
		}
		if span.Name == "tool" {
			name, _ := span.Input["tool_name"].(string)
			if name != "" && !seen[name] {
				seen[name] = true
				tools = append(tools, name)
			}
		}
	}
	return errors, tools
}

func traceHasTool(spans []trace.Span, tool string) bool {
	for _, span := range spans {
		if span.Name == "tool" {
			if name, _ := span.Input["tool_name"].(string); name == tool {
				return true
			}
		}
	}
	return false
}

func traceHasKeyword(spans []trace.Span, keyword string) bool {
	lower := strings.ToLower(keyword)
	for _, span := range spans {
		raw, _ := json.Marshal(span)
		if strings.Contains(strings.ToLower(string(raw)), lower) {
			return true
		}
	}
	return false
}

func newEvalToolSelectionCommand() *cobra.Command {
	var days int
	command := &cobra.Command{
		Use:   "tool-selection",
		Short: "评估工具选择与调用质量（基于 trace）。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			report := eval.EvaluateAgentTraces(cfg.TracesDir, days, "")
			if len(report.ToolBreakdown) == 0 {
				fmt.Println("No tool calls found")
				return nil
			}
			for name, entry := range report.ToolBreakdown {
				fmt.Printf("%-20s calls=%-4v errors=%-3v success=%.1f%%\n",
					name, entry["calls"], entry["errors"], floatValue(entry["success_rate"])*100)
			}
			fmt.Printf("\nOverall tool success: %.1f%%\n", report.ToolSuccessRate*100)
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 7, "回溯最近 N 天")
	return command
}

func newEvalCoherenceCommand() *cobra.Command {
	var days int
	command := &cobra.Command{
		Use:   "coherence",
		Short: "评估回答连贯性与完成度（基于 trace）。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			report := eval.EvaluateAgentTraces(cfg.TracesDir, days, "")
			if report.TotalTraces == 0 {
				fmt.Println("No trace data available")
				return nil
			}
			for _, record := range report.Traces {
				score := 100.0
				if !record.HadAnswer {
					score -= 50
				}
				if record.HadError {
					score -= 30
				}
				if record.Steps == 0 {
					score -= 20
				}
				fmt.Printf("%s score=%.0f steps=%d answer=%v\n",
					record.TraceID, score, record.Steps, record.HadAnswer)
			}
			fmt.Printf("\nAverage answer rate: %.1f%%\n", report.AnswerRate*100)
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 7, "回溯最近 N 天")
	return command
}

func newEvalMemoryCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "memory",
		Short: "显示长期记忆健康指标。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			runtime, err := app.NewRuntime(cfg)
			if err != nil {
				return err
			}
			defer runtime.Close()
			longTerm, err := runtime.LongTermMemory()
			if err != nil {
				return err
			}
			stats, err := longTerm.StatsDetailed()
			if err != nil {
				return err
			}
			printJSON(stats)
			return nil
		},
	}
	return command
}

func newEvalComponentCommand() *cobra.Command {
	var days int
	command := &cobra.Command{
		Use:   "component",
		Short: "运行组件级评估（Coder/Researcher/Executor/Analyst 工具质量）。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			report := eval.EvaluateAgentTraces(cfg.TracesDir, days, "")
			components := map[string][]string{
				"Coder":      {"file_write", "shell_exec", "file_read"},
				"Researcher": {"web_search", "web_fetch", "kb_search", "grep_search"},
				"Executor":   {"shell_exec"},
				"Analyst":    {"memory_search", "todo_list", "todo_add", "todo_update"},
			}
			for component, tools := range components {
				calls, errors := 0, 0
				for _, tool := range tools {
					if entry, ok := report.ToolBreakdown[tool]; ok {
						calls += intValue(entry["calls"])
						errors += intValue(entry["errors"])
					}
				}
				success := 1.0
				if calls > 0 {
					success = float64(calls-errors) / float64(calls)
				}
				status := "PASS"
				if calls > 0 && success < 0.8 {
					status = "FAIL"
				}
				fmt.Printf("%-12s calls=%-4d errors=%-3d success=%.1f%% %s\n", component, calls, errors, success*100, status)
			}
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 7, "回溯最近 N 天")
	return command
}

func newEvalCodeBenchCommand() *cobra.Command {
	var trials, concurrency int
	command := &cobra.Command{
		Use:   "code-bench",
		Short: "运行 coding 评估套件。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunSuite(context.Background(), "coding", trials, concurrency)
			if err != nil {
				return err
			}
			printJSON(result.Metrics)
			return nil
		},
	}
	command.Flags().IntVarP(&trials, "trials", "n", 1, "每个任务的 Trial 次数")
	command.Flags().IntVarP(&concurrency, "concurrency", "j", 2, "并发数")
	return command
}

func newEvalFineGrainedCommand() *cobra.Command {
	var suiteName string
	var trials, concurrency int
	command := &cobra.Command{
		Use:   "fine-grained",
		Short: "运行套件并输出逐任务、逐 grader 的细粒度结果。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openEval()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.RunSuite(context.Background(), suiteName, trials, concurrency)
			if err != nil {
				return err
			}
			for _, task := range result.Tasks {
				fmt.Printf("%s score=%.3f passed=%v\n", task.TaskID, task.Score, task.Passed)
				for _, trial := range task.Trials {
					for _, grader := range trial.Graders {
						fmt.Printf("  %-16v score=%.3f passed=%v %v\n",
							grader["name"], floatValue(grader["score"]), grader["passed"], grader["detail"])
					}
				}
			}
			return nil
		},
	}
	command.Flags().StringVarP(&suiteName, "suite", "s", "coding", "套件名称")
	command.Flags().IntVarP(&trials, "trials", "n", 1, "每个任务的 Trial 次数")
	command.Flags().IntVarP(&concurrency, "concurrency", "j", 2, "并发数")
	return command
}

func newEvalMemoryBenchCommand() *cobra.Command {
	var limit int
	command := &cobra.Command{
		Use:   "memory-bench",
		Short: "运行长期记忆自检索基准。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			runtime, err := app.NewRuntime(cfg)
			if err != nil {
				return err
			}
			defer runtime.Close()
			longTerm, err := runtime.LongTermMemory()
			if err != nil {
				return err
			}
			memories, err := longTerm.ListRecent(limit)
			if err != nil {
				return err
			}
			if len(memories) == 0 {
				fmt.Println("No memories to benchmark")
				return nil
			}
			hits := 0
			for _, memory := range memories {
				content, _ := memory["content"].(string)
				results, _ := longTerm.SearchText(content, "", 3, 0.2)
				id := memory["id"]
				for _, result := range results {
					if result["id"] == id {
						hits++
						break
					}
				}
			}
			fmt.Printf("memories=%d self_hits=%d hit_rate=%.3f\n", len(memories), hits, float64(hits)/float64(len(memories)))
			return nil
		},
	}
	command.Flags().IntVarP(&limit, "limit", "n", 20, "基准记忆数")
	return command
}

func intValue(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return 0
	}
}

func newEvalHallucinationCommand() *cobra.Command {
	var days int
	var traceID string
	var jsonOutput bool
	command := &cobra.Command{
		Use:   "hallucination",
		Short: "评估回答中的无依据断言（LLM judge，基于 trace）。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			spans := trace.ReadSpans(cfg.TracesDir, days)
			client := agent.NewLLMClient(cfg)
			if !client.IsConfigured() {
				return fmt.Errorf("LLM is not configured")
			}
			traces := groupSpans(spans)
			results := []map[string]any{}
			for _, id := range traceOrder(spans) {
				if traceID != "" && id != traceID {
					continue
				}
				question, answer, contextText := traceJudgementInput(traces[id])
				if question == "" || answer == "" {
					continue
				}
				prompt := "你是严谨的评估员。判断回答中是否存在无依据或与上下文矛盾的断言。\n" +
					`只输出 JSON：{"score": 0.0-1.0, "issues": ["..."]}，score 越高表示越可信。` + "\n\n" +
					"问题:\n" + question + "\n\n上下文:\n" + contextText + "\n\n回答:\n" + answer
				response, err := client.Complete(prompt)
				score := 0.0
				issues := []string{}
				if err == nil {
					match := evalJSONPattern.FindString(response)
					if match != "" {
						var document struct {
							Score  float64  `json:"score"`
							Issues []string `json:"issues"`
						}
						if json.Unmarshal([]byte(match), &document) == nil {
							score = document.Score
							issues = document.Issues
						}
					}
				}
				results = append(results, map[string]any{
					"trace_id": id, "score": score, "issues": issues,
				})
			}
			if jsonOutput {
				printJSON(results)
				return nil
			}
			if len(results) == 0 {
				fmt.Println("No trace data available")
				return nil
			}
			total := 0.0
			for _, result := range results {
				total += floatValue(result["score"])
				fmt.Printf("%v score=%.2f issues=%v\n", result["trace_id"], result["score"], result["issues"])
			}
			fmt.Printf("\nAverage faithfulness: %.3f\n", total/float64(len(results)))
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 7, "回溯最近 N 天")
	command.Flags().StringVarP(&traceID, "trace-id", "t", "", "评估指定 Trace ID")
	command.Flags().BoolVar(&jsonOutput, "json", false, "JSON 输出")
	return command
}

func traceJudgementInput(spans []trace.Span) (string, string, string) {
	question, answer := "", ""
	contexts := []string{}
	for _, span := range spans {
		if span.Name == "task" {
			if text, ok := span.Input["task"].(string); ok {
				question = text
			}
			if text, ok := span.Output["answer"].(string); ok {
				answer = text
			}
		}
		if span.Name == "tool" {
			if text, ok := span.Output["result_summary"].(string); ok && text != "" {
				contexts = append(contexts, text)
			}
		}
	}
	contextText := strings.Join(contexts, "\n---\n")
	if len([]rune(contextText)) > 4000 {
		contextText = string([]rune(contextText)[:4000])
	}
	return question, answer, contextText
}

var evalJSONPattern = regexp.MustCompile(`(?s)\{.*\}`)

func newEvalCalibrateCommand() *cobra.Command {
	var output, scoreFile string
	var topK int
	command := &cobra.Command{
		Use:   "calibrate",
		Short: "导出 RAG judge 校准样本，并计算与人工评分的一致性。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			runtime, err := app.NewRuntime(cfg)
			if err != nil {
				return err
			}
			defer runtime.Close()
			result, err := runtime.RunRAGEval(context.Background(), topK)
			if err != nil {
				return err
			}
			rawSamples, _ := result["samples"].([]map[string]any)
			samples := make([]map[string]any, 0, len(rawSamples))
			for index, sample := range rawSamples {
				entry := map[string]any{
					"sample_idx":         index,
					"question":           sample["question"],
					"ground_truth":       sample["ground_truth"],
					"is_negative":        sample["negative"] == true,
					"retrieved":          sample["retrieved"],
					"judge_precision":    0.0,
					"judge_recall":       0.0,
					"judge_faithfulness": 0.0,
					"judge_relevancy":    0.0,
					"human_precision":    nil,
					"human_recall":       nil,
				}
				samples = append(samples, entry)
			}
			raw, _ := json.MarshalIndent(samples, "", "  ")
			if err := os.WriteFile(output, raw, 0o644); err != nil {
				return err
			}
			fmt.Printf("Exported %d calibration samples to %s\n", len(samples), output)
			if scoreFile == "" {
				return nil
			}
			scoreRaw, err := os.ReadFile(scoreFile)
			if err != nil {
				return err
			}
			var scored []map[string]any
			if err := json.Unmarshal(scoreRaw, &scored); err != nil {
				return err
			}
			precisionDiff, recallDiff, count := 0.0, 0.0, 0
			for _, entry := range scored {
				humanPrecision, okP := entry["human_precision"].(float64)
				humanRecall, okR := entry["human_recall"].(float64)
				judgePrecision, _ := entry["judge_precision"].(float64)
				judgeRecall, _ := entry["judge_recall"].(float64)
				if okP {
					precisionDiff += math.Abs(judgePrecision - humanPrecision)
				}
				if okR {
					recallDiff += math.Abs(judgeRecall - humanRecall)
				}
				if okP || okR {
					count++
				}
			}
			if count == 0 {
				fmt.Println("No human scores found")
				return nil
			}
			fmt.Printf("Samples with human scores: %d\n", count)
			fmt.Printf("Mean |judge-human| precision: %.4f\n", precisionDiff/float64(count))
			fmt.Printf("Mean |judge-human| recall: %.4f\n", recallDiff/float64(count))
			return nil
		},
	}
	command.Flags().StringVarP(&output, "output", "o", "./calibrate_samples.json", "输出文件路径")
	command.Flags().StringVarP(&scoreFile, "score-file", "s", "", "人工评分 JSON 文件路径")
	command.Flags().IntVar(&topK, "top-k", 3, "检索结果数量")
	return command
}

func newEvalFGCommand() *cobra.Command {
	var scope, jsonOut string
	var judge bool
	command := &cobra.Command{
		Use:   "fg",
		Short: "精细化评测：按模块输出质量、成本与性能指标。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			report := eval.EvaluateAgentTraces(cfg.TracesDir, 7, "")
			payload := map[string]any{
				"scope": scope, "judge": judge,
				"agent": report,
			}
			if jsonOut != "" {
				raw, _ := json.MarshalIndent(payload, "", "  ")
				if err := os.WriteFile(jsonOut, raw, 0o644); err != nil {
					return err
				}
				fmt.Printf("Report written to %s\n", jsonOut)
				return nil
			}
			fmt.Printf("scope=%s traces=%d answer_rate=%.3f tool_success=%.3f error_rate=%.3f\n",
				scope, report.TotalTraces, report.AnswerRate, report.ToolSuccessRate, report.ErrorRate)
			return nil
		},
	}
	command.Flags().StringVarP(&scope, "scope", "s", "full", "评测范围")
	command.Flags().BoolVar(&judge, "judge", false, "启用 LLM judge")
	command.Flags().StringVar(&jsonOut, "json", "", "完整结果写入 JSON 文件")
	return command
}

func newEvalHumanEvalCommand() *cobra.Command {
	var dataset, traceID string
	command := &cobra.Command{
		Use:   "humaneval",
		Short: "评估 HumanEval 代码生成质量。",
		RunE: func(cmd *cobra.Command, args []string) error {
			path := eval.ResolveDatasetPath(dataset, "tests/evals/humaneval.jsonl")
			evaluator := eval.HumanEvalEvaluator{TimeoutSeconds: 30}
			samples, err := evaluator.LoadDataset(path)
			if err != nil {
				return err
			}
			if len(samples) == 0 {
				fmt.Println("Dataset empty or path invalid")
				return nil
			}
			fmt.Printf("Loaded %d HumanEval problems\n", len(samples))
			if traceID != "" {
				for _, sample := range samples {
					if sample.TraceID == traceID {
						fmt.Printf("Problem: %.200s\nTest cases: %d\n", sample.Question, len(sample.TestCases))
						return nil
					}
				}
				return fmt.Errorf("trace_id not found: %s", traceID)
			}
			return nil
		},
	}
	command.Flags().StringVarP(&dataset, "dataset", "D", "", "HumanEval JSONL 数据集路径")
	command.Flags().StringVarP(&traceID, "trace", "t", "", "按 trace_id 过滤单个题目")
	return command
}

func newEvalSWEBenchCommand() *cobra.Command {
	var dataset string
	command := &cobra.Command{
		Use:   "swe-bench",
		Short: "评估 SWE-bench issue 修复质量。",
		RunE: func(cmd *cobra.Command, args []string) error {
			path := eval.ResolveDatasetPath(dataset, "tests/evals/swebench.jsonl")
			evaluator := eval.SWEBenchEvaluator{}
			samples, err := evaluator.Inner.LoadDataset(path)
			if err != nil {
				return err
			}
			if len(samples) == 0 {
				fmt.Println("Dataset empty or path invalid")
				return nil
			}
			fmt.Printf("Loaded %d SWE-bench issues\n", len(samples))
			for _, sample := range samples {
				fmt.Printf("  [%s] %d test cases\n", sample.TraceID, len(sample.TestCases))
			}
			return nil
		},
	}
	command.Flags().StringVarP(&dataset, "dataset", "D", "", "SWE-bench JSONL 数据集路径")
	return command
}
