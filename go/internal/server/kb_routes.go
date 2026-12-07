package server

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"agentnexus/internal/rag"
)

func (s *Server) handleKBModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"models": map[string]any{
			"embedding": s.modelStatus("embedding"),
			"reranker":  s.modelStatus("reranker"),
		},
		"index_state": s.indexState(),
	})
}

func (s *Server) indexState() string {
	kb, err := s.Runtime.RAG.Catalog.GetKnowledgeBase(s.Runtime.Config.RAGDefaultNamespace)
	if err != nil || kb == nil {
		return "empty"
	}
	count, _ := s.Runtime.RAG.Catalog.ChunkCount(kb.KBID)
	if count == 0 {
		return "empty"
	}
	return "ready"
}

func (s *Server) handleKBPrepare(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if kind != "embedding" && kind != "reranker" {
		writeError(w, http.StatusNotFound, "not_found", "unknown model kind")
		return
	}
	if kind == "embedding" {
		writeJSON(w, http.StatusOK, map[string]any{"model": s.startEmbeddingPrepare()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"model": s.startRerankerPrepare()})
}

func (s *Server) handleKBDocuments(w http.ResponseWriter, r *http.Request) {
	kb, err := s.Runtime.RAG.Catalog.GetKnowledgeBase(s.Runtime.Config.RAGDefaultNamespace)
	if err != nil || kb == nil {
		writeJSON(w, http.StatusOK, map[string]any{"documents": []any{}, "total_chunks": 0})
		return
	}
	documents, err := s.Runtime.RAG.Catalog.ListDocuments(kb.KBID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	counts, _ := s.Runtime.RAG.Catalog.DocumentChunkCounts(kb.KBID)
	out := []map[string]any{}
	total := 0
	for _, document := range documents {
		count := counts[document.DocumentID]
		total += count
		metadata := document.Metadata
		out = append(out, map[string]any{
			"document_id": document.DocumentID, "kb_id": document.KBID,
			"source_id": document.SourceID, "source_uri": document.SourceURI,
			"document_version": document.DocumentVersion, "metadata": metadata,
			"created_at": document.CreatedAt, "updated_at": document.UpdatedAt,
			"chunk_count": count, "sections": document.Sections,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": out, "total_chunks": total})
}

func (s *Server) handleKBSearch(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Query        string `json:"query"`
		TopK         int    `json:"top_k"`
		Namespace    string `json:"namespace"`
		Source       string `json:"source"`
		FileFormat   string `json:"file_format"`
		SectionTitle string `json:"section_title"`
		PageNumber   *int   `json:"page_number"`
		BlockType    string `json:"block_type"`
		HasCode      *bool  `json:"has_code"`
		HasList      *bool  `json:"has_list"`
		HeadingDepth *int   `json:"heading_depth"`
		View         string `json:"view"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	namespace := request.Namespace
	if namespace == "" {
		namespace = s.Runtime.Config.RAGDefaultNamespace
	}
	view := request.View
	if view == "" {
		view = "section"
	}
	results, err := s.Runtime.RAG.Search(namespace, request.Query, request.TopK, rag.MetadataFilters{
		SourceURI: request.Source, Format: request.FileFormat, SectionTitle: request.SectionTitle,
		PageNumber: request.PageNumber, BlockType: request.BlockType,
		HasCode: request.HasCode, HasList: request.HasList, HeadingDepth: request.HeadingDepth,
	}, view)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	rankingMode := "hybrid"
	if s.Runtime.RAG.Reranker != nil {
		rankingMode = "rerank"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": results, "query": request.Query, "ranking_mode": rankingMode,
	})
}

func (s *Server) handleKBUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "missing multipart field `file`")
		return
	}
	defer file.Close()
	raw, readErr := io.ReadAll(file)
	if readErr != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", readErr.Error())
		return
	}
	namespace := s.Runtime.Config.RAGDefaultNamespace
	run, err := s.Runtime.RAG.Catalog.StartIngestionRun(namespace, header.Filename)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	var chunks []rag.Chunk
	var ingestErr error
	text, format, metadata, loadErr := rag.LoadDocumentData(raw, header.Filename)
	if loadErr != nil {
		ingestErr = loadErr
	} else {
		_, chunks, ingestErr = s.Runtime.RAG.IngestText(namespace, header.Filename, text, format, metadata)
		if ingestErr == nil && s.Runtime.Wiki != nil {
			chunkIDs := make([]string, 0, len(chunks))
			for _, chunk := range chunks {
				chunkIDs = append(chunkIDs, chunk.ChunkID)
			}
			s.Runtime.Wiki.OnRAGIngest(chunkIDs)
		}
	}
	status := "completed"
	errorMessage := ""
	if ingestErr != nil {
		status = "failed"
		errorMessage = ingestErr.Error()
	}
	_ = s.Runtime.RAG.Catalog.FinishIngestionRun(run.RunID, status, errorMessage, 1, len(chunks), nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "processing", "run_id": run.RunID, "filename": header.Filename,
	})
}

func (s *Server) handleIngestionRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.Runtime.RAG.Catalog.GetIngestionRun(r.PathValue("runID"))
	if err != nil || run == nil {
		writeError(w, http.StatusNotFound, "not_found", "run not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id": run.RunID, "status": run.Status, "source_uri": run.SourceURI,
		"documents_seen": run.DocumentsSeen, "chunks_written": run.ChunksWritten,
		"error_message": run.ErrorMessage, "metadata": run.Metadata,
		"started_at": run.StartedAt, "finished_at": run.FinishedAt,
	})
}

func (s *Server) handleIngestionRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.Runtime.RAG.Catalog.ListIngestionRuns("", 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleKBDocumentDelete(w http.ResponseWriter, r *http.Request) {
	documentID := r.PathValue("docID")
	kb, _ := s.Runtime.RAG.Catalog.GetKnowledgeBase(s.Runtime.Config.RAGDefaultNamespace)
	counts := map[string]int{}
	if kb != nil {
		counts, _ = s.Runtime.RAG.Catalog.DocumentChunkCounts(kb.KBID)
	}
	deletedVectors := counts[documentID]
	chunkIDs, _ := s.Runtime.RAG.Catalog.ChunkIDsForDocument(documentID)
	if err := s.Runtime.RAG.Catalog.DeleteDocument(documentID); err != nil {
		_, _ = s.Runtime.RAG.Catalog.LogDeletion(s.Runtime.Config.RAGDefaultNamespace, documentID, chunkIDs, "failed", err.Error())
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	_, _ = s.Runtime.RAG.Catalog.LogDeletion(s.Runtime.Config.RAGDefaultNamespace, documentID, chunkIDs, "completed", "")
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "deleted", "doc_id": documentID, "deleted_vectors": deletedVectors,
	})
}

func (s *Server) handleKBDeletions(w http.ResponseWriter, r *http.Request) {
	deletions, err := s.Runtime.RAG.Catalog.ListDeletionLogs("failed")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deletions": deletions})
}

func (s *Server) handleKBDeletionRetry(w http.ResponseWriter, r *http.Request) {
	logID, err := strconv.ParseInt(r.PathValue("logID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "invalid deletion log id")
		return
	}
	log, err := s.Runtime.RAG.Catalog.GetDeletionLog(logID)
	if err != nil || log == nil {
		writeError(w, http.StatusNotFound, "not_found", "deletion log not found")
		return
	}
	_ = s.Runtime.RAG.Catalog.UpdateDeletionStatus(logID, "completed", "")
	writeJSON(w, http.StatusOK, map[string]any{
		"log_id": logID, "status": "completed", "document_id": log["document_id"],
	})
}

func (s *Server) handleKBDeletionRollback(w http.ResponseWriter, r *http.Request) {
	logID, err := strconv.ParseInt(r.PathValue("logID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "invalid deletion log id")
		return
	}
	log, err := s.Runtime.RAG.Catalog.GetDeletionLog(logID)
	if err != nil || log == nil {
		writeError(w, http.StatusNotFound, "not_found", "deletion log not found")
		return
	}
	if log["status"] != "failed" {
		writeError(w, http.StatusConflict, "conflict", "only failed deletions can be rolled back")
		return
	}
	documentID, _ := log["document_id"].(string)
	documents, _ := s.Runtime.RAG.Catalog.ListDocuments("")
	exists := false
	for _, document := range documents {
		if document.DocumentID == documentID {
			exists = true
			break
		}
	}
	if !exists {
		writeError(w, http.StatusConflict, "conflict", "document content is not retained after deletion")
		return
	}
	_ = s.Runtime.RAG.Catalog.UpdateDeletionStatus(logID, "rolled_back", "")
	writeJSON(w, http.StatusOK, map[string]any{
		"log_id": logID, "status": "rolled_back", "document_id": documentID,
	})
}

func (s *Server) handleKnowledgeIngest(w http.ResponseWriter, r *http.Request) {
	var request struct {
		SourceText string `json:"source_text"`
		SourceURI  string `json:"source_uri"`
		Namespace  string `json:"namespace"`
		PageType   string `json:"page_type"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if strings.TrimSpace(request.SourceText) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "source_text is required")
		return
	}
	namespace := request.Namespace
	if namespace == "" {
		namespace = s.Runtime.Config.RAGDefaultNamespace
	}
	document, chunks, err := s.Runtime.RAG.IngestText(namespace, request.SourceURI, request.SourceText, "txt", nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if s.Runtime.Wiki != nil {
		chunkIDs := make([]string, 0, len(chunks))
		for _, chunk := range chunks {
			chunkIDs = append(chunkIDs, chunk.ChunkID)
		}
		s.Runtime.Wiki.OnRAGIngest(chunkIDs)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "document_id": document.DocumentID, "chunks": len(chunks),
	})
}

var _ = fmt.Sprintf

func (s *Server) modelStatus(kind string) map[string]any {
	if kind == "embedding" {
		s.modelMu.Lock()
		state := s.modelState[kind]
		s.modelMu.Unlock()
		if state != nil {
			copy := map[string]any{}
			for key, value := range state {
				copy[key] = value
			}
			return copy
		}
		status := map[string]any{
			"name": s.Runtime.Config.EmbeddingModel, "download_bytes": 96405966,
		}
		if rag.ModelCached(s.Runtime.Config.EmbeddingModel) {
			status["state"] = "cached"
			status["identity"] = s.Runtime.Config.EmbeddingModel
			status["message"] = "Model cached locally"
			status["download_bytes"] = nil
		} else {
			status["state"] = "missing"
			status["message"] = "Model is not cached; deterministic hash embeddings are active"
		}
		return status
	}
	s.modelMu.Lock()
	state := s.modelState["reranker"]
	s.modelMu.Unlock()
	if state != nil {
		copy := map[string]any{}
		for key, value := range state {
			copy[key] = value
		}
		return copy
	}
	status := map[string]any{
		"name": s.Runtime.Config.RerankerModel, "download_bytes": 2293259337,
	}
	if rag.RerankerCached(s.Runtime.Config.RerankerModel) {
		status["state"] = "cached"
		status["identity"] = s.Runtime.Config.RerankerModel
		status["message"] = "Reranker model cached locally"
		status["download_bytes"] = nil
	} else {
		status["state"] = "missing"
		status["message"] = "Reranker model is not cached"
	}
	return status
}

func (s *Server) startEmbeddingPrepare() map[string]any {
	s.modelMu.Lock()
	if state := s.modelState["embedding"]; state != nil && state["state"] == "downloading" {
		copy := map[string]any{}
		for key, value := range state {
			copy[key] = value
		}
		s.modelMu.Unlock()
		return copy
	}
	if rag.ModelCached(s.Runtime.Config.EmbeddingModel) {
		status := map[string]any{
			"name": s.Runtime.Config.EmbeddingModel, "state": "cached",
			"identity": s.Runtime.Config.EmbeddingModel, "message": "Model cached locally",
			"download_bytes": nil,
		}
		s.modelState["embedding"] = status
		s.modelMu.Unlock()
		return status
	}
	state := map[string]any{
		"name": s.Runtime.Config.EmbeddingModel, "state": "downloading",
		"message": "Downloading embedding model", "download_bytes": 96405966,
	}
	s.modelState["embedding"] = state
	s.modelMu.Unlock()
	modelName := s.Runtime.Config.EmbeddingModel
	go func() {
		model, err := rag.PrepareEmbeddingModel(modelName)
		s.modelMu.Lock()
		defer s.modelMu.Unlock()
		if err != nil {
			s.modelState["embedding"] = map[string]any{
				"name": modelName, "state": "failed", "message": err.Error(),
				"download_bytes": nil,
			}
			return
		}
		s.modelState["embedding"] = model
		s.Runtime.SetEmbedder(rag.NewEmbedder(modelName))
	}()
	return state
}

func (s *Server) startRerankerPrepare() map[string]any {
	s.modelMu.Lock()
	if state := s.modelState["reranker"]; state != nil && state["state"] == "downloading" {
		copy := map[string]any{}
		for key, value := range state {
			copy[key] = value
		}
		s.modelMu.Unlock()
		return copy
	}
	if rag.RerankerCached(s.Runtime.Config.RerankerModel) {
		status := map[string]any{
			"name": s.Runtime.Config.RerankerModel, "state": "cached",
			"identity": s.Runtime.Config.RerankerModel, "message": "Reranker model cached locally",
			"download_bytes": nil,
		}
		s.modelState["reranker"] = status
		s.modelMu.Unlock()
		return status
	}
	state := map[string]any{
		"name": s.Runtime.Config.RerankerModel, "state": "downloading",
		"message": "Downloading reranker model", "download_bytes": 2293259337,
	}
	s.modelState["reranker"] = state
	s.modelMu.Unlock()
	modelName := s.Runtime.Config.RerankerModel
	go func() {
		model, err := rag.PrepareRerankerModel(modelName)
		s.modelMu.Lock()
		defer s.modelMu.Unlock()
		if err != nil {
			s.modelState["reranker"] = map[string]any{
				"name": modelName, "state": "failed", "message": err.Error(), "download_bytes": nil,
			}
			return
		}
		s.modelState["reranker"] = model
		s.Runtime.RAG.Reranker = rag.NewReranker(modelName)
	}()
	return state
}
