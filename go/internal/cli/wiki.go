package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"agentnexus/internal/config"
	"agentnexus/internal/rag"
	"agentnexus/internal/store"
	"agentnexus/internal/wiki"
)

func openWiki() (*wiki.Service, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	catalogStore, err := store.OpenCatalog(cfg.RAGCatalogDBPath)
	if err != nil {
		return nil, nil, err
	}
	ragCatalog, err := rag.NewCatalog(catalogStore.DB)
	if err != nil {
		catalogStore.Close()
		return nil, nil, err
	}
	embedder := rag.NewEmbedder(cfg.EmbeddingModel)
	ragService := rag.NewService(ragCatalog, embedder, cfg.RAGCollectionPrefix, cfg.RAGDefaultNamespace)
	ragService.Reranker = rag.NewReranker(cfg.RerankerModel)
	service := wiki.NewService(wiki.NewStore(catalogStore.DB), ragService, cfg, embedder)
	return service, func() { catalogStore.Close() }, nil
}

func newWikiCommand() *cobra.Command {
	command := &cobra.Command{Use: "wiki", Short: "混合 Wiki + RAG 知识系统"}
	command.AddCommand(newWikiInitCommand())
	command.AddCommand(newWikiIngestCommand())
	command.AddCommand(newWikiQueryCommand())
	command.AddCommand(newWikiLintCommand())
	command.AddCommand(newWikiStatsCommand())
	command.AddCommand(newWikiBackfillCommand())
	command.AddCommand(newWikiFullCheckCommand())
	command.AddCommand(newWikiCalibrateCommand())
	command.AddCommand(newWikiReviewCommand())
	return command
}

func newWikiInitCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init NAMESPACE",
		Short: "为 RAG 命名空间初始化 wiki。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			stats, err := service.InitializeNamespace(args[0])
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			fmt.Printf("Wiki initialized for namespace '%s'\n", args[0])
			fmt.Printf("  Existing pages: %d\n", stats["page_count"])
			fmt.Printf("  Existing statements: %d\n", stats["statement_count"])
			return nil
		},
	}
}

func newWikiIngestCommand() *cobra.Command {
	var namespace, pageType string
	command := &cobra.Command{
		Use:   "ingest SOURCE",
		Short: "将源文档摄取进 wiki。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := os.ReadFile(args[0])
			if err != nil {
				fmt.Printf("Source file not found: %s\n", args[0])
				os.Exit(1)
			}
			content := string(raw)
			if text, _, _, loadErr := rag.LoadDocumentData(raw, args[0]); loadErr == nil {
				content = text
			}
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			fmt.Printf("Ingesting %s into wiki...\n", args[0])
			page, err := service.Ingest(content, args[0], namespace, pageType)
			if err != nil {
				return err
			}
			fmt.Printf("✓ Created page '%s'\n", page.Title)
			fmt.Printf("  Page ID: %s\n", page.PageID)
			fmt.Printf("  Statements: %d\n", len(page.Statements))
			fmt.Printf("  Confidence: %s\n", page.Confidence)
			return nil
		},
	}
	command.Flags().StringVarP(&namespace, "namespace", "n", "default", "RAG 命名空间")
	command.Flags().StringVarP(&pageType, "type", "t", "concept", "页面类型")
	return command
}

func newWikiQueryCommand() *cobra.Command {
	var namespace string
	var ragFallback bool
	var topK int
	command := &cobra.Command{
		Use:   "query QUESTION",
		Short: "基于置信度路由查询 wiki。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.Query(args[0], namespace, ragFallback)
			if err != nil {
				return err
			}
			if result.UsedWiki {
				fmt.Printf("Wiki Answer (confidence: %s, decision: %s)\n", result.Confidence, result.Decision)
				fmt.Println(result.Answer)
				if result.Disclaimer != "" {
					fmt.Printf("\n⚠ %s\n", result.Disclaimer)
				}
				if len(result.SourceChunks) > 0 {
					shown := result.SourceChunks
					if len(shown) > 5 {
						shown = shown[:5]
					}
					fmt.Printf("\nSource chunks: %s\n", strings.Join(shown, ", "))
				}
			} else {
				fmt.Println("RAG Fallback")
				if len(result.RAGResults) == 0 {
					fmt.Println("No results found.")
				} else {
					limit := topK
					if limit > len(result.RAGResults) {
						limit = len(result.RAGResults)
					}
					for index := 0; index < limit; index++ {
						item := result.RAGResults[index]
						text := item.Text
						if len([]rune(text)) > 200 {
							text = string([]rune(text)[:200])
						}
						fmt.Printf("\n%d. (score: %.3f) %s...\n", index+1, item.Score, text)
					}
				}
			}
			return nil
		},
	}
	command.Flags().StringVarP(&namespace, "namespace", "n", "default", "RAG 命名空间")
	command.Flags().BoolVarP(&ragFallback, "rag-fallback", "r", false, "强制回退到 RAG")
	command.Flags().IntVarP(&topK, "top-k", "k", 5, "结果数量")
	return command
}

