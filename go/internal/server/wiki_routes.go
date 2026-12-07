package server

import (
	"io"
	"net/http"

	"agentnexus/internal/rag"
	"agentnexus/internal/wiki"
)

func (s *Server) handleWikiStats(w http.ResponseWriter, r *http.Request) {
	namespace := r.URL.Query().Get("namespace")
	if namespace == "" {
		namespace = s.Runtime.Config.WikiNamespace
	}
	stats, err := s.Runtime.Wiki.Stats(namespace)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleWikiPages(w http.ResponseWriter, r *http.Request) {
	namespace := r.URL.Query().Get("namespace")
	limit := intQuery(r, "limit", 100)
	pages, err := s.Runtime.Wiki.Store.ListPages(namespace, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	out := []map[string]any{}
	for _, page := range pages {
		statements, _ := s.Runtime.Wiki.Store.GetPage(page.PageID)
		count := 0
		if statements != nil {
			count = len(statements.Statements)
		}
		out = append(out, map[string]any{
			"page_id": page.PageID, "title": page.Title, "page_type": page.PageType,
			"confidence": page.Confidence, "statement_count": count,
			"source_namespace": page.SourceNamespace, "created_at": page.CreatedAt,
			"updated_at": page.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"pages": out, "total": len(out)})
}

func (s *Server) handleWikiPage(w http.ResponseWriter, r *http.Request) {
	page, err := s.Runtime.Wiki.Store.GetPage(r.PathValue("pageID"))
	if err != nil || page == nil {
		writeError(w, http.StatusNotFound, "not_found", "page not found")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleWikiPageDelete(w http.ResponseWriter, r *http.Request) {
	pageID := r.PathValue("pageID")
	if err := s.Runtime.Wiki.Store.DeletePage(pageID); err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "page_id": pageID})
}

func (s *Server) handleWikiQuery(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Question  string `json:"question"`
		Namespace string `json:"namespace"`
		ForceRAG  bool   `json:"force_rag"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	namespace := request.Namespace
	if namespace == "" {
		namespace = "default"
	}
	result, err := s.Runtime.Wiki.Query(request.Question, namespace, request.ForceRAG)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleWikiIngest(w http.ResponseWriter, r *http.Request) {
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
	namespace := request.Namespace
	if namespace == "" {
		namespace = "default"
	}
	pageType := request.PageType
	if pageType == "" {
		pageType = "concept"
	}
	page, err := s.Runtime.Wiki.Ingest(request.SourceText, request.SourceURI, namespace, pageType)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "page_id": page.PageID, "title": page.Title,
		"statement_count": len(page.Statements), "confidence": page.Confidence,
	})
}

func (s *Server) handleWikiIngestFile(w http.ResponseWriter, r *http.Request) {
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
	raw, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	namespace := r.URL.Query().Get("namespace")
	if namespace == "" {
		namespace = "default"
	}
	pageType := r.URL.Query().Get("page_type")
	if pageType == "" {
		pageType = "concept"
	}
	text, format, metadata, loadErr := rag.LoadDocumentData(raw, header.Filename)
	if loadErr == nil {
		_, _, _ = s.Runtime.RAG.IngestText(namespace, header.Filename, text, format, metadata)
	}
	content := string(raw)
	if loadErr == nil {
		content = text
	}
	page, err := s.Runtime.Wiki.Ingest(content, header.Filename, namespace, pageType)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "page_id": page.PageID, "title": page.Title,
		"statement_count": len(page.Statements), "confidence": page.Confidence,
	})
}

func (s *Server) handleWikiLint(w http.ResponseWriter, r *http.Request) {
	namespace := r.URL.Query().Get("namespace")
	if namespace == "" {
		namespace = "default"
	}
	items, err := s.Runtime.Wiki.Lint(namespace, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleWikiReviewList(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	limit := intQuery(r, "limit", 50)
	items, err := s.Runtime.Wiki.Store.ListReviewItems(status, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleWikiReviewResolve(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ItemID string `json:"item_id"`
	}
	_ = decodeBody(r, &request)
	if err := s.Runtime.Wiki.Store.ResolveReviewItem(request.ItemID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "resolved", "item_id": request.ItemID})
}

func (s *Server) handleWikiReviewProcess(w http.ResponseWriter, r *http.Request) {
	actions, err := s.Runtime.Wiki.ProcessOverdueReviews()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"actions": actions, "total": len(actions)})
}

func (s *Server) handleWikiBackfill(w http.ResponseWriter, r *http.Request) {
	namespace := r.URL.Query().Get("namespace")
	if namespace == "" {
		namespace = "default"
	}
	result, err := s.Runtime.Wiki.Backfill(namespace)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleWikiCalibration(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"calibration": s.Runtime.Wiki.Store.GetLatestCalibration()})
}

var _ = wiki.Page{}
