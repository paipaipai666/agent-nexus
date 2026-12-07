package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"time"

	"github.com/spf13/cobra"

	"agentnexus/internal/config"
	"agentnexus/internal/store"
	"agentnexus/internal/trace"
)

func newSessionsCommand() *cobra.Command {
	var limit int
	var restore string
	command := &cobra.Command{
		Use:   "sessions",
		Short: "列出最近的聊天会话，或恢复指定会话。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			workspace, err := os.Getwd()
			if err != nil {
				return err
			}
			memory, err := store.OpenMemory(cfg.MemoryDBPath)
			if err != nil {
				return err
			}
			defer memory.Close()
			if restore != "" {
				belongs, err := memory.SessionBelongsToWorkspace(restore, workspace)
				if err != nil {
					return err
				}
				if !belongs {
					fmt.Printf("Session not found in this directory: %s\n", restore)
					return fmt.Errorf("session not found")
				}
				return runTUI(restore)
			}
			sessions, err := memory.FindRecentSessions(workspace, limit, "", 0)
			if err != nil {
				return err
			}
			if len(sessions) == 0 {
				fmt.Println("No previous sessions found in this directory.")
				return nil
			}
			rows := [][]string{{"Session ID", "Last Message", "Preview"}}
			for _, session := range sessions {
				last := session.LastMessageAt
				if last == "" {
					last = session.UpdatedAt
				}
				preview := session.Preview
				if len([]rune(preview)) > 60 {
					preview = string([]rune(preview)[:57]) + "..."
				}
				rows = append(rows, []string{session.SessionID, last, preview})
			}
			printTable("Recent Chat Sessions", rows)
			fmt.Println()
			fmt.Println("Use `nexus --continue=<session_id>` or `nexus sessions --restore=<session_id>` to resume a session.")
			return nil
		},
	}
	command.Flags().IntVarP(&limit, "limit", "n", 10, "最多显示的会话数")
	command.Flags().StringVarP(&restore, "restore", "r", "", "按 ID 恢复指定会话")
	return command
}

