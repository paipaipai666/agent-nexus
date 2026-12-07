package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/spf13/cobra"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/memory"
	"agentnexus/internal/store"
)

func openMemoryCLI() (*memory.LongTerm, *store.MemoryStore, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, nil, err
	}
	memoryStore, err := store.OpenMemory(cfg.MemoryDBPath)
	if err != nil {
		return nil, nil, nil, err
	}
	longTerm, err := memory.NewLongTerm(memoryStore.DB, cfg.MaxMemories, cfg.MemoryTTLDays, nil)
	if err != nil {
		memoryStore.Close()
		return nil, nil, nil, err
	}
	return longTerm, memoryStore, func() { memoryStore.Close() }, nil
}

func newMemoryCommand() *cobra.Command {
	command := &cobra.Command{Use: "memory", Short: "记忆管理"}
	command.AddCommand(newMemoryListCommand())
	command.AddCommand(newMemoryClearCommand())
	command.AddCommand(newMemoryProjectCommand())
	command.AddCommand(newMemoryPendingCommand())
	command.AddCommand(newMemoryApproveCommand())
	command.AddCommand(newMemoryRejectCommand())
	command.AddCommand(newMemoryStatsCommand())
	command.AddCommand(newMemoryReflectCommand())
	return command
}

func newMemoryListCommand() *cobra.Command {
	var limit int
	command := &cobra.Command{
		Use:   "list",
		Short: "列出长期记忆。",
		RunE: func(cmd *cobra.Command, args []string) error {
			longTerm, _, closeFn, err := openMemoryCLI()
			if err != nil {
				return err
			}
			defer closeFn()
			rows, err := longTerm.ListRecent(limit)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				fmt.Println("No memories")
				return nil
			}
			fmt.Println("Long-term Memory")
			for _, row := range rows {
				fmt.Printf("#%v [%v] %v (importance=%.2f, accessed=%v)\n",
					row["id"], row["category"], row["content"], row["effective_importance"], row["access_count"])
			}
			return nil
		},
	}
	command.Flags().IntVar(&limit, "limit", 10, "显示条目数")
	return command
}

func newMemoryClearCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "clear",
		Short: "清空所有长期记忆。",
		RunE: func(cmd *cobra.Command, args []string) error {
			longTerm, _, closeFn, err := openMemoryCLI()
			if err != nil {
				return err
			}
			defer closeFn()
			if err := longTerm.ClearAll(); err != nil {
				return err
			}
			fmt.Println("All memories cleared")
			return nil
		},
	}
}

func newMemoryProjectCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "project",
		Short: "显示当前项目的 .agentnexus/ 项目记忆索引与状态。",
		RunE: func(cmd *cobra.Command, args []string) error {
			workspace, _ := os.Getwd()
			project, err := memory.NewProjectMemory(workspace)
			if err != nil {
				return err
			}
			context := project.FormatContext()
			if context == "" {
				fmt.Printf("Project memory is empty (%s)\n", filepath.Join(workspace, ".agentnexus"))
				return nil
			}
			fmt.Println(context)
			return nil
		},
	}
}

func newMemoryPendingCommand() *cobra.Command {
	var limit int
	command := &cobra.Command{
		Use:   "pending",
		Short: "列出待确认的记忆提案。",
		RunE: func(cmd *cobra.Command, args []string) error {
			longTerm, _, closeFn, err := openMemoryCLI()
			if err != nil {
				return err
			}
			defer closeFn()
			rows, err := longTerm.ListPending("pending", limit)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				fmt.Println("No pending memories")
				return nil
			}
			fmt.Println("Pending Memories (quarantine)")
			for _, row := range rows {
				fmt.Printf("#%v [%v/%v] %v\n", row["id"], row["scope"], row["category"], row["content"])
			}
			return nil
		},
	}
	command.Flags().IntVar(&limit, "limit", 20, "显示条目数")
	return command
}

func newMemoryApproveCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "approve PENDING_ID",
		Short: "批准一条待确认记忆。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := strconv.ParseInt(args[0], 10, 64)
			if err != nil {
				return err
			}
			longTerm, _, closeFn, err := openMemoryCLI()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := longTerm.ApprovePending(id)
			if err != nil {
				return err
			}
			if result["status"] == "error" {
				fmt.Println(result["error"])
				os.Exit(1)
			}
			fmt.Printf("✓ Approved pending memory #%d (%v)\n", id, result["scope"])
			return nil
		},
	}
}

func newMemoryRejectCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "reject PENDING_ID",
		Short: "拒绝一条待确认记忆。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := strconv.ParseInt(args[0], 10, 64)
			if err != nil {
				return err
			}
			longTerm, _, closeFn, err := openMemoryCLI()
			if err != nil {
				return err
			}
			defer closeFn()
			pending, err := longTerm.GetPending(id)
			if err != nil {
				return err
			}
			if pending == nil {
				fmt.Printf("pending id %d not found\n", id)
				os.Exit(1)
			}
			if err := longTerm.SetPendingStatus(id, "rejected"); err != nil {
				return err
			}
			fmt.Printf("Rejected pending memory #%d\n", id)
			return nil
		},
	}
}

func newMemoryStatsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "记忆库健康指标。",
		RunE: func(cmd *cobra.Command, args []string) error {
			longTerm, _, closeFn, err := openMemoryCLI()
			if err != nil {
				return err
			}
			defer closeFn()
			stats, err := longTerm.StatsDetailed()
			if err != nil {
				return err
			}
			fmt.Printf("Total: %v\n", stats["total"])
			fmt.Printf("Never accessed: %v (%.1f%%)\n", stats["never_accessed"], floatValue(stats["never_accessed_rate"])*100)
			fmt.Printf("Superseded: %v\n", stats["superseded"])
			fmt.Printf("Pending: %v\n", stats["pending"])
			return nil
		},
	}
}

func floatValue(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	default:
		return 0
	}
}

func newMemoryReflectCommand() *cobra.Command {
	var days, maxMemories int
	command := &cobra.Command{
		Use:   "reflect",
		Short: "运行记忆整理，将近期笔记归纳为待确认提案。",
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
			result := runtime.ReflectMemory(days, maxMemories)
			printJSON(result)
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 7, "回溯最近 N 天")
	command.Flags().IntVar(&maxMemories, "max-memories", 50, "最多分析的记忆数")
	return command
}
