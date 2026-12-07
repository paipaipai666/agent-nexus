package rag

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
)

type Service struct {
	Catalog            *Catalog
	Embedder           Embedder
	CollectionPrefix   string
	DefaultNamespace   string
	Reranker           Reranker
	LLM                QueryCompleter
	EnableQueryRewrite bool
	EnableMultiQuery   bool
	RAGMultiQueryCount int
	EnableHyDE         bool
	HyDEQuestionOnly   bool
	indexMu            sync.Mutex
	indexed            map[string]bool
}

func NewService(catalog *Catalog, embedder Embedder, prefix, defaultNamespace string) *Service {
	if prefix == "" {
		prefix = "kb_"
	}
	if defaultNamespace == "" {
		defaultNamespace = "default"
	}
	return &Service{Catalog: catalog, Embedder: embedder, CollectionPrefix: prefix, DefaultNamespace: defaultNamespace}
}

func (s *Service) IngestFile(namespace, path string) (Document, []Chunk, error) {
	text, format, metadata, err := LoadDocument(path)
	if err != nil {
		return Document{}, nil, err
	}
	return s.IngestText(namespace, path, text, format, metadata)
}

func (s *Service) IngestText(namespace, sourceURI, text, format string, metadata map[string]any) (Document, []Chunk, error) {
	kb, err := s.Catalog.EnsureKnowledgeBase(namespace, s.CollectionPrefix, s.DefaultNamespace)
	if err != nil {
		return Document{}, nil, err
	}
	sourceID := makeSourceID(sourceURI)
	docMetadata := map[string]any{"source_uri": sourceURI, "format": format}
	for key, value := range metadata {
		docMetadata[key] = value
	}
	version := makeDocumentVersion(sourceID, text, docMetadata)
	document := Document{
		DocumentID: version, KBID: kb.KBID, SourceID: sourceID, SourceURI: sourceURI,
		DocumentVersion: version, Content: text, RawText: text, IndexedText: text,
		SparseText: text, Sections: []any{}, Metadata: docMetadata,
	}
	chunks := ChunkDocument(document, "recursive", 512, 50)
	existing, _ := s.Catalog.ListDocuments(kb.KBID)
	for _, old := range existing {
		if old.SourceID == sourceID && old.DocumentID != document.DocumentID {
			_ = s.Catalog.DeleteDocument(old.DocumentID)
		}
	}
	if err := s.Catalog.UpsertDocument(document); err != nil {
		return Document{}, nil, err
	}
	if err := s.Catalog.UpsertChunks(chunks); err != nil {
		return Document{}, nil, err
	}
	for _, chunk := range chunks {
		if s.Embedder == nil {
			continue
		}
		vector, err := s.Embedder.Encode(chunk.IndexedText, true)
		if err != nil {
			continue
		}
		_ = s.Catalog.UpsertVector(kb.CollectionName, chunk.ChunkID, vector, chunk.Text, chunk.Metadata)
	}
	return document, chunks, nil
}

type MetadataFilters struct {
	SourceURI    string
	Format       string
	SectionTitle string
	PageNumber   *int
	BlockType    string
	HasCode      *bool
	HasList      *bool
	HeadingDepth *int
}

func (s *Service) queryExpansionEnabled() bool {
	return s.LLM != nil && (s.EnableQueryRewrite || s.EnableMultiQuery || s.EnableHyDE)
}

func (s *Service) Search(namespace, query string, topK int, filters MetadataFilters, view string) ([]SearchResult, error) {
	if !s.queryExpansionEnabled() {
		return s.searchSingleQuery(namespace, query, topK, filters, view)
	}
	queries := s.ExpandQueries(query)
	hypothetical := s.GenerateHypotheticalDocument(query)
	type scored struct {
		result SearchResult
		score  float64
	}
	fused := map[string]*scored{}
	add := func(results []SearchResult, weight float64) {
		for rank, result := range results {
			entry := fused[result.ID]
			if entry == nil {
				copy := result
				entry = &scored{result: copy}
				fused[result.ID] = entry
			}
			entry.score += weight / float64(60+rank+1)
		}
	}
	for _, variant := range queries {
		results, err := s.searchSingleQuery(namespace, variant, max(topK*3, 20), filters, view)
		if err != nil {
			return nil, err
		}
		add(results, 1)
	}
	if hypothetical != "" {
		results, err := s.searchSingleQuery(namespace, hypothetical, max(topK*3, 20), filters, view)
		if err == nil {
			add(results, 0.5)
		}
	}
	ranked := make([]*scored, 0, len(fused))
	for _, entry := range fused {
		ranked = append(ranked, entry)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score == ranked[j].score {
			return ranked[i].result.ID < ranked[j].result.ID
		}
		return ranked[i].score > ranked[j].score
	})
	if len(ranked) > topK {
		ranked = ranked[:topK]
	}
	out := make([]SearchResult, 0, len(ranked))
	for _, entry := range ranked {
		entry.result.Score = entry.score
		out = append(out, entry.result)
	}
	return out, nil
}

