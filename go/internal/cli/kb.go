package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"agentnexus/internal/agent"
	"agentnexus/internal/config"
	"agentnexus/internal/rag"
	"agentnexus/internal/store"
)

func newKBCommand() *cobra.Command {
	command := &cobra.Command{Use: "kb", Short: "知识库管理"}
	command.AddCommand(newKBAddCommand())
	command.AddCommand(newKBListCommand())
	command.AddCommand(newKBSearchCommand())
	command.AddCommand(newKBReconcileCommand())
	command.AddCommand(newKBPrepareCommand())
	return command
}

func openRAG() (*rag.Service, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	catalogStore, err := store.OpenCatalog(cfg.RAGCatalogDBPath)
	if err != nil {
		return nil, nil, err
	}
	catalog, err := rag.NewCatalog(catalogStore.DB)
	if err != nil {
		catalogStore.Close()
		return nil, nil, err
	}
	service := rag.NewService(catalog, rag.NewEmbedder(cfg.EmbeddingModel), cfg.RAGCollectionPrefix, cfg.RAGDefaultNamespace)
	service.Reranker = rag.NewReranker(cfg.RerankerModel)
	service.LLM = agent.NewLLMClient(cfg)
	service.EnableQueryRewrite = cfg.EnableQueryRewrite
	service.EnableMultiQuery = cfg.EnableMultiQuery
	service.RAGMultiQueryCount = cfg.RAGMultiQueryCount
	service.EnableHyDE = cfg.EnableHyDE
	service.HyDEQuestionOnly = cfg.HyDEQuestionOnly
	return service, func() { catalogStore.Close() }, nil
}

func newKBAddCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "add PATH",
		Short: "添加文档到知识库。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			service, closeFn, err := openRAG()
			if err != nil {
				return err
			}
			defer closeFn()
			path, _ := filepath.Abs(args[0])
			info, err := os.Stat(path)
			if err != nil {
				fmt.Printf("Path not found: %s\n", path)
				return nil
			}
			supported := map[string]bool{".pdf": true, ".md": true, ".txt": true, ".html": true,
				".htm": true, ".json": true, ".docx": true, ".xlsx": true}
			ingest := func(filePath string) {
				run, _ := service.Catalog.StartIngestionRun(cfg.RAGDefaultNamespace, filePath)
				document, chunks, err := service.IngestFile(cfg.RAGDefaultNamespace, filePath)
				if err != nil {
					if run.RunID != "" {
						_ = service.Catalog.FinishIngestionRun(run.RunID, "failed", err.Error(), 0, 0, nil)
					}
					fmt.Printf("  - %s: %v\n", filepath.Base(filePath), err)
					return
				}
				if run.RunID != "" {
					_ = service.Catalog.FinishIngestionRun(run.RunID, "completed", "", 1, len(chunks),
						map[string]any{"document_id": document.DocumentID, "format": document.Metadata["format"]})
				}
				fmt.Printf("  + %s (%d chunks)\n", filepath.Base(filePath), len(chunks))
			}
			if info.IsDir() {
				_ = filepath.Walk(path, func(candidate string, entry os.FileInfo, walkErr error) error {
					if walkErr != nil || entry.IsDir() {
						return nil
					}
					if supported[strings.ToLower(filepath.Ext(candidate))] {
						ingest(candidate)
					}
					return nil
				})
			} else {
				ingest(path)
			}
			kb, _ := service.Catalog.GetKnowledgeBase(cfg.RAGDefaultNamespace)
			if kb != nil {
				count, _ := service.Catalog.ChunkCount(kb.KBID)
				fmt.Printf("\nKnowledge base has %d chunks\n", count)
			}
			return nil
		},
	}
}

func newKBListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "查看知识库状态。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			service, closeFn, err := openRAG()
			if err != nil {
				return err
			}
			defer closeFn()
			kb, err := service.Catalog.GetKnowledgeBase(cfg.RAGDefaultNamespace)
			if err != nil || kb == nil {
				fmt.Println("知识库: 0 个文档块")
				fmt.Println("Documents: 0")
				return nil
			}
			count, _ := service.Catalog.ChunkCount(kb.KBID)
			documents, _ := service.Catalog.ListDocuments(kb.KBID)
			fmt.Printf("知识库: %d 个文档块\n", count)
			fmt.Printf("Documents: %d\n", len(documents))
			return nil
		},
	}
}

