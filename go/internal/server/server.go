package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/store"
)

type Server struct {
	Runtime    *app.Runtime
	AuthToken  string
	Port       int
	Host       string
	upgrader   websocket.Upgrader
	wsMu       sync.Mutex
	wsConns    map[*websocket.Conn]*sync.Mutex
	shutdown   func()
	modelMu    sync.Mutex
	modelState map[string]map[string]any
}

func New(runtime *app.Runtime, host string, port int, authToken string) *Server {
	return &Server{
		Runtime: runtime, AuthToken: authToken, Host: host, Port: port,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
		wsConns:    map[*websocket.Conn]*sync.Mutex{},
		modelState: map[string]map[string]any{},
	}
}

func (s *Server) SetShutdown(fn func()) {
	s.shutdown = fn
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /alive", s.handleAlive)
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("POST /api/session", s.handleCreateSession)
	mux.HandleFunc("POST /api/chat", s.handleChat)
	mux.HandleFunc("POST /api/chat/cancel", s.handleCancel)
	mux.HandleFunc("POST /api/chat/confirm", s.handleConfirm)
	mux.HandleFunc("POST /api/chat/{runID}/cancel", s.handleCancelByRun)
	mux.HandleFunc("POST /api/chat/{runID}/confirm", s.handleConfirmByRun)
	mux.HandleFunc("GET /api/chat/{runID}/snapshot", s.handleRunSnapshot)
	mux.HandleFunc("POST /api/chat/{runID}/retry-save", s.handleRetrySave)
	mux.HandleFunc("GET /api/sessions", s.handleSessions)
	mux.HandleFunc("DELETE /api/sessions", s.handleDeleteSessions)
	mux.HandleFunc("GET /api/sessions/recent", s.handleRecentSessions)
	mux.HandleFunc("POST /api/session/restore", s.handleRestoreSession)
	mux.HandleFunc("GET /api/session/{sid}", s.handleSession)
	mux.HandleFunc("GET /api/session/{sid}/events", s.handleSessionEvents)
	mux.HandleFunc("GET /api/session/{sid}/context/{runID}/{stepID}", s.handleContextSnapshot)
	mux.HandleFunc("GET /api/session/{sid}/context-steps/{runID}", s.handleContextSteps)
	mux.HandleFunc("GET /api/session/{sid}/subagents", s.handleSubagents)
	mux.HandleFunc("GET /api/session/{sid}/subagents/{subagentID}/messages", s.handleSubagentMessages)
	mux.HandleFunc("POST /api/session/{sid}/subagents/{subagentID}/messages", s.handleSubagentMessages)
	mux.HandleFunc("POST /api/session/{sid}/subagents/{subagentID}/cancel", s.handleSubagentCancel)
	mux.HandleFunc("GET /api/session/{sid}/checkpoints", s.handleCheckpoints)
	mux.HandleFunc("GET /api/session/{sid}/todos", s.handleTodos)
	mux.HandleFunc("POST /api/session/{sid}/plan-mode", s.handlePlanMode)
	mux.HandleFunc("POST /api/session/{sid}/thinking-effort", s.handleThinkingEffort)
	mux.HandleFunc("GET /api/session/{sid}/recovery", s.handleSessionRecovery)
	mux.HandleFunc("GET /api/sessions/{sid}/run-snapshot", s.handleRunSnapshotBySession)
	mux.HandleFunc("GET /api/session/{sid}/submissions/{clientMessageID}", s.handleSubmissionReceipt)
	mux.HandleFunc("POST /api/session/{sid}/submissions/{clientMessageID}/cancel", s.handleCancelSubmission)
	mux.HandleFunc("GET /api/runtime/status", s.handleRuntimeStatus)
	mux.HandleFunc("POST /api/runtime/shutdown", s.handleShutdown)
	mux.HandleFunc("GET /api/memory/long", s.handleMemoryLong)
	mux.HandleFunc("POST /api/memory/search", s.handleMemorySearch)
	mux.HandleFunc("DELETE /api/memory/clear", s.handleMemoryClear)
	mux.HandleFunc("DELETE /api/memory/{memoryID}", s.handleMemoryDelete)
	mux.HandleFunc("GET /api/memory/short", s.handleMemoryShort)
	mux.HandleFunc("POST /api/memory/short/clear", s.handleMemoryShortClear)
	mux.HandleFunc("GET /api/memory/short/history", s.handleMemoryShortHistory)
	mux.HandleFunc("GET /api/memory/pending", s.handleMemoryPending)
	mux.HandleFunc("GET /api/memory/stats", s.handleMemoryStats)
	mux.HandleFunc("POST /api/memory/pending/{pendingID}/approve", s.handlePendingApprove)
	mux.HandleFunc("POST /api/memory/pending/{pendingID}/reject", s.handlePendingReject)
	mux.HandleFunc("POST /api/memory/reflect", s.handleMemoryReflect)
	mux.HandleFunc("GET /api/stats", s.handleStats)
	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/logs/{traceID}", s.handleLog)
	mux.HandleFunc("GET /api/audit", s.handleAudit)
	mux.HandleFunc("GET /api/alerts", s.handleAlerts)
	mux.HandleFunc("GET /api/alerts/rules", s.handleAlertRules)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("PUT /api/config", s.handleConfigUpdate)
	mux.HandleFunc("GET /api/config/llm/providers", s.handleProviders)
	mux.HandleFunc("PUT /api/config/llm/providers", s.handleUpdateProviders)
	mux.HandleFunc("POST /api/config/llm/active", s.handleActiveProvider)
	mux.HandleFunc("GET /api/config/llm/capabilities", s.handleCapabilities)
	mux.HandleFunc("POST /api/config/llm/capabilities/refresh", s.handleCapabilities)
	mux.HandleFunc("PUT /api/config/persona", s.handlePersona)
	mux.HandleFunc("GET /api/config/extensions", s.handleExtensions)
	mux.HandleFunc("POST /api/config/llm/discover", s.handleDiscoverModels)
	mux.HandleFunc("GET /api/version/status", s.handleVersionStatus)
	mux.HandleFunc("GET /api/version/log", s.handleVersionLog)
	mux.HandleFunc("POST /api/version/undo", s.handleVersionUndo)
	mux.HandleFunc("POST /api/version/redo", s.handleVersionRedo)
	mux.HandleFunc("POST /api/version/reset", s.handleVersionReset)
	mux.HandleFunc("POST /api/version/jump", s.handleVersionJump)
	mux.HandleFunc("POST /api/version/compact", s.handleVersionCompact)
	mux.HandleFunc("GET /api/kb/models", s.handleKBModels)
	mux.HandleFunc("POST /api/kb/models/{kind}/prepare", s.handleKBPrepare)
	mux.HandleFunc("GET /api/kb/documents", s.handleKBDocuments)
	mux.HandleFunc("POST /api/kb/documents", s.handleKBUpload)
	mux.HandleFunc("POST /api/kb/search", s.handleKBSearch)
	mux.HandleFunc("GET /api/kb/documents/runs", s.handleIngestionRuns)
	mux.HandleFunc("GET /api/kb/documents/runs/{runID}", s.handleIngestionRun)
	mux.HandleFunc("DELETE /api/kb/documents/{docID}", s.handleKBDocumentDelete)
	mux.HandleFunc("GET /api/kb/documents/deletions", s.handleKBDeletions)
	mux.HandleFunc("POST /api/kb/documents/deletions/{logID}/retry", s.handleKBDeletionRetry)
	mux.HandleFunc("POST /api/kb/documents/deletions/{logID}/rollback", s.handleKBDeletionRollback)
	mux.HandleFunc("GET /api/wiki/stats", s.handleWikiStats)
	mux.HandleFunc("GET /api/wiki/pages", s.handleWikiPages)
	mux.HandleFunc("GET /api/wiki/pages/{pageID}", s.handleWikiPage)
	mux.HandleFunc("DELETE /api/wiki/pages/{pageID}", s.handleWikiPageDelete)
	mux.HandleFunc("POST /api/wiki/query", s.handleWikiQuery)
	mux.HandleFunc("POST /api/wiki/ingest", s.handleWikiIngest)
	mux.HandleFunc("POST /api/wiki/ingest/file", s.handleWikiIngestFile)
	mux.HandleFunc("POST /api/wiki/lint", s.handleWikiLint)
	mux.HandleFunc("GET /api/wiki/review", s.handleWikiReviewList)
	mux.HandleFunc("POST /api/wiki/review/resolve", s.handleWikiReviewResolve)
	mux.HandleFunc("POST /api/wiki/review/process", s.handleWikiReviewProcess)
	mux.HandleFunc("POST /api/wiki/backfill", s.handleWikiBackfill)
	mux.HandleFunc("GET /api/wiki/calibration", s.handleWikiCalibration)
	mux.HandleFunc("GET /api/skills", s.handleSkills)
	mux.HandleFunc("GET /api/skills/status", s.handleSkillStatus)
	mux.HandleFunc("POST /api/skills/reset", s.handleSkillReset)
	mux.HandleFunc("POST /api/skills/use", s.handleSkillUseBody)
	mux.HandleFunc("POST /api/skills/validate", s.handleSkillValidateBody)
	mux.HandleFunc("POST /api/skills/bulk-toggle", s.handleSkillBulkToggle)
	mux.HandleFunc("POST /api/skills/recommend", s.handleSkillRecommendBody)
	mux.HandleFunc("POST /api/skills/refresh", s.handleSkillRefresh)
	mux.HandleFunc("GET /api/skills/recommend", s.handleSkillRecommend)
	mux.HandleFunc("GET /api/skills/context", s.handleSkillContext)
	mux.HandleFunc("GET /api/skills/{skillID}", s.handleSkillGet)
	mux.HandleFunc("POST /api/skills/{skillID}/use", s.handleSkillUse)
	mux.HandleFunc("POST /api/skills/{skillID}/validate", s.handleSkillValidate)
	mux.HandleFunc("POST /api/skills/{skillID}/enable", s.handleSkillToggle)
	mux.HandleFunc("POST /api/skills/{skillID}/disable", s.handleSkillToggle)
	mux.HandleFunc("GET /api/mcp/status", s.handleMCPStatus)
	mux.HandleFunc("GET /api/mcp/tools", s.handleMCPTools)
	mux.HandleFunc("GET /api/mcp/resources", s.handleMCPResources)
	mux.HandleFunc("GET /api/mcp/prompts", s.handleMCPPrompts)
	mux.HandleFunc("GET /api/mcp/failures", s.handleMCPFailures)
	mux.HandleFunc("POST /api/mcp/retry", s.handleMCPRetry)
	mux.HandleFunc("POST /api/mcp/reload", s.handleMCPReload)
	mux.HandleFunc("POST /api/mcp/{serverName}/enable", s.handleMCPToggle)
	mux.HandleFunc("POST /api/mcp/{serverName}/disable", s.handleMCPToggle)
	mux.HandleFunc("GET /api/mcp/{serverName}/resources/read", s.handleMCPResourceRead)
	mux.HandleFunc("POST /api/mcp/{serverName}/prompts/{promptName}", s.handleMCPPromptGet)
	mux.HandleFunc("GET /api/eval/datasets", s.handleEvalDatasets)
	mux.HandleFunc("POST /api/eval/run", s.handleEvalRun)
	mux.HandleFunc("GET /api/eval/reports", s.handleEvalReports)
	mux.HandleFunc("POST /api/eval/compare", s.handleEvalCompare)
	mux.HandleFunc("GET /api/eval/tasks", s.handleEvalTasks)
	mux.HandleFunc("GET /api/eval/tasks/validate", s.handleEvalValidate)
	mux.HandleFunc("GET /api/eval/tasks/{taskID}", s.handleEvalTask)
	mux.HandleFunc("POST /api/eval/tasks/{taskID}/run", s.handleEvalRunTask)
	mux.HandleFunc("GET /api/eval/suites", s.handleEvalSuites)
	mux.HandleFunc("GET /api/eval/suites/{suiteName}", s.handleEvalSuite)
	mux.HandleFunc("GET /api/eval/suites/{suiteName}/baseline", s.handleEvalBaseline)
	mux.HandleFunc("POST /api/eval/suites/{suiteName}/baseline", s.handleEvalBaseline)
	mux.HandleFunc("POST /api/eval/suites/{suiteName}/run", s.handleEvalRunSuite)
	mux.HandleFunc("POST /api/eval/suites/{suiteName}/compare", s.handleEvalCompareBaseline)
	mux.HandleFunc("GET /api/eval/stats", s.handleEvalStats)
	mux.HandleFunc("GET /api/eval/benchmark/suites", s.handleEvalBenchmarkSuites)
	mux.HandleFunc("POST /api/eval/benchmark/run", s.handleEvalBenchmarkRun)
	mux.HandleFunc("GET /api/eval/benchmark/reports", s.handleEvalBenchmarkReports)
	mux.HandleFunc("GET /api/hooks", s.handleHooks)
	mux.HandleFunc("POST /api/hooks/trust", s.handleHookTrust)
	mux.HandleFunc("GET /api/ws/agent/{sid}", s.handleWebSocket)
	return s.withCORS(mux)
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if strings.HasPrefix(origin, "http://localhost") || strings.HasPrefix(origin, "http://127.0.0.1") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message}})
}

