package wiki

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"agentnexus/internal/config"
	"agentnexus/internal/rag"
)

type Statement struct {
	StatementID       string         `json:"statement_id"`
	PageID            string         `json:"page_id"`
	Text              string         `json:"text"`
	SynthesisLevel    string         `json:"synthesis_level"`
	SourceChunkIDs    []string       `json:"source_chunk_ids"`
	CanonicalTerm     *string        `json:"canonical_term"`
	VerifiedSynthesis *string        `json:"verified_synthesis_level"`
	Metadata          map[string]any `json:"metadata"`
	CreatedAt         string         `json:"created_at"`
	UpdatedAt         string         `json:"updated_at"`
}

type Page struct {
	PageID               string                         `json:"page_id"`
	Title                string                         `json:"title"`
	PageType             string                         `json:"page_type"`
	Content              string                         `json:"content"`
	Statements           []Statement                    `json:"statements"`
	Confidence           string                         `json:"confidence"`
	Flags                []string                       `json:"flags"`
	SourceNamespace      string                         `json:"source_namespace"`
	Metadata             map[string]any                 `json:"metadata"`
	CanonicalDefinitions map[string]CanonicalDefinition `json:"canonical_definitions"`
	CreatedAt            string                         `json:"created_at"`
	UpdatedAt            string                         `json:"updated_at"`
}

type CanonicalDefinition struct {
	Definitions      []map[string]any `json:"definitions"`
	Consensus        *string          `json:"consensus"`
	Divergence       float64          `json:"divergence"`
	LastRecalculated string           `json:"last_recalculated"`
}

type QueryResult struct {
	UsedWiki     bool               `json:"used_wiki"`
	Decision     string             `json:"decision"`
	Confidence   string             `json:"confidence"`
	Answer       string             `json:"answer"`
	SourceChunks []string           `json:"source_chunks"`
	Disclaimer   string             `json:"disclaimer"`
	RAGResults   []rag.SearchResult `json:"rag_results"`
}

type Service struct {
	Store       *Store
	RAG         *rag.Service
	Settings    *config.Config
	Embedder    rag.Embedder
	Propagation *PropagationEngine
}

func NewService(store *Store, ragService *rag.Service, settings *config.Config, embedder rag.Embedder) *Service {
	service := &Service{Store: store, RAG: ragService, Settings: settings, Embedder: embedder}
	service.Propagation = NewPropagationEngine(store, service, 3)
	return service
}

func (s *Service) OnRAGIngest(chunkIDs []string) {
	if s.Propagation != nil {
		s.Propagation.OnChunkUpdate(chunkIDs)
	}
}

func newID(prefix string) string {
	raw := make([]byte, 5)
	_, _ = rand.Read(raw)
	return prefix + "_" + hex.EncodeToString(raw)
}

func utcNow() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05+00:00")
}

func (s *Service) Ingest(sourceText, sourceURI, namespace, pageType string) (Page, error) {
	chunks, _ := s.RAG.Catalog.ChunksForSource(sourceURI)
	pageID := newID("page")
	title := sourceURI
	if index := strings.LastIndexAny(sourceURI, `/\\`); index >= 0 {
		title = sourceURI[index+1:]
	}
	if title == "" {
		title = "Untitled"
	}
	statements := []Statement{}
	for _, chunk := range chunks {
		statements = append(statements, Statement{
			StatementID: newID("stmt"), PageID: pageID, Text: truncate(chunk.Text, 500),
			SynthesisLevel: "direct_quote", SourceChunkIDs: []string{chunk.ChunkID},
			Metadata: map[string]any{}, CreatedAt: utcNow(), UpdatedAt: utcNow(),
		})
	}
	if len(statements) == 0 {
		statements = append(statements, Statement{
			StatementID: newID("stmt"), PageID: pageID, Text: truncate(sourceText, 500),
			SynthesisLevel: "synthesis", SourceChunkIDs: []string{},
			Metadata: map[string]any{}, CreatedAt: utcNow(), UpdatedAt: utcNow(),
		})
	}
	page := Page{
		PageID: pageID, Title: title, PageType: pageType, Content: truncate(sourceText, 2000),
		Statements: statements, Flags: []string{}, SourceNamespace: namespace,
		Metadata: map[string]any{}, CanonicalDefinitions: map[string]CanonicalDefinition{},
		CreatedAt: utcNow(), UpdatedAt: utcNow(),
	}
	s.verifyPage(&page, chunks)
	page.Confidence = s.computeConfidence(page)
	if existing, _ := s.Store.FindPageByTitle(namespace, title); existing != nil {
		page.PageID = existing.PageID
		for index := range page.Statements {
			page.Statements[index].PageID = existing.PageID
		}
		_ = s.Store.DeleteStatements(existing.PageID)
	}
	if err := s.Store.UpsertPage(page); err != nil {
		return Page{}, err
	}
	for _, statement := range page.Statements {
		if err := s.Store.UpsertStatement(statement); err != nil {
			return Page{}, err
		}
	}
	chunkIDs := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		chunkIDs = append(chunkIDs, chunk.ChunkID)
	}
	s.OnRAGIngest(chunkIDs)
	return page, nil
}