func newLogsCommand() *cobra.Command {
	command := &cobra.Command{Use: "logs", Short: "Trace 日志查看器"}
	var days int
	list := &cobra.Command{
		Use:   "list",
		Short: "列出历史 trace 记录。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			spans := trace.ReadSpans(cfg.TracesDir, days)
			if len(spans) == 0 {
				fmt.Printf("No trace records in the last %d days\n", days)
				return nil
			}
			type info struct {
				spans, tokens int
				first, last   float64
				status        string
			}
			traces := map[string]*info{}
			order := []string{}
			for _, span := range spans {
				traceID := span.TraceID
				if traceID == "" {
					traceID = "unknown"
				}
				entry, exists := traces[traceID]
				if !exists {
					entry = &info{first: 1e18, status: "ok"}
					traces[traceID] = entry
					order = append(order, traceID)
				}
				entry.spans++
				if input, ok := numberMeta(span.Metadata, "input_tokens"); ok {
					entry.tokens += int(input)
				}
				if output, ok := numberMeta(span.Metadata, "output_tokens"); ok {
					entry.tokens += int(output)
				}
				if span.StartTime < entry.first {
					entry.first = span.StartTime
				}
				if span.EndTime > entry.last {
					entry.last = span.EndTime
				}
				if status, _ := span.Metadata["status"].(string); status == "error" {
					entry.status = "error"
				}
			}
			sort.Slice(order, func(i, j int) bool { return traces[order[i]].first > traces[order[j]].first })
			rows := [][]string{{"Trace ID", "Time", "Spans", "Token", "Latency(ms)", "Status"}}
			for _, traceID := range order {
				entry := traces[traceID]
				date := ""
				if entry.first < 1e18 {
					date = time.Unix(0, int64(entry.first*1e9)).Format("01-02 15:04")
				}
				status := "✓"
				if entry.status == "error" {
					status = "✗"
				}
				rows = append(rows, []string{
					traceID, date, fmt.Sprintf("%d", entry.spans), fmt.Sprintf("%d", entry.tokens),
					fmt.Sprintf("%.0f", (entry.last-entry.first)*1000), status,
				})
			}
			printTable(fmt.Sprintf("Historical Traces (Last %d Days)", days), rows)
			return nil
		},
	}
	list.Flags().IntVarP(&days, "days", "d", 7, "回溯最近 N 天的 trace")
	var traceID string
	view := &cobra.Command{
		Use:   "view",
		Short: "查看指定 trace 的完整 span 树。",
		RunE: func(cmd *cobra.Command, args []string) error {
			if traceID == "" {
				return fmt.Errorf("--trace-id is required")
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			spans := trace.ReadSpans(cfg.TracesDir, 0)
			byID := map[string]trace.Span{}
			children := map[string][]trace.Span{}
			roots := []trace.Span{}
			for _, span := range spans {
				if span.TraceID != traceID {
					continue
				}
				byID[span.SpanID] = span
			}
			for _, span := range byID {
				if span.ParentSpanID != "" {
					if _, exists := byID[span.ParentSpanID]; exists {
						children[span.ParentSpanID] = append(children[span.ParentSpanID], span)
						continue
					}
				}
				roots = append(roots, span)
			}
			if len(byID) == 0 {
				fmt.Printf("Trace not found: %s\n", traceID)
				return nil
			}
			errorCount := 0
			for _, span := range byID {
				if status, _ := span.Metadata["status"].(string); status == "error" {
					errorCount++
				}
			}
			fmt.Printf("Trace: %s\n", traceID)
			fmt.Printf("Total spans: %d\n", len(byID))
			fmt.Printf("Errors: %d spans\n\n", errorCount)
			var render func(span trace.Span, depth int)
			render = func(span trace.Span, depth int) {
				label := span.Name
				details := []string{}
				if span.LatencyMS != 0 {
					details = append(details, fmt.Sprintf("%.2fms", span.LatencyMS))
				}
				if model, ok := span.Metadata["model"].(string); ok && model != "" {
					details = append(details, model)
				}
				if input, ok := numberMeta(span.Metadata, "input_tokens"); ok {
					output, _ := numberMeta(span.Metadata, "output_tokens")
					if input != 0 || output != 0 {
						details = append(details, fmt.Sprintf("%.0f+%.0f tok", input, output))
					}
				}
				if len(details) > 0 {
					label += " (" + strings.Join(details, ", ") + ")"
				}
				fmt.Printf("%s%s\n", strings.Repeat("  ", depth), label)
				sort.Slice(children[span.SpanID], func(i, j int) bool {
					return children[span.SpanID][i].StartTime < children[span.SpanID][j].StartTime
				})
				for _, child := range children[span.SpanID] {
					render(child, depth+1)
				}
			}
			for _, root := range roots {
				render(root, 0)
			}
			return nil
		},
	}
	view.Flags().StringVarP(&traceID, "trace-id", "t", "", "要查看的 Trace ID")
	command.AddCommand(list, view)
	return command
}

func numberMeta(metadata map[string]any, key string) (float64, bool) {
	value, exists := metadata[key]
	if !exists {
		return 0, false
	}
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	default:
		return 0, false
	}
}