func decodeBody(r *http.Request, target any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	return decoder.Decode(target)
}

func (s *Server) handleAlive(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "alive"})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	health, ok := s.Runtime.Health()
	status := http.StatusOK
	if !ok {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, health)
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Skill     *string `json:"skill"`
		Profile   *string `json:"profile"`
		Workspace *string `json:"workspace"`
	}
	_ = decodeBody(r, &request)
	skill := ""
	profile := ""
	workspace := ""
	if request.Skill != nil {
		skill = *request.Skill
	}
	if request.Profile != nil {
		profile = *request.Profile
	}
	if request.Workspace != nil {
		workspace = *request.Workspace
	}
	session, err := s.Runtime.CreateSession(skill, profile, workspace)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_workspace", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": session.ID, "skill": session.Skill, "profile": session.Profile,
		"workspace": session.Workspace,
	})
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var request struct {
		SessionID       string           `json:"session_id"`
		Content         string           `json:"content"`
		ClientMessageID string           `json:"client_message_id"`
		Attachments     []map[string]any `json:"attachments"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	session, ok := s.Runtime.GetSession(request.SessionID)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", fmt.Sprintf("Unknown session_id: %s", request.SessionID))
		return
	}
	if s.Runtime.ModelName() == "" {
		writeError(w, http.StatusConflict, "provider_not_configured", "LLM provider is not configured. Run nexus init.")
		return
	}
	result := session.RunTurn(r.Context(), request.Content, request.ClientMessageID, "", request.Attachments, nil)
	if result.Error != "" && result.Status == "failed" {
		writeError(w, http.StatusInternalServerError, "internal_error", result.Error)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id": result.RunID, "session_id": session.ID,
		"answer": result.Answer, "status": result.Status,
	})
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var request struct {
		RunID  string `json:"run_id"`
		Reason string `json:"reason"`
	}
	_ = decodeBody(r, &request)
	s.cancelRun(request.RunID)
	writeJSON(w, http.StatusOK, map[string]any{"status": "cancelled", "run_id": request.RunID})
}

func (s *Server) handleCancelByRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("runID")
	s.cancelRun(runID)
	writeJSON(w, http.StatusOK, map[string]any{"status": "cancelled", "run_id": runID})
}

func (s *Server) cancelRun(runID string) {
	s.Runtime.CancelRun(runID)
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	var request struct {
		RunID    string `json:"run_id"`
		Approved bool   `json:"approved"`
	}
	_ = decodeBody(r, &request)
	status := "denied"
	if request.Approved {
		status = "confirmed"
	}
	resolved := s.Runtime.ResolveConfirmation("", request.RunID, request.Approved)
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "run_id": request.RunID, "resolved": resolved})
}

func (s *Server) handleConfirmByRun(w http.ResponseWriter, r *http.Request) {
	approved := r.URL.Query().Get("approved") != "false"
	status := "denied"
	if approved {
		status = "confirmed"
	}
	resolved := s.Runtime.ResolveConfirmation("", r.PathValue("runID"), approved)
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "run_id": r.PathValue("runID"), "resolved": resolved})
}

func (s *Server) handleRunSnapshot(w http.ResponseWriter, r *http.Request) {
	recovery := s.Runtime.RunRecovery(r.PathValue("runID"))
	if recovery == nil {
		writeError(w, http.StatusNotFound, "not_found", "Run not found")
		return
	}
	writeJSON(w, http.StatusOK, recovery)
}

func (s *Server) handleRetrySave(w http.ResponseWriter, r *http.Request) {
	session := s.Runtime.SessionByRunID(r.PathValue("runID"))
	if session == nil {
		writeError(w, http.StatusNotFound, "run_not_found", "未找到未保存的任务，请保留当前结果副本")
		return
	}
	recovery, err := session.RetrySave()
	if err != nil {
		writeError(w, http.StatusNotFound, "run_not_found", "未找到未保存的任务，请保留当前结果副本")
		return
	}
	writeJSON(w, http.StatusOK, recovery)
}

func (s *Server) handleSessionRecovery(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sid")
	if session, ok := s.Runtime.GetSession(sessionID); ok {
		if recovery := session.Recovery(); recovery != nil {
			writeJSON(w, http.StatusOK, map[string]any{"recovery": recovery})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery": s.Runtime.MemoryStore.LatestRunRecovery(sessionID)})
}

func (s *Server) handleRunSnapshotBySession(w http.ResponseWriter, r *http.Request) {
	session, ok := s.Runtime.GetSession(r.PathValue("sid"))
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"content": "", "cursor": 0})
		return
	}
	writeJSON(w, http.StatusOK, session.TokenSnapshot())
}

func (s *Server) handleSubmissionReceipt(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sid")
	clientMessageID := r.PathValue("clientMessageID")
	if session, ok := s.Runtime.GetSession(sessionID); ok {
		if receipt := session.SubmissionReceipt(clientMessageID); receipt != nil {
			writeJSON(w, http.StatusOK, receipt)
			return
		}
	}
	stored, err := s.Runtime.MemoryStore.GetSubmission(sessionID, clientMessageID)
	if err != nil || stored == nil {
		writeError(w, http.StatusNotFound, "submission_not_found", "服务端尚未收到此提交，可以使用原提交 ID 重试发送")
		return
	}
	runID, _ := stored["run_id"].(string)
	question, _ := stored["question"].(string)
	recovery := s.Runtime.RunRecovery(runID)
	if recovery == nil {
		recovery = map[string]any{
			"run_id": runID, "session_id": sessionID, "question": question,
			"status": "interrupted", "answer": "", "reason": "server_restarted", "detail": "",
			"journal": []string{}, "persisted": false, "save_error": "", "started": false,
			"execution_active": false, "failure_code": "", "next_action": "",
		}
	}
	stored["recovery"] = recovery
	writeJSON(w, http.StatusOK, stored)
}

func (s *Server) handleCancelSubmission(w http.ResponseWriter, r *http.Request) {
	session, ok := s.Runtime.GetSession(r.PathValue("sid"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Unknown session_id")
		return
	}
	receipt := session.SubmissionReceipt(r.PathValue("clientMessageID"))
	runID := ""
	if receipt != nil {
		runID, _ = receipt["run_id"].(string)
	}
	if runID != "" {
		s.Runtime.CancelRun(runID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "requested", "run_id": runID, "client_message_id": r.PathValue("clientMessageID"),
	})
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	sessions := s.Runtime.SessionsSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions, "count": len(sessions)})
}

func (s *Server) handleRecentSessions(w http.ResponseWriter, r *http.Request) {
	limit := intQuery(r, "limit", 5)
	offset := intQuery(r, "offset", 0)
	query := r.URL.Query().Get("query")
	sessions, hasMore, err := s.Runtime.RecentSessions(limit, offset, query)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions": sessions, "count": len(sessions), "has_more": hasMore,
	})
}

func (s *Server) handleDeleteSessions(w http.ResponseWriter, r *http.Request) {
	var request struct {
		SessionIDs []string `json:"session_ids"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	deleted, skipped := s.Runtime.DeleteSessions(request.SessionIDs)
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": deleted, "skipped": skipped, "count": len(deleted),
	})
}