func (s *Service) verifyPage(page *Page, chunks []rag.Chunk) {
	chunkTexts := map[string]string{}
	for _, chunk := range chunks {
		chunkTexts[chunk.ChunkID] = chunk.Text
	}
	for index := range page.Statements {
		statement := &page.Statements[index]
		level := verifyStatement(*statement, chunkTexts, s.Settings, s.Embedder)
		statement.VerifiedSynthesis = &level
	}
}

func verifyStatement(statement Statement, chunkTexts map[string]string, settings *config.Config, embedder rag.Embedder) string {
	if len(statement.SourceChunkIDs) == 0 {
		return "synthesis"
	}
	primary, ok := chunkTexts[statement.SourceChunkIDs[0]]
	if !ok {
		return "synthesis"
	}
	jaccard := jaccardSimilarity(statement.Text, primary)
	if jaccard >= settings.WikiJaccardDirectQuote {
		return "direct_quote"
	}
	if jaccard >= settings.WikiJaccardParaphrase {
		if cosineSimilarity(statement.Text, primary, embedder) >= settings.WikiCosineParaphrase {
			return "paraphrase"
		}
		return "cross_reference"
	}
	if cosineSimilarity(statement.Text, primary, embedder) >= settings.WikiCosineParaphrase {
		return "paraphrase"
	}
	if len(statement.SourceChunkIDs) > 1 {
		valid := 0
		for _, id := range statement.SourceChunkIDs {
			if text, ok := chunkTexts[id]; ok && cosineSimilarity(statement.Text, text, embedder) >= settings.WikiCosineSource {
				valid++
			}
		}
		if valid > 1 {
			return "cross_reference"
		}
	}
	return "synthesis"
}

func (s *Service) computeConfidence(page Page) string {
	levels := []string{}
	for _, statement := range page.Statements {
		if statement.VerifiedSynthesis != nil {
			levels = append(levels, *statement.VerifiedSynthesis)
		} else {
			levels = append(levels, statement.SynthesisLevel)
		}
	}
	if len(levels) == 0 {
		return "high"
	}
	high := 0
	for _, level := range levels {
		if level == "direct_quote" || level == "paraphrase" {
			high++
		}
	}
	ratio := float64(high) / float64(len(levels))
	if ratio >= 0.8 {
		return "high"
	}
	if ratio >= 0.5 {
		return "medium"
	}
	for _, level := range levels {
		if level == "synthesis" {
			return "low"
		}
	}
	return "medium"
}

var verifierTokenPattern = regexp.MustCompile(`[^\p{L}\p{N}\s]+`)

func verifierTokens(text string) map[string]struct{} {
	cleaned := verifierTokenPattern.ReplaceAllString(text, " ")
	tokens := map[string]struct{}{}
	for _, segment := range strings.Fields(cleaned) {
		hasHan := false
		for _, char := range segment {
			if char >= 0x4e00 && char <= 0x9fff {
				hasHan = true
				break
			}
		}
		if hasHan {
			buffer := []rune{}
			for _, char := range segment {
				if char >= 0x4e00 && char <= 0x9fff {
					if len(buffer) > 0 {
						tokens[strings.ToLower(string(buffer))] = struct{}{}
						buffer = nil
					}
					tokens[string(char)] = struct{}{}
				} else {
					buffer = append(buffer, char)
				}
			}
			if len(buffer) > 0 {
				tokens[strings.ToLower(string(buffer))] = struct{}{}
			}
		} else {
			tokens[strings.ToLower(segment)] = struct{}{}
		}
	}
	return tokens
}

func jaccardSimilarity(a, b string) float64 {
	tokensA := verifierTokens(a)
	tokensB := verifierTokens(b)
	if len(tokensA) == 0 && len(tokensB) == 0 {
		return 1
	}
	if len(tokensA) == 0 || len(tokensB) == 0 {
		return 0
	}
	intersection := 0
	for token := range tokensA {
		if _, ok := tokensB[token]; ok {
			intersection++
		}
	}
	union := len(tokensA) + len(tokensB) - intersection
	if union == 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}