func newWikiLintCommand() *cobra.Command {
	var namespace string
	command := &cobra.Command{
		Use:   "lint",
		Short: "运行 wiki 健康检查（一致性、漂移、覆盖率）。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			items, err := service.Lint(namespace, true)
			if err != nil {
				return err
			}
			if len(items) == 0 {
				fmt.Println("✓ No issues found")
				return nil
			}
			fmt.Printf("Found %d issues:\n", len(items))
			for _, item := range items {
				fmt.Printf("  P%d %s\n", item["priority"], item["description"])
			}
			fmt.Println("\nItems added to review queue.")
			return nil
		},
	}
	command.Flags().StringVarP(&namespace, "namespace", "n", "default", "RAG 命名空间")
	return command
}

func newWikiStatsCommand() *cobra.Command {
	var namespace string
	command := &cobra.Command{
		Use:   "stats",
		Short: "显示 wiki 健康统计。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			stats, err := service.Stats(namespace)
			if err != nil {
				return err
			}
			fmt.Printf("Pages: %v\n", stats["pages"])
			fmt.Printf("Statements: %v\n", stats["statements"])
			fmt.Printf("Pending reviews: %v\n", stats["pending_reviews"])
			return nil
		},
	}
	command.Flags().StringVarP(&namespace, "namespace", "n", "default", "RAG 命名空间")
	return command
}

func newWikiBackfillCommand() *cobra.Command {
	var namespace string
	command := &cobra.Command{
		Use:   "backfill",
		Short: "从零重建 wiki。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			result, err := service.Backfill(namespace)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			fmt.Printf("created=%d deleted=%d errors=%d\n", result["created"], result["deleted"], result["errors"])
			return nil
		},
	}
	command.Flags().StringVarP(&namespace, "namespace", "n", "default", "RAG 命名空间")
	return command
}

func newWikiFullCheckCommand() *cobra.Command {
	var namespace string
	command := &cobra.Command{
		Use:   "full-check",
		Short: "运行完整 wiki 健康检查（stats + lint）。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			stats, _ := service.Stats(namespace)
			items, _ := service.Lint(namespace, false)
			fmt.Printf("Pages: %v | Statements: %v | Issues: %d\n", stats["pages"], stats["statements"], len(items))
			for _, item := range items {
				fmt.Printf("  P%d %s\n", item["priority"], item["description"])
			}
			return nil
		},
	}
	command.Flags().StringVarP(&namespace, "namespace", "n", "default", "RAG 命名空间")
	return command
}

func newWikiReviewCommand() *cobra.Command {
	command := &cobra.Command{Use: "review", Short: "审查队列管理"}
	var status string
	var limit int
	list := &cobra.Command{
		Use:   "list",
		Short: "列出审查队列条目。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			items, err := service.Store.ListReviewItems(status, limit)
			if err != nil {
				return err
			}
			if len(items) == 0 {
				fmt.Printf("No %s review items.\n", status)
				return nil
			}
			fmt.Printf("Review Queue (%s)\n", status)
			for _, item := range items {
				fmt.Printf("%s  P%d  %s  %s\n", item.ItemID, item.Priority, item.PageID, item.Description)
			}
			return nil
		},
	}
	list.Flags().StringVarP(&status, "status", "s", "pending", "按状态过滤")
	list.Flags().IntVarP(&limit, "limit", "l", 20, "最多显示的条目数")
	resolve := &cobra.Command{
		Use:   "resolve ITEM_ID",
		Short: "解决一个审查条目。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			if err := service.Store.ResolveReviewItem(args[0]); err != nil {
				return err
			}
			fmt.Printf("✓ Resolved %s\n", args[0])
			return nil
		},
	}
	process := &cobra.Command{
		Use:   "process",
		Short: "处理逾期的审查条目（自动降级）。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			actions, err := service.ProcessOverdueReviews()
			if err != nil {
				return err
			}
			if len(actions) == 0 {
				fmt.Println("No overdue items.")
				return nil
			}
			fmt.Printf("Processed %d overdue items.\n", len(actions))
			return nil
		},
	}
	command.AddCommand(list, resolve, process)
	return command
}

func newWikiCalibrateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "calibrate SAMPLE_FILE",
		Short: "用人工标注样本运行阈值校准。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := os.ReadFile(args[0])
			if err != nil {
				fmt.Printf("Sample file not found: %s\n", args[0])
				os.Exit(1)
			}
			samples, err := wiki.ParseCalibrationSamples(raw)
			if err != nil {
				return err
			}
			service, closeFn, err := openWiki()
			if err != nil {
				return err
			}
			defer closeFn()
			fmt.Printf("Running calibration with %d samples...\n", len(samples))
			result := service.Calibrate(samples)
			printJSON(result)
			return nil
		},
	}
}
