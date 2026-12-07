package wiki

import (
	"sort"
	"strings"
)

type PropagationEngine struct {
	Store    *Store
	Service  *Service
	MaxDepth int
}

func NewPropagationEngine(store *Store, service *Service, maxDepth int) *PropagationEngine {
	if maxDepth <= 0 {
		maxDepth = 3
	}
	return &PropagationEngine{Store: store, Service: service, MaxDepth: maxDepth}
}

func confidenceRank(confidence string) int {
	switch confidence {
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}

func minConfidence(first, second string) string {
	if confidenceRank(first) <= confidenceRank(second) {
		return first
	}
	return second
}

func synthesisRank(level string) int {
	switch level {
	case "direct_quote":
		return 3
	case "paraphrase":
		return 2
	case "cross_reference":
		return 1
	default:
		return 0
	}
}

func (e *PropagationEngine) PropagateDegradation(pageID string, depth int) {
	if depth >= e.MaxDepth {
		return
	}
	page, err := e.Store.GetPage(pageID)
	if err != nil || page == nil {
		return
	}
	for _, dependentID := range e.Store.ListDependents(pageID) {
		dependent, err := e.Store.GetPage(dependentID)
		if err != nil || dependent == nil {
			continue
		}
		confidence := minConfidence(dependent.Confidence, page.Confidence)
		if confidence == dependent.Confidence {
			continue
		}
		_ = e.Store.UpdatePageConfidence(dependentID, confidence, "depends_on_degraded_page:"+pageID)
		e.PropagateDegradation(dependentID, depth+1)
	}
}

func (e *PropagationEngine) PropagateRecovery(pageID string, depth int) {
	if depth >= e.MaxDepth {
		return
	}
	for _, dependentID := range e.Store.ListDependents(pageID) {
		e.reverifyPage(dependentID)
		e.PropagateRecovery(dependentID, depth+1)
	}
}

func (e *PropagationEngine) reverifyPage(pageID string) {
	page, err := e.Store.GetPage(pageID)
	if err != nil || page == nil || e.Service == nil {
		return
	}
	changed := false
	for _, statement := range page.Statements {
		chunkTexts := e.chunkTexts(statement.SourceChunkIDs)
		if len(chunkTexts) == 0 {
			continue
		}
		level := verifyStatement(statement, chunkTexts, e.Service.Settings, e.Service.Embedder)
		old := statement.SynthesisLevel
		if statement.VerifiedSynthesis != nil {
			old = *statement.VerifiedSynthesis
		}
		if level != old {
			_ = e.Store.UpdateStatementSynthesisLevel(statement.StatementID, level)
			changed = true
		}
	}
	if changed {
		updated, err := e.Store.GetPage(pageID)
		if err == nil && updated != nil {
			confidence := e.Service.computeConfidence(*updated)
			if confidence != updated.Confidence {
				_ = e.Store.UpdatePageConfidence(pageID, confidence, "")
			}
		}
	}
}

func (e *PropagationEngine) OnChunkUpdate(chunkIDs []string) {
	if len(chunkIDs) == 0 || e.Service == nil {
		return
	}
	statements, err := e.Store.FindStatementsByChunks(chunkIDs)
	if err != nil {
		return
	}
	affectedPages := map[string]bool{}
	for _, statement := range statements {
		chunkTexts := e.chunkTexts(statement.SourceChunkIDs)
		if len(chunkTexts) == 0 {
			continue
		}
		old := statement.SynthesisLevel
		if statement.VerifiedSynthesis != nil {
			old = *statement.VerifiedSynthesis
		}
		level := verifyStatement(statement, chunkTexts, e.Service.Settings, e.Service.Embedder)
		if level == old {
			continue
		}
		_ = e.Store.UpdateStatementSynthesisLevel(statement.StatementID, level)
		affectedPages[statement.PageID] = true
		if synthesisRank(level) < synthesisRank(old) {
			e.PropagateDegradation(statement.PageID, 0)
		} else {
			e.PropagateRecovery(statement.PageID, 0)
		}
	}
	pages := make([]string, 0, len(affectedPages))
	for pageID := range affectedPages {
		pages = append(pages, pageID)
	}
	sort.Strings(pages)
	for _, pageID := range pages {
		page, err := e.Store.GetPage(pageID)
		if err != nil || page == nil {
			continue
		}
		confidence := e.Service.computeConfidence(*page)
		if confidence != page.Confidence {
			_ = e.Store.UpdatePageConfidence(pageID, confidence, "")
		}
	}
}

func (e *PropagationEngine) chunkTexts(chunkIDs []string) map[string]string {
	out := map[string]string{}
	if e.Service == nil || e.Service.RAG == nil || e.Service.RAG.Catalog == nil || len(chunkIDs) == 0 {
		return out
	}
	chunks, err := e.Service.RAG.Catalog.ChunksByIDs(chunkIDs)
	if err != nil {
		return out
	}
	for id, chunk := range chunks {
		out[id] = chunk.Text
	}
	return out
}

func (e *PropagationEngine) CompileDependencyGraph() map[string][]string {
	graph := map[string][]string{}
	rows, err := e.Store.DB.Query("SELECT source_page_id, dependent_page_id FROM wiki_dependency_graph")
	if err != nil {
		return graph
	}
	defer rows.Close()
	for rows.Next() {
		var source, dependent string
		if rows.Scan(&source, &dependent) == nil {
			graph[source] = append(graph[source], dependent)
		}
	}
	for key := range graph {
		sort.Strings(graph[key])
	}
	return graph
}

func JoinDependencies(values []string) string { return strings.Join(values, ",") }