func (s *Server) handleRestoreSession(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Skill     *string `json:"skill"`
		Profile   *string `json:"profile"`
		Workspace *string `json:"workspace"`
	}
	_ = decodeBody(r, &request)
	sessionID := ""
	if request.Skill != nil {
		sessionID = *request.Skill
	}
	workspace := ""
	if request.Workspace != nil {
		workspace = *request.Workspace
	}
	if sessionID == "" {
		if workspace == "" {
			sessionID, _ = s.Runtime.MemoryStore.FindLatestSessionAny()
		} else {
			sessionID, _ = s.Runtime.MemoryStore.FindLatestSession(workspace)
		}
	}
	session, err := s.Runtime.RestoreSession(sessionID, workspace)
	if err != nil {
		writeError(w, http.StatusNotFound, "session_not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": session.ID, "restored": true})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	session, ok := s.Runtime.GetSession(r.PathValue("sid"))
	if !ok {
		if restored, err := s.Runtime.RestoreSession(r.PathValue("sid"), ""); err == nil {
			session = restored
		} else {
			writeError(w, http.StatusNotFound, "not_found", "Unknown session_id")
			return
		}
	}
	thinking := any(nil)
	if session.ThinkingEffort != nil {
		thinking = *session.ThinkingEffort
	}
	planMode := session.PlanModeEnabled()
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": session.ID, "skill": session.Skill, "profile": session.Profile,
		"workspace": session.Workspace, "plan_mode": planMode,
		"thinking_effort": thinking,
	})
}