func newKBSearchCommand() *cobra.Command {
	var topK int
	var view, source, fileFormat, sectionTitle, blockType string
	var pageNumber, headingDepth int
	var hasCode, hasList, noCode, noList bool
	var codeSet, listSet bool
	var pageSet, depthSet bool
	command := &cobra.Command{
		Use:   "search QUERY",
		Short: "搜索知识库。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			service, closeFn, err := openRAG()
			if err != nil {
				return err
			}
			defer closeFn()
			kb, _ := service.Catalog.GetKnowledgeBase(cfg.RAGDefaultNamespace)
			if kb == nil {
				fmt.Println("Knowledge base is empty")
				return nil
			}
			chunks, _ := service.Catalog.ListChunks(kb.KBID)
			if len(chunks) == 0 {
				fmt.Println("Knowledge base is empty")
				return nil
			}
			filters := rag.MetadataFilters{
				SourceURI: source, Format: fileFormat, SectionTitle: sectionTitle, BlockType: blockType,
			}
			if pageSet {
				filters.PageNumber = &pageNumber
			}
			if depthSet {
				filters.HeadingDepth = &headingDepth
			}
			if codeSet {
				filters.HasCode = &hasCode
			}
			if listSet {
				filters.HasList = &hasList
			}
			results, err := service.Search(cfg.RAGDefaultNamespace, args[0], topK, filters, view)
			if err != nil {
				return err
			}
			if len(results) == 0 {
				fmt.Println("No relevant knowledge found")
				return nil
			}
			if service.Reranker == nil {
				fmt.Println("Hybrid ranking: local reranker is unavailable")
			} else {
				fmt.Println("Reranking: local cross-encoder active")
			}
			for index, result := range results {
				display := result.ContextText
				if strings.TrimSpace(display) == "" {
					display = result.Text
				}
				fmt.Printf("[%d] %s score=%.2f\n%s\n", index+1, result.Citation, result.Score, display)
			}
			return nil
		},
	}
	command.Flags().IntVar(&topK, "top-k", 5, "结果数量")
	command.Flags().StringVar(&view, "view", "section", "结果视图")
	command.Flags().StringVarP(&source, "source", "s", "", "按 source_uri 过滤")
	command.Flags().StringVar(&fileFormat, "format", "", "按格式过滤")
	command.Flags().StringVarP(&sectionTitle, "section", "S", "", "按 section_title 过滤")
	command.Flags().IntVar(&pageNumber, "page", 0, "按页码过滤")
	command.Flags().StringVar(&blockType, "block-type", "", "按块类型过滤")
	command.Flags().BoolVar(&hasCode, "has-code", false, "仅包含代码")
	command.Flags().BoolVar(&noCode, "no-code", false, "仅不包含代码")
	command.Flags().BoolVar(&hasList, "has-list", false, "仅包含列表")
	command.Flags().BoolVar(&noList, "no-list", false, "仅不包含列表")
	command.Flags().IntVar(&headingDepth, "heading-depth", 0, "按标题层级过滤")
	command.PreRun = func(cmd *cobra.Command, args []string) {
		codeSet = cmd.Flags().Changed("has-code") || cmd.Flags().Changed("no-code")
		if cmd.Flags().Changed("no-code") {
			hasCode = false
		}
		listSet = cmd.Flags().Changed("has-list") || cmd.Flags().Changed("no-list")
		if cmd.Flags().Changed("no-list") {
			hasList = false
		}
		pageSet = cmd.Flags().Changed("page")
		depthSet = cmd.Flags().Changed("heading-depth")
	}
	return command
}

func newKBReconcileCommand() *cobra.Command {
	var dryRun bool
	command := &cobra.Command{
		Use:   "reconcile",
		Short: "对账 catalog 与向量库。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			service, closeFn, err := openRAG()
			if err != nil {
				return err
			}
			defer closeFn()
			stats, err := service.Reconcile(cfg.RAGDefaultNamespace, !dryRun)
			if err != nil {
				return err
			}
			if dryRun {
				fmt.Printf("待修复: 孤儿向量 %d 个, 缺失向量 %d 个（未做修改）\n", stats["orphans_deleted"], stats["vectors_reembedded"])
			} else {
				fmt.Printf("对账完成: 补删孤儿向量 %d 个, 补嵌缺失向量 %d 个\n", stats["orphans_deleted"], stats["vectors_reembedded"])
			}
			return nil
		},
	}
	command.Flags().BoolVar(&dryRun, "dry-run", false, "只报告不一致数量，不修复")
	return command
}

func newKBPrepareCommand() *cobra.Command {
	var reranker bool
	command := &cobra.Command{
		Use:   "prepare",
		Short: "下载并验证本地知识库模型，重建旧向量索引。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			model, err := rag.PrepareEmbeddingModel(cfg.EmbeddingModel)
			if err != nil {
				return err
			}
			fmt.Printf("✓ Embedding model ready: %v (%v)\n", model["name"], model["path"])
			if reranker {
				model, err := rag.PrepareRerankerModel(cfg.RerankerModel)
				if err != nil {
					return err
				}
				fmt.Printf("✓ Reranker model ready: %v (%v)\n", model["name"], model["path"])
			}
			return nil
		},
	}
	command.Flags().BoolVar(&reranker, "reranker", false, "同时准备可选重排模型")
	return command
}