func cosineSimilarity(a, b string, embedder rag.Embedder) float64 {
	if embedder == nil {
		return 0
	}
	vecA, errA := embedder.Encode(a, true)
	vecB, errB := embedder.Encode(b, true)
	if errA != nil || errB != nil || len(vecA) != len(vecB) {
		return 0
	}
	dot := 0.0
	normA := 0.0
	normB := 0.0
	for index := range vecA {
		dot += float64(vecA[index] * vecB[index])
		normA += float64(vecA[index] * vecA[index])
		normB += float64(vecB[index] * vecB[index])
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func (s *Service) Query(question, namespace string, forceRAG bool) (QueryResult, error) {
	fallback := func() (QueryResult, error) {
		results, _ := s.RAG.Search(namespace, question, 5, rag.MetadataFilters{}, "section")
		answer := ""
		if len(results) > 0 {
			answer = results[0].ContextText
			if answer == "" {
				answer = results[0].Text
			}
		}
		return QueryResult{
			UsedWiki: false, Decision: "fallback_to_rag", Confidence: "none",
			Answer: answer, SourceChunks: []string{}, Disclaimer: "", RAGResults: results,
		}, nil
	}
	if forceRAG {
		return fallback()
	}
	pages, err := s.Store.SearchPages(namespace, question, 5)
	if err != nil || len(pages) == 0 {
		return fallback()
	}
	page := pages[0]
	decision := route(page.Confidence)
	if decision == "fallback_to_rag" {
		return fallback()
	}
	answerParts := []string{}
	sourceSet := map[string]struct{}{}
	for _, statement := range page.Statements {
		answerParts = append(answerParts, statement.Text)
		for _, id := range statement.SourceChunkIDs {
			sourceSet[id] = struct{}{}
		}
	}
	sources := []string{}
	for id := range sourceSet {
		sources = append(sources, id)
	}
	disclaimer := ""
	if decision == "use_wiki_with_disclaimer" {
		synthesisCount := 0
		for _, statement := range page.Statements {
			level := statement.SynthesisLevel
			if statement.VerifiedSynthesis != nil {
				level = *statement.VerifiedSynthesis
			}
			if level == "synthesis" {
				synthesisCount++
			}
		}
		disclaimer = "This answer is based on synthesized wiki content. " +
			itoa(synthesisCount) + "/" + itoa(len(page.Statements)) +
			" statements are cross-document syntheses without direct source verification. " +
			"Use 'nexus wiki query --rag-fallback' for source-grounded answers."
	}
	return QueryResult{
		UsedWiki: true, Decision: decision, Confidence: page.Confidence,
		Answer: strings.Join(answerParts, "\n"), SourceChunks: sources,
		Disclaimer: disclaimer, RAGResults: []rag.SearchResult{},
	}, nil
}

func route(confidence string) string {
	switch confidence {
	case "untrusted":
		return "fallback_to_rag"
	case "high":
		return "use_wiki"
	case "medium":
		return "use_wiki_with_sources"
	default:
		return "use_wiki_with_disclaimer"
	}
}

func (s *Service) SearchPages(namespace, query string, limit int) ([]Page, error) {
	return s.Store.SearchPages(namespace, query, limit)
}

func (s *Service) Stats(namespace string) (map[string]any, error) {
	return s.Store.Stats(namespace)
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func MarshalMetadata(metadata map[string]any) string {
	raw, _ := json.Marshal(metadata)
	return string(raw)
}

func (s *Service) InitializeNamespace(namespace string) (map[string]any, error) {
	kb, err := s.RAG.Catalog.GetKnowledgeBase(namespace)
	if err != nil {
		return nil, err
	}
	if kb == nil {
		return nil, errNamespaceMissing(namespace)
	}
	stats, err := s.Store.Stats(namespace)
	if err != nil {
		return nil, err
	}
	pages, _ := stats["pages"].(int)
	statements, _ := stats["statements"].(int)
	stats["page_count"] = pages
	stats["statement_count"] = statements
	return stats, nil
}

type namespaceError struct{ namespace string }

func (e namespaceError) Error() string {
	return "No RAG knowledge base for namespace '" + e.namespace + "'"
}

func errNamespaceMissing(namespace string) error { return namespaceError{namespace: namespace} }

func (s *Service) Lint(namespace string, enqueue bool) ([]map[string]any, error) {
	pages, err := s.Store.ListPages(namespace, 1000)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	enqueueItem := func(priority int, pageID, statementID, description string) {
		item := map[string]any{
			"priority": priority, "description": description, "page_id": pageID,
			"statement_id": nil,
		}
		if statementID != "" {
			item["statement_id"] = statementID
		}
		if enqueue {
			days := s.deadlineDays(priority)
			itemID, _ := s.Store.EnqueueReview(pageID, statementID, description, priority, time.Now().Add(time.Duration(days)*24*time.Hour))
			item["item_id"] = itemID
		}
		items = append(items, item)
	}
	for _, page := range pages {
		if page.Confidence == "low" || page.Confidence == "untrusted" {
			enqueueItem(2, page.PageID, "", "Page '"+page.Title+"' confidence is "+page.Confidence)
		}
		full, err := s.Store.GetPage(page.PageID)
		if err != nil || full == nil {
			continue
		}
		for term, definition := range full.CanonicalDefinitions {
			if definition.Consensus == nil {
				continue
			}
			for _, other := range pages {
				if other.PageID == page.PageID {
					continue
				}
				otherFull, err := s.Store.GetPage(other.PageID)
				if err != nil || otherFull == nil {
					continue
				}
				otherDefinition, ok := otherFull.CanonicalDefinitions[term]
				if !ok || otherDefinition.Consensus == nil {
					continue
				}
				similarity := cosineSimilarityWith(*definition.Consensus, *otherDefinition.Consensus, s.Embedder)
				if similarity < 0.4 {
					enqueueItem(1, page.PageID, "", fmt.Sprintf(
						"Term '%s' has conflicting definitions across pages '%s' and '%s' (cosine %.3f)",
						term, page.PageID, other.PageID, similarity))
				}
			}
		}
		for _, statement := range full.Statements {
			if statement.CanonicalTerm == nil {
				continue
			}
			definition, ok := full.CanonicalDefinitions[*statement.CanonicalTerm]
			if !ok || definition.Consensus == nil {
				continue
			}
			similarity := cosineSimilarityWith(statement.Text, *definition.Consensus, s.Embedder)
			if similarity < s.Settings.WikiDriftThreshold {
				enqueueItem(2, page.PageID, statement.StatementID, fmt.Sprintf(
					"Statement drifted from canonical definition of '%s' (cosine %.3f, threshold %.3f)",
					*statement.CanonicalTerm, similarity, s.Settings.WikiDriftThreshold))
			}
		}
	}
	kb, err := s.RAG.Catalog.GetKnowledgeBase(namespace)
	if err == nil && kb != nil {
		chunks, _ := s.RAG.Catalog.ListChunks(kb.KBID)
		covered := map[string]struct{}{}
		for _, page := range pages {
			full, err := s.Store.GetPage(page.PageID)
			if err != nil || full == nil {
				continue
			}
			for _, statement := range full.Statements {
				for _, chunkID := range statement.SourceChunkIDs {
					covered[chunkID] = struct{}{}
				}
			}
		}
		uncovered := []string{}
		for _, chunk := range chunks {
			if _, ok := covered[chunk.ChunkID]; !ok {
				uncovered = append(uncovered, chunk.ChunkID)
			}
		}
		sort.Strings(uncovered)
		if len(uncovered) > 20 {
			uncovered = uncovered[:20]
		}
		for _, chunkID := range uncovered {
			enqueueItem(3, "", "", "RAG chunk "+chunkID+" is not referenced by any wiki statement")
		}
	}
	return items, nil
}

func (s *Service) deadlineDays(priority int) int {
	switch priority {
	case 1:
		return s.Settings.WikiReviewSLAP1Days
	case 2:
		return s.Settings.WikiReviewSLAP2Days
	case 3:
		return s.Settings.WikiReviewSLAP3Days
	default:
		return 30
	}
}

func (s *Service) Backfill(namespace string) (map[string]int, error) {
	result := map[string]int{"created": 0, "deleted": 0, "errors": 0}
	kb, err := s.RAG.Catalog.GetKnowledgeBase(namespace)
	if err != nil || kb == nil {
		return result, err
	}
	deleted, err := s.Store.DeletePages(namespace)
	if err != nil {
		return result, err
	}
	result["deleted"] = deleted
	documents, err := s.RAG.Catalog.ListDocuments(kb.KBID)
	if err != nil {
		return result, err
	}
	for _, document := range documents {
		if _, err := s.Ingest(document.Content, document.SourceURI, namespace, "concept"); err != nil {
			result["errors"]++
		} else {
			result["created"]++
		}
	}
	return result, nil
}

func (s *Service) ProcessOverdueReviews() ([]map[string]any, error) {
	items, err := s.Store.ListReviewItems("pending", 1000)
	if err != nil {
		return nil, err
	}
	actions := []map[string]any{}
	now := time.Now()
	for _, item := range items {
		deadline, err := time.Parse("2006-01-02T15:04:05+00:00", item.Deadline)
		if err != nil {
			deadline, err = time.Parse(time.RFC3339, item.Deadline)
		}
		if err == nil && deadline.Before(now) {
			_ = s.Store.ResolveReviewItem(item.ItemID)
			actions = append(actions, map[string]any{"item_id": item.ItemID, "action": "auto_resolved"})
		}
	}
	return actions, nil
}