func (s *Service) searchSingleQuery(namespace, query string, topK int, filters MetadataFilters, view string) ([]SearchResult, error) {
	if topK <= 0 {
		topK = 5
	}
	kb, err := s.Catalog.GetKnowledgeBase(namespace)
	if err != nil || kb == nil {
		return []SearchResult{}, err
	}
	chunks, err := s.Catalog.ListChunks(kb.KBID)
	if err != nil {
		return nil, err
	}
	chunks = filterChunks(chunks, filters)
	if len(chunks) == 0 {
		return []SearchResult{}, nil
	}
	s.ensureIndexed(kb, chunks)
	byID := map[string]Chunk{}
	for _, chunk := range chunks {
		byID[chunk.ChunkID] = chunk
	}
	dense := []struct {
		ID    string
		Score float64
	}{}
	if s.Embedder != nil {
		queryVector, err := s.Embedder.Encode(query, true)
		if err == nil {
			dense, _ = s.Catalog.QueryVectors(kb.CollectionName, queryVector, max(topK*10, 50))
		}
	}
	sparse := bm25Search(query, chunks, topK*2)
	fused := reciprocalRankFusion(dense, sparse, 60)
	type scored struct {
		id    string
		score float64
	}
	ranked := []scored{}
	for id, score := range fused {
		chunk, ok := byID[id]
		if !ok {
			continue
		}
		ranked = append(ranked, scored{id: id, score: score + structuralBoost(query, chunk)})
	}
	sort.Slice(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	limit := topK * 2
	if limit > len(ranked) {
		limit = len(ranked)
	}
	results := []SearchResult{}
	for _, item := range ranked[:limit] {
		chunk := byID[item.id]
		text := chunk.Text
		contextText := text
		if view != "chunk" {
			contextText = s.contextText(chunk, chunks)
		}
		metadata := cloneMetadata(chunk.Metadata)
		metadata["source_uri"] = stringValueFrom(metadata["source_uri"])
		results = append(results, SearchResult{
			ID: chunk.ChunkID, Text: text, Score: math.Round(item.score*1000) / 1000,
			Source: "rrf", Metadata: metadata, ContextText: contextText,
			Citation: citation(chunk),
		})
	}
	if s.Reranker != nil && len(results) > 1 {
		for index := range results {
			score, err := s.Reranker.Score(query, results[index].Text)
			if err == nil {
				results[index].Score = math.Round(float64(score)*1000) / 1000
				results[index].Source = "rerank"
			}
		}
		sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	}
	if len(results) > topK {
		results = results[:topK]
	}
	return results, nil
}

func filterChunks(chunks []Chunk, filters MetadataFilters) []Chunk {
	out := []Chunk{}
	for _, chunk := range chunks {
		metadata := chunk.Metadata
		if filters.SourceURI != "" && stringValueFrom(metadata["source_uri"]) != filters.SourceURI {
			continue
		}
		if filters.Format != "" && stringValueFrom(metadata["format"]) != filters.Format {
			continue
		}
		if filters.SectionTitle != "" && stringValueFrom(metadata["section_title"]) != filters.SectionTitle {
			continue
		}
		if filters.BlockType != "" && stringValueFrom(metadata["block_type"]) != filters.BlockType {
			continue
		}
		if filters.PageNumber != nil && (chunk.PageNumber == nil || *chunk.PageNumber != *filters.PageNumber) {
			continue
		}
		if filters.HasCode != nil {
			value, _ := metadata["has_code"].(bool)
			if value != *filters.HasCode {
				continue
			}
		}
		if filters.HasList != nil {
			value, _ := metadata["has_list"].(bool)
			if value != *filters.HasList {
				continue
			}
		}
		if filters.HeadingDepth != nil {
			value, _ := metadataInt(metadata["heading_depth"])
			if value != *filters.HeadingDepth {
				continue
			}
		}
		out = append(out, chunk)
	}
	return out
}

func reciprocalRankFusion(dense []struct {
	ID    string
	Score float64
}, sparse []struct {
	ID    string
	Score float64
}, k int) map[string]float64 {
	scores := map[string]float64{}
	for rank, item := range dense {
		scores[item.ID] += 1.0 / float64(k+rank+1)
	}
	for rank, item := range sparse {
		scores[item.ID] += 1.0 / float64(k+rank+1)
	}
	return scores
}

var bm25TokenPattern = regexp.MustCompile(`[\x{4e00}-\x{9fff}]+|[a-z0-9_]+`)

func bm25Tokens(text string) []string {
	text = strings.ToLower(text)
	raw := bm25TokenPattern.FindAllString(text, -1)
	out := []string{}
	for _, token := range raw {
		if cjkPattern.MatchString(token) {
			runes := []rune(token)
			for _, char := range runes {
				out = append(out, string(char))
			}
			for index := 0; index+1 < len(runes); index++ {
				out = append(out, string(runes[index:index+2]))
			}
			continue
		}
		out = append(out, token)
	}
	return out
}

func bm25Search(query string, chunks []Chunk, topK int) []struct {
	ID    string
	Score float64
} {
	queryTokens := bm25Tokens(query)
	if len(queryTokens) == 0 || len(chunks) == 0 {
		return nil
	}
	tokenized := make([][]string, len(chunks))
	df := map[string]int{}
	avgLength := 0.0
	for index, chunk := range chunks {
		tokens := bm25Tokens(chunk.SparseText)
		tokenized[index] = tokens
		avgLength += float64(len(tokens))
		seen := map[string]struct{}{}
		for _, token := range tokens {
			if _, ok := seen[token]; ok {
				continue
			}
			seen[token] = struct{}{}
			df[token]++
		}
	}
	avgLength /= float64(len(chunks))
	n := float64(len(chunks))
	k1, b := 1.5, 0.75
	type scored struct {
		ID    string
		Score float64
	}
	results := []scored{}
	for index, chunk := range chunks {
		tokens := tokenized[index]
		length := float64(len(tokens))
		freq := map[string]int{}
		for _, token := range tokens {
			freq[token]++
		}
		score := 0.0
		for _, token := range queryTokens {
			tf := float64(freq[token])
			if tf == 0 {
				continue
			}
			idf := math.Log((n-float64(df[token])+0.5)/(float64(df[token])+0.5) + 1)
			score += idf * (tf * (k1 + 1)) / (tf + k1*(1-b+b*length/avgLength))
		}
		if score > 0 {
			results = append(results, scored{ID: chunk.ChunkID, Score: score})
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	if topK > len(results) {
		topK = len(results)
	}
	out := make([]struct {
		ID    string
		Score float64
	}, topK)
	for index := 0; index < topK; index++ {
		out[index] = struct {
			ID    string
			Score float64
		}{ID: results[index].ID, Score: results[index].Score}
	}
	return out
}

func structuralBoost(query string, chunk Chunk) float64 {
	metadata := chunk.Metadata
	lower := strings.ToLower(query)
	boost := 0.0
	codeTerms := []string{"代码", "示例", "sample", "code", "snippet", "实现", "函数", "脚本", "命令"}
	listTerms := []string{"步骤", "清单", "列表", "排查", "检查", "要点", "总结", "事项"}
	headingTerms := []string{"概览", "介绍", "是什么", "总览", "目录", "章节", "section", "overview"}
	hasCode, _ := metadata["has_code"].(bool)
	hasList, _ := metadata["has_list"].(bool)
	blockType := stringValueFrom(metadata["block_type"])
	if blockType == "code" || hasCode {
		for _, term := range codeTerms {
			if strings.Contains(lower, term) {
				boost += 0.02
				break
			}
		}
	}
	if blockType == "list" || hasList {
		for _, term := range listTerms {
			if strings.Contains(lower, term) {
				boost += 0.015
				break
			}
		}
	}
	if blockType == "heading" {
		for _, term := range headingTerms {
			if strings.Contains(lower, term) {
				boost += 0.01
				break
			}
		}
		if depth, ok := metadataInt(metadata["heading_depth"]); ok && depth > 0 {
			boost += math.Max(0, 0.005-float64(depth-1)*0.001)
		}
	}
	return boost
}

func (s *Service) contextText(anchor Chunk, chunks []Chunk) string {
	parts := []string{}
	for _, chunk := range chunks {
		if chunk.DocumentID != anchor.DocumentID {
			continue
		}
		if chunk.ChunkIndex >= anchor.ChunkIndex-1 && chunk.ChunkIndex <= anchor.ChunkIndex+1 {
			parts = append(parts, chunk.Text)
		}
	}
	if len(parts) == 0 {
		return anchor.Text
	}
	return strings.Join(parts, "\n\n")
}

func citation(chunk Chunk) string {
	sourceURI := stringValueFrom(chunk.Metadata["source_uri"])
	if sourceURI == "" {
		sourceURI = chunk.ChunkID
	}
	labels := []string{}
	if title := stringValueFrom(chunk.Metadata["section_title"]); title != "" {
		labels = append(labels, title)
	}
	if chunk.PageNumber != nil {
		labels = append(labels, "Page "+itoa(*chunk.PageNumber))
	}
	if depth, ok := metadataInt(chunk.Metadata["heading_depth"]); ok {
		labels = append(labels, "H"+itoa(depth))
	}
	if len(labels) > 0 {
		return sourceURI + " [" + strings.Join(labels, " | ") + "]"
	}
	return sourceURI
}

func stringValueFrom(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (s *Service) Reconcile(namespace string, repair bool) (map[string]int, error) {
	stats := map[string]int{"orphans_deleted": 0, "vectors_reembedded": 0}
	kb, err := s.Catalog.GetKnowledgeBase(namespace)
	if err != nil || kb == nil {
		return stats, err
	}
	chunks, err := s.Catalog.ListChunks(kb.KBID)
	if err != nil {
		return stats, err
	}
	chunkByID := map[string]Chunk{}
	for _, chunk := range chunks {
		chunkByID[chunk.ChunkID] = chunk
	}
	vectorIDs, err := s.Catalog.ListVectorIDs(kb.CollectionName)
	if err != nil {
		return stats, err
	}
	vectorSet := map[string]struct{}{}
	for _, id := range vectorIDs {
		vectorSet[id] = struct{}{}
	}
	orphans := []string{}
	for _, id := range vectorIDs {
		if _, ok := chunkByID[id]; !ok {
			orphans = append(orphans, id)
		}
	}
	missing := []Chunk{}
	for _, chunk := range chunks {
		if _, ok := vectorSet[chunk.ChunkID]; !ok {
			missing = append(missing, chunk)
		}
	}
	stats["orphans_deleted"] = len(orphans)
	stats["vectors_reembedded"] = len(missing)
	if !repair {
		return stats, nil
	}
	if len(orphans) > 0 {
		if err := s.Catalog.DeleteVectors(kb.CollectionName, orphans); err != nil {
			return stats, err
		}
	}
	if s.Embedder != nil {
		for _, chunk := range missing {
			vector, err := s.Embedder.Encode(chunk.IndexedText, true)
			if err != nil {
				continue
			}
			_ = s.Catalog.UpsertVector(kb.CollectionName, chunk.ChunkID, vector, chunk.Text, chunk.Metadata)
		}
	}
	return stats, nil
}

func (s *Service) ensureIndexed(kb *KnowledgeBase, chunks []Chunk) {
	if s.Embedder == nil {
		return
	}
	s.indexMu.Lock()
	if s.indexed == nil {
		s.indexed = map[string]bool{}
	}
	if s.indexed[kb.CollectionName] {
		s.indexMu.Unlock()
		return
	}
	s.indexed[kb.CollectionName] = true
	s.indexMu.Unlock()
	existing, err := s.Catalog.ListVectorIDs(kb.CollectionName)
	if err != nil {
		return
	}
	seen := map[string]struct{}{}
	for _, id := range existing {
		seen[id] = struct{}{}
	}
	for _, chunk := range chunks {
		if _, ok := seen[chunk.ChunkID]; ok {
			continue
		}
		vector, err := s.Embedder.Encode(chunk.IndexedText, true)
		if err != nil {
			continue
		}
		_ = s.Catalog.UpsertVector(kb.CollectionName, chunk.ChunkID, vector, chunk.Text, chunk.Metadata)
	}
}

func (s *Service) ResetVectors() {
	bases, err := s.Catalog.ListKnowledgeBases()
	if err != nil {
		return
	}
	for _, kb := range bases {
		_, _ = s.Catalog.DB.Exec("DELETE FROM go_vectors WHERE collection = ?", kb.CollectionName)
	}
	s.indexMu.Lock()
	s.indexed = map[string]bool{}
	s.indexMu.Unlock()
}

func metadataInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	case float32:
		return int(typed), true
	default:
		return 0, false
	}
}