func (s *Server) handleSessionEvents(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sid")
	after := int64(intQuery(r, "after", 0))
	limit := intQuery(r, "limit", 2000)
	events, err := s.Runtime.MemoryStore.ListEvents(sessionID, after, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	var lastID int64
	if len(events) > 0 {
		lastID = events[len(events)-1].ID
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": sessionID, "events": events, "last_id": lastID, "count": len(events),
	})
}

func (s *Server) handleCheckpoints(w http.ResponseWriter, r *http.Request) {
	session, ok := s.sessionByPath(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Unknown session_id")
		return
	}
	checkpoints, err := session.Version.ListCheckpoints(100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": session.ID, "checkpoints": checkpoints})
}

func (s *Server) handleTodos(w http.ResponseWriter, r *http.Request) {
	session, ok := s.sessionByPath(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Unknown session_id")
		return
	}
	items := []map[string]any{}
	for _, item := range session.Todo.Items {
		items = append(items, map[string]any{
			"id": item.ID, "description": item.Description, "status": item.Status,
			"created_at": item.CreatedAt, "updated_at": item.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) handlePlanMode(w http.ResponseWriter, r *http.Request) {
	session, ok := s.sessionByPath(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Unknown session_id")
		return
	}
	var request struct {
		Enabled bool `json:"enabled"`
	}
	_ = decodeBody(r, &request)
	session.SetPlanMode(request.Enabled)
	writeJSON(w, http.StatusOK, map[string]any{"session_id": session.ID, "plan_mode": request.Enabled})
}

func (s *Server) handleThinkingEffort(w http.ResponseWriter, r *http.Request) {
	session, ok := s.sessionByPath(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Unknown session_id")
		return
	}
	var request struct {
		Effort *string `json:"effort"`
	}
	_ = decodeBody(r, &request)
	if request.Effort != nil {
		switch *request.Effort {
		case "none", "low", "medium", "high":
			session.ThinkingEffort = request.Effort
			session.Agent.ThinkingEffort = *request.Effort
		default:
			writeError(w, http.StatusBadRequest, "invalid_effort", "不支持的思考强度")
			return
		}
	} else {
		session.ThinkingEffort = nil
		session.Agent.ThinkingEffort = ""
	}
	var effort any
	if session.ThinkingEffort != nil {
		effort = *session.ThinkingEffort
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": session.ID, "thinking_effort": effort})
}

func (s *Server) handleRuntimeStatus(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	session, ok := s.Runtime.GetSession(sessionID)
	if !ok && sessionID != "" {
		if restored, err := s.Runtime.RestoreSession(sessionID, ""); err == nil {
			session = restored
			ok = true
		}
	}
	if !ok {
		session = s.Runtime.FirstSession()
	}
	model := s.Runtime.ModelName()
	if model == "" {
		model = "unknown"
	}
	ctxMax := 128000
	stmTokens := 0
	stepCount := 0
	usage := map[string]any{"input_tokens": 0, "output_tokens": 0}
	skillID := any(nil)
	if session != nil && session.SelectedSkill != "" {
		skillID = session.SelectedSkill
	} else if s.Runtime.Skills != nil && s.Runtime.Skills.Current != "" {
		skillID = s.Runtime.Skills.Current
	}
	if session != nil && session.Agent != nil {
		if session.Agent.Client != nil && session.Agent.Client.Caps.MaxContextTokens > 0 {
			ctxMax = session.Agent.Client.Caps.MaxContextTokens
		}
		usage = map[string]any{
			"input_tokens":  session.Agent.TotalUsage.InputTokens,
			"output_tokens": session.Agent.TotalUsage.OutputTokens,
		}
		stepCount = session.Agent.StepCount
		if session.Memory != nil {
			stmTokens = session.Memory.EstimateSTMTokens()
		}
	}
	contextUsage := any(nil)
	if session != nil {
		contextUsage = session.ContextUsage(ctxMax)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"model_id": model, "total_usage": usage, "ctx_max": ctxMax,
		"stm_tokens": stmTokens, "step_count": stepCount,
		"skill_id": skillID, "context_usage": contextUsage, "compaction": nil,
	})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	s.Runtime.CancelAllRuns()
	writeJSON(w, http.StatusOK, map[string]any{"status": "shutting_down"})
	if s.shutdown != nil {
		go func() {
			time.Sleep(time.Second)
			s.shutdown()
		}()
	}
}

func intQuery(r *http.Request, name string, fallback int) int {
	value := r.URL.Query().Get(name)
	if value == "" {
		return fallback
	}
	parsed := 0
	for _, char := range value {
		if char < '0' || char > '9' {
			return fallback
		}
		parsed = parsed*10 + int(char-'0')
	}
	return parsed
}

var _ = config.Config{}
var _ = store.Session{}
var _ = context.Background