func newStatsCommand() *cobra.Command {
	var days int
	command := &cobra.Command{
		Use:   "stats",
		Short: "显示 token 成本统计。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			spans := trace.ReadSpans(cfg.TracesDir, days)
			tasks := 0
			successes := 0
			inputTokens := 0
			outputTokens := 0
			toolCalls := 0
			toolErrors := 0
			cacheHit := 0
			cacheMiss := 0
			latencies := []float64{}
			type modelInfo struct {
				tasks, input, output int
			}
			byModel := map[string]*modelInfo{}
			for _, span := range spans {
				switch span.Name {
				case "task":
					tasks++
					latencies = append(latencies, span.LatencyMS)
					if status, _ := span.Metadata["status"].(string); status != "error" {
						successes++
					}
				case "llm":
					model, _ := span.Metadata["model"].(string)
					if model == "" {
						model = "(unknown)"
					}
					entry := byModel[model]
					if entry == nil {
						entry = &modelInfo{}
						byModel[model] = entry
					}
					entry.tasks++
					if input, ok := numberMeta(span.Metadata, "input_tokens"); ok {
						inputTokens += int(input)
						entry.input += int(input)
					}
					if output, ok := numberMeta(span.Metadata, "output_tokens"); ok {
						outputTokens += int(output)
						entry.output += int(output)
					}
					if hit, ok := numberMeta(span.Metadata, "cache_hit_tokens"); ok {
						cacheHit += int(hit)
					}
					if miss, ok := numberMeta(span.Metadata, "cache_miss_tokens"); ok {
						cacheMiss += int(miss)
					}
				case "tool":
					toolCalls++
					if status, _ := span.Metadata["status"].(string); status == "error" {
						toolErrors++
					}
				}
			}
			if tasks == 0 {
				fmt.Printf("No task data in the last %d days\n", days)
				return nil
			}
			cost := (float64(inputTokens)*10 + float64(outputTokens)*30) / 1e6
			sort.Float64s(latencies)
			p95 := latencies[len(latencies)-1]
			if index := int(float64(len(latencies)) * 0.95); index < len(latencies) {
				p95 = latencies[index]
			}
			fmt.Printf("Total tasks: %d\n", tasks)
			fmt.Printf("Task success rate: %.1f%% (%d/%d)\n", 100*float64(successes)/float64(tasks), successes, tasks)
			fmt.Printf("Total tokens: input %d / output %d\n", inputTokens, outputTokens)
			fmt.Printf("Total cost: CNY %.4f\n", cost)
			fmt.Printf("Latency: avg %.0fms | P95 %.0fms | max %.0fms\n",
				latencies[len(latencies)/2], p95, latencies[len(latencies)-1])
			fmt.Printf("Est. CNY/task: CNY %.4f\n", cost/float64(tasks))
			if toolCalls > 0 {
				fmt.Printf("Tool calls: %d total, %d errors (%.1f%% failure rate)\n",
					toolCalls, toolErrors, 100*float64(toolErrors)/float64(toolCalls))
			}
			if cacheHit+cacheMiss > 0 {
				fmt.Printf("Prompt cache hit rate: %.1f%%\n", 100*float64(cacheHit)/float64(cacheHit+cacheMiss))
				fmt.Printf("Cache hit tokens: %d / %d\n", cacheHit, cacheHit+cacheMiss)
			}
			if len(byModel) > 0 {
				rows := [][]string{{"Model", "Tasks", "Input Token", "Output Token", "Cost (CNY)"}}
				names := make([]string, 0, len(byModel))
				for name := range byModel {
					names = append(names, name)
				}
				sort.Strings(names)
				for _, name := range names {
					entry := byModel[name]
					rows = append(rows, []string{
						name, fmt.Sprintf("%d", entry.tasks), fmt.Sprintf("%d", entry.input),
						fmt.Sprintf("%d", entry.output),
						fmt.Sprintf("%.4f", (float64(entry.input)*10+float64(entry.output)*30)/1e6),
					})
				}
				printTable("By Model", rows)
			}
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 7, "统计最近 N 天")
	return command
}

func newAuditCommand() *cobra.Command {
	var limit int
	var tool string
	command := &cobra.Command{
		Use:   "audit",
		Short: "显示工具调用审计日志。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			spans := trace.ReadSpans(cfg.TracesDir, 7)
			entries := []trace.Span{}
			for _, span := range spans {
				if span.Name != "tool" {
					continue
				}
				name, _ := span.Input["tool_name"].(string)
				if tool != "" && name != tool {
					continue
				}
				entries = append(entries, span)
			}
			sort.Slice(entries, func(i, j int) bool { return entries[i].StartTime > entries[j].StartTime })
			if len(entries) == 0 {
				fmt.Println("No audit records")
				return nil
			}
			if limit > 0 && len(entries) > limit {
				entries = entries[:limit]
			}
			rows := [][]string{{"TOOL", "CALLER", "RESULT", "DURATION_MS"}}
			for _, span := range entries {
				name, _ := span.Input["tool_name"].(string)
				caller, _ := span.Input["caller"].(string)
				result, _ := span.Output["result_summary"].(string)
				if len([]rune(result)) > 60 {
					result = string([]rune(result)[:60]) + "..."
				}
				rows = append(rows, []string{name, caller, result, fmt.Sprintf("%.1f", span.LatencyMS)})
			}
			printTable("Tool Audit", rows)
			return nil
		},
	}
	command.Flags().IntVarP(&limit, "limit", "n", 20, "显示的条目数")
	command.Flags().StringVarP(&tool, "tool", "t", "", "按工具名过滤")
	return command
}

func printTable(title string, rows [][]string) {
	fmt.Println(title)
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for index, cell := range row {
			if len([]rune(cell)) > widths[index] {
				widths[index] = len([]rune(cell))
			}
		}
	}
	for _, row := range rows {
		parts := make([]string, len(row))
		for index, cell := range row {
			padding := widths[index] - len([]rune(cell))
			parts[index] = cell + strings.Repeat(" ", padding)
		}
		fmt.Println(strings.Join(parts, "  "))
	}
}
