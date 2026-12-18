package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"agentnexus/internal/agent"
	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/observability"
	"agentnexus/internal/react"
	"agentnexus/internal/trace"
)

type appSession = app.Session

func (s *Server) handleMemoryLong(w http.ResponseWriter, r *http.Request) {
	longTerm, err := s.Runtime.LongTermMemory()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	limit := intQuery(r, "limit", 20)
	memories, err := longTerm.ListRecent(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"memories": memories, "count": len(memories)})
}

func (s *Server) handleMemoryClear(w http.ResponseWriter, r *http.Request) {
	longTerm, err := s.Runtime.LongTermMemory()
	if err == nil {
		err = longTerm.ClearAll()
	}
	if err != nil {
		writeError(w, 500, "clear_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "cleared"})
}

func (s *Server) handleMemoryDelete(w http.ResponseWriter, r *http.Request) {
	longTerm, err := s.Runtime.LongTermMemory()
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "memory unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("memoryID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "invalid memory id")
		return
	}
	if err := longTerm.Delete(id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "memory_id": id})
}

func (s *Server) handleMemoryShort(w http.ResponseWriter, r *http.Request) {
	session := s.Runtime.FirstSession()
	if id := r.URL.Query().Get("session_id"); id != "" {
		if found, ok := s.Runtime.GetSession(id); ok {
			session = found
		} else {
			writeError(w, http.StatusNotFound, "not_found", "unknown session_id")
			return
		}
	}
	if session == nil || session.Memory == nil {
		writeJSON(w, http.StatusOK, map[string]any{"messages": []any{}, "count": 0})
		return
	}
	messages := []map[string]any{}
	for _, entry := range session.Memory.ShortTerm.All() {
		messages = append(messages, map[string]any{
			"role": entry.Role, "content": entry.Content, "ts": entry.TS,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": messages, "count": len(messages)})
}

func (s *Server) handleMemoryShortClear(w http.ResponseWriter, r *http.Request) {
	session := s.Runtime.FirstSession()
	if id := r.URL.Query().Get("session_id"); id != "" {
		if found, ok := s.Runtime.GetSession(id); ok {
			session = found
		} else {
			writeError(w, http.StatusNotFound, "not_found", "unknown session_id")
			return
		}
	}
	if session != nil && session.Memory != nil {
		session.Memory.ShortTerm.Clear()
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "cleared"})
}

func (s *Server) handleMemoryShortHistory(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	session, ok := s.Runtime.GetSession(sessionID)
	if !ok {
		if sessionID == "" {
			latest, err := s.Runtime.MemoryDB().FindLatestSession("")
			if err == nil && latest != "" {
				session, _ = s.Runtime.RestoreSession(latest, "")
			}
		} else {
			session, _ = s.Runtime.RestoreSession(sessionID, "")
		}
	}
	if session == nil {
		writeJSON(w, http.StatusOK, map[string]any{"messages": []any{}, "count": 0})
		return
	}
	var before int64
	if raw := r.URL.Query().Get("before_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_before_id", "before_id must be a positive message id")
			return
		}
		before = id
	}
	page, err := session.Version.HistoryPage(intQuery(r, "limit", 0), before)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"messages": page.Messages, "count": len(page.Messages), "session_id": session.ID,
		"has_more": page.BeforeID != "", "before_id": page.BeforeID,
	})
}

func (s *Server) handleMemoryPending(w http.ResponseWriter, r *http.Request) {
	manager, err := s.Runtime.PreferenceManager(r.URL.Query().Get("session_id"))
	if err != nil {
		writeError(w, 404, "not_found", err.Error())
		return
	}
	rows, err := manager.LongTerm.ListPending("pending", intQuery(r, "limit", 50), manager.Workspace)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pending": rows, "count": len(rows)})
}

func (s *Server) handleMemoryStats(w http.ResponseWriter, r *http.Request) {
	longTerm, err := s.Runtime.LongTermMemory()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"total": 0, "by_category": map[string]int{}, "never_accessed": 0,
			"never_accessed_rate": 0, "superseded": 0, "pending": 0,
		})
		return
	}
	stats, err := longTerm.StatsDetailed()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	days := intQuery(r, "days", 7)
	writeJSON(w, http.StatusOK, observability.ComputeStats(s.Runtime.Settings().TracesDir, days))
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	days := intQuery(r, "days", 7)
	spans := trace.ReadSpans(s.Runtime.Settings().TracesDir, days)
	type traceInfo struct {
		TraceID   string       `json:"trace_id"`
		Date      string       `json:"date"`
		SpanCount int          `json:"span_count"`
		Spans     []trace.Span `json:"spans"`
	}
	byTrace := map[string]*traceInfo{}
	order := []string{}
	for _, span := range spans {
		info := byTrace[span.TraceID]
		if info == nil {
			info = &traceInfo{TraceID: span.TraceID, Date: time.Unix(0, int64(span.StartTime*1e9)).Format("2006-01-02")}
			byTrace[span.TraceID] = info
			order = append(order, span.TraceID)
		}
		info.Spans = append(info.Spans, span)
		info.SpanCount++
	}
	traces := []*traceInfo{}
	for index, id := range order {
		if index >= 50 {
			break
		}
		traces = append(traces, byTrace[id])
	}
	writeJSON(w, http.StatusOK, map[string]any{"traces": traces, "total": len(byTrace)})
}

func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	traceID := r.PathValue("traceID")
	spans := trace.ReadSpans(s.Runtime.Settings().TracesDir, 0)
	out := []trace.Span{}
	for _, span := range spans {
		if span.TraceID == traceID {
			out = append(out, span)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trace_id": traceID, "spans": out})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["session_id"]) != 1 || strings.TrimSpace(query.Get("session_id")) == "" || len(query["tool"]) > 1 || len(query["limit"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "provide one session_id and at most one tool and limit")
		return
	}
	limit := 50
	if query.Has("limit") {
		limit = intQuery(r, "limit", 0)
		if limit < 1 || limit > 100 {
			writeError(w, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 100")
			return
		}
	}
	session, ok := s.Runtime.GetSession(query.Get("session_id"))
	if !ok || session.Agent == nil || session.Agent.Registry == nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	entries := session.Agent.Registry.RecentAudit(query.Get("tool"), limit)
	writeJSON(w, http.StatusOK, map[string]any{"session_id": session.ID, "entries": entries, "count": len(entries)})
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	home, err := config.HomeDir()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	alerts := observability.ReadAlerts(home, intQuery(r, "days", 7), r.URL.Query().Get("severity"))
	writeJSON(w, http.StatusOK, map[string]any{"alerts": alerts, "total": len(alerts)})
}

func (s *Server) handleAlertRules(w http.ResponseWriter, r *http.Request) {
	rules := []map[string]any{
		{"name": "cost_exceed", "severity": "warning", "description": "单次运行成本超过阈值", "threshold_cny": 10.0},
		{"name": "tool_failure_spike", "severity": "warning", "description": "工具失败率超过阈值", "threshold": 0.3},
		{"name": "task_success_rate", "severity": "critical", "description": "任务成功率低于阈值", "threshold": 0.7},
		{"name": "drift_critical", "severity": "critical", "description": "检测到 critical 漂移信号"},
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "total": len(rules)})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.configPayload())
}

func (s *Server) configPayload() map[string]any {
	raw, _ := json.Marshal(s.Runtime.Settings())
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	for key := range payload {
		if strings.Contains(key, "api_key") {
			if value, _ := payload[key].(string); value != "" {
				payload[key] = "****"
			}
		}
	}
	if providers, ok := payload["llm_providers"].([]any); ok {
		for _, item := range providers {
			if provider, ok := item.(map[string]any); ok {
				if value, _ := provider["api_key"].(string); value != "" {
					provider["api_key"] = "****"
				}
			}
		}
	}
	if persona, ok := payload["persona"]; ok {
		payload["persona"] = persona
	}
	cwd, _ := os.Getwd()
	payload["cwd"] = cwd
	return payload
}

func (s *Server) handleConfigUpdate(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Key   string `json:"key"`
		Value any    `json:"value"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if request.Key == "shell_blacklist" {
		writeError(w, http.StatusForbidden, "forbidden", "Key 'shell_blacklist' is security-sensitive and cannot be modified via API")
		return
	}
	if !isSettableConfigKey(request.Key) {
		writeError(w, http.StatusBadRequest, "bad_request", "Key '"+request.Key+"' is not settable")
		return
	}
	s.configWriteMu.Lock()
	defer s.configWriteMu.Unlock()
	path, err := config.ConfigPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	data, err := config.LoadYAML(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	data[request.Key] = request.Value
	if err := s.applyConfig(data, path); err != nil {
		writeReloadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "key": request.Key})
}

var errConfigWrite = errors.New("could not persist config")

func (s *Server) applyConfig(data map[string]any, path string) error {
	dir := filepath.Dir(path)
	cfg, err := config.FromMap(data, dir)
	if err != nil {
		return err
	}
	if err := cfg.Finalize(dir); err != nil {
		return err
	}
	return s.Runtime.ApplyConfigWithPersistence(cfg, func() error {
		if err := config.WriteYAML(path, data); err != nil {
			return errConfigWrite
		}
		return nil
	})
}

func writeReloadError(w http.ResponseWriter, err error) {
	if errors.Is(err, app.ErrSessionRunning) {
		writeError(w, http.StatusConflict, "run_in_progress", "任务执行中，暂不能修改配置")
		return
	}
	if errors.Is(err, errConfigWrite) {
		writeError(w, http.StatusInternalServerError, "config_save_failed", "无法保存配置，请检查配置目录后重试")
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
}

func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	providers := []map[string]any{}
	for _, provider := range s.Runtime.Settings().LLMProviders {
		key := provider.APIKey
		if key != "" {
			key = "****"
		}
		providers = append(providers, map[string]any{
			"name": provider.Name, "base_url": provider.BaseURL, "api_key": key,
			"timeout": provider.Timeout, "models": provider.Models,
		})
	}
	model, baseURL, _, _ := s.Runtime.Settings().ActiveProfile()
	writeJSON(w, http.StatusOK, map[string]any{
		"providers": providers,
		"active":    s.Runtime.Settings().ActiveProvider, "active_model": s.Runtime.Settings().ActiveModel,
		"judge_model": s.Runtime.Settings().JudgeModel,
		"legacy": map[string]any{
			"model_id": s.Runtime.Settings().LLMModelID, "base_url": s.Runtime.Settings().LLMBaseURL,
			"has_api_key": s.Runtime.Settings().LLMAPIKey != "",
		},
		"resolved": map[string]any{"model_id": model, "base_url": baseURL},
	})
}

func (s *Server) handleUpdateProviders(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Providers []config.LLMProvider `json:"providers"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	s.configWriteMu.Lock()
	defer s.configWriteMu.Unlock()
	path, err := config.ConfigPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	data, err := config.LoadYAML(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	storedKeys := map[string]string{}
	if existing, ok := data["llm_providers"].([]any); ok {
		for _, item := range existing {
			mapping, _ := item.(map[string]any)
			name, _ := mapping["name"].(string)
			key, _ := mapping["api_key"].(string)
			if name != "" {
				storedKeys[name] = key
			}
		}
	}
	for index := range request.Providers {
		if request.Providers[index].APIKey == "" || request.Providers[index].APIKey == "****" {
			request.Providers[index].APIKey = storedKeys[request.Providers[index].Name]
		}
	}
	serialized, _ := json.Marshal(request.Providers)
	var providers []map[string]any
	_ = json.Unmarshal(serialized, &providers)
	data["llm_providers"] = providers
	if err := s.applyConfig(data, path); err != nil {
		writeReloadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "count": len(providers)})
}

func (s *Server) handleActiveProvider(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Name string `json:"name"`
	}
	_ = decodeBody(r, &request)
	s.configWriteMu.Lock()
	defer s.configWriteMu.Unlock()
	selector := strings.TrimSpace(request.Name)
	providerName := selector
	modelID := ""
	if index := strings.Index(selector, "/"); index >= 0 {
		providerName = selector[:index]
		modelID = selector[index+1:]
	}
	found := false
	for _, provider := range s.Runtime.Settings().LLMProviders {
		if provider.Name != providerName {
			continue
		}
		found = true
		modelIDs := []string{}
		for _, model := range provider.Models {
			modelIDs = append(modelIDs, model.ModelID)
		}
		if modelID == "" && len(modelIDs) > 0 {
			modelID = modelIDs[0]
		}
		if modelID != "" {
			valid := false
			for _, id := range modelIDs {
				if id == modelID {
					valid = true
					break
				}
			}
			if !valid {
				writeError(w, http.StatusNotFound, "not_found", "Unknown model: "+selector)
				return
			}
		}
		break
	}
	if !found || modelID == "" {
		writeError(w, http.StatusNotFound, "not_found", "provider or model not found")
		return
	}
	path, err := config.ConfigPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	data, err := config.LoadYAML(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	data["active_provider"] = providerName
	data["active_model"] = providerName + "/" + modelID
	if err := s.applyConfig(data, path); err != nil {
		writeReloadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "active": request.Name, "model_id": modelID})
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	settings := s.Runtime.Settings()
	model, baseURL, _, _ := settings.ActiveProfile()
	session := s.Runtime.FirstSession()
	caps := agent.DetectCapabilities(settings, model, baseURL)
	disabled := []string{}
	if session != nil && session.Agent != nil && session.Agent.Client != nil {
		caps = session.Agent.Client.Caps
		if tracker := session.Agent.Client.Tracker; tracker != nil {
			for feature := range tracker.DisabledFeatures {
				disabled = append(disabled, feature)
			}
			sort.Strings(disabled)
		}
	}
	source := "config"
	if caps.FromDefaultFallback {
		source = "unknown"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"model": model, "base_url": baseURL, "source": source,
		"tool_calling": caps.SupportsToolCalling, "json_mode": caps.SupportsJSONMode,
		"json_schema": caps.SupportsJSONSchema, "thinking": caps.SupportsThinking,
		"vision": caps.SupportsVision, "parallel_tool_calls": caps.SupportsParallelToolCalls,
		"max_context_tokens": caps.MaxContextTokens, "max_output_tokens": caps.MaxOutputTokens,
		"session_disabled": disabled,
	})
}

func (s *Server) handlePersona(w http.ResponseWriter, r *http.Request) {
	var persona config.PersonaConfig
	if err := decodeBody(r, &persona); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	s.configWriteMu.Lock()
	defer s.configWriteMu.Unlock()
	path, err := config.ConfigPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	data, err := config.LoadYAML(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	serialized, _ := json.Marshal(persona)
	var payload map[string]any
	_ = json.Unmarshal(serialized, &payload)
	data["persona"] = payload
	if err := s.applyConfig(data, path); err != nil {
		writeReloadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "persona": persona})
}

func (s *Server) handleExtensions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": s.Runtime.Settings().ExtensionsEnabled, "discovered": []any{},
		"load_report": map[string]any{"loaded": []any{}, "disabled": []any{}, "failed": []any{}},
	})
}

func (s *Server) handleVersionStatus(w http.ResponseWriter, r *http.Request) {
	session := s.versionSession(w, r, nil)
	if session == nil {
		return
	}
	writeJSON(w, http.StatusOK, session.Version.Status())
}

func (s *Server) handleVersionLog(w http.ResponseWriter, r *http.Request) {
	session := s.versionSession(w, r, nil)
	if session == nil {
		return
	}
	checkpoints, err := session.Version.ListCheckpoints(intQuery(r, "limit", 10))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkpoints": checkpoints, "total": len(checkpoints)})
}

func rejectBusyHistoryChange(w http.ResponseWriter, err error) bool {
	if !errors.Is(err, app.ErrSessionRunning) {
		return false
	}
	writeError(w, http.StatusConflict, "run_in_progress", "任务执行中，暂不能修改会话历史")
	return true
}

func (s *Server) handleVersionUndo(w http.ResponseWriter, r *http.Request) {
	session := s.versionSession(w, r, nil)
	if session == nil {
		return
	}
	checkpoint, err := session.Undo()
	if rejectBusyHistoryChange(w, err) {
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if checkpoint == nil {
		writeError(w, http.StatusConflict, "no_undo", "no checkpoint to undo")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "undone", "checkpoint": checkpoint})
}

func (s *Server) handleVersionRedo(w http.ResponseWriter, r *http.Request) {
	session := s.versionSession(w, r, nil)
	if session == nil {
		return
	}
	checkpoint, err := session.Redo()
	if rejectBusyHistoryChange(w, err) {
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if checkpoint == nil {
		writeError(w, http.StatusConflict, "no_redo", "no checkpoint to redo")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "redone", "checkpoint": checkpoint})
}

func (s *Server) handleVersionReset(w http.ResponseWriter, r *http.Request) {
	session := s.versionSession(w, r, nil)
	if session == nil {
		return
	}
	err := session.ResetHistory()
	if rejectBusyHistoryChange(w, err) {
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "reset"})
}

func (s *Server) handleVersionJump(w http.ResponseWriter, r *http.Request) {
	session := s.versionSession(w, r, nil)
	if session == nil {
		return
	}
	checkpoint, err := session.Jump(r.URL.Query().Get("cp_id"))
	if rejectBusyHistoryChange(w, err) {
		return
	}
	if err != nil || checkpoint == nil {
		writeError(w, http.StatusNotFound, "not_found", "checkpoint not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "restored", "checkpoint": checkpoint})
}

func (s *Server) handleVersionCompact(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID *string `json:"session_id"`
	}
	if err := decodeBody(r, &body); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid compact request")
		return
	}
	session := s.versionSession(w, r, body.SessionID)
	if session == nil {
		return
	}
	if session.IsRunning() {
		writeError(w, http.StatusConflict, "run_in_progress", "任务执行中，暂不能修改会话历史")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "compacted", "tokens_saved": 0})
}

func (s *Server) versionSession(w http.ResponseWriter, r *http.Request, bodyID *string) *app.Session {
	query, err := url.ParseQuery(r.URL.RawQuery)
	sessionID := query.Get("session_id")
	if bodyID != nil && !query.Has("session_id") {
		sessionID = *bodyID
	}
	if err != nil || len(query["session_id"]) > 1 || strings.TrimSpace(sessionID) == "" || (bodyID != nil && *bodyID != sessionID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "provide one unambiguous session_id")
		return nil
	}
	if session, ok := s.Runtime.GetSession(sessionID); ok {
		return session
	}
	session, err := s.Runtime.RestoreSession(sessionID, "")
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "unknown session_id")
		return nil
	}
	return session
}

func (s *Server) sessionByPath(r *http.Request) (*app.Session, bool) {
	sessionID := r.PathValue("sid")
	if session, ok := s.Runtime.GetSession(sessionID); ok {
		return session, true
	}
	session, err := s.Runtime.RestoreSession(sessionID, "")
	if err != nil {
		return nil, false
	}
	return session, true
}

func intValue(value any) int {
	switch v := value.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}

type agentsCaps = react.ModelCapabilities

func (s *Server) handlePendingApprove(w http.ResponseWriter, r *http.Request) {
	longTerm, err := s.Runtime.LongTermMemory()
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "long-term memory unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("pendingID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "invalid pending id")
		return
	}
	pending, err := longTerm.GetPending(id)
	if err != nil || pending == nil {
		writeError(w, 404, "not_found", "unknown proposal")
		return
	}
	manager, err := s.Runtime.PreferenceManager(r.URL.Query().Get("session_id"))
	if err != nil || pending["workspace_path"] != manager.Workspace {
		writeError(w, 404, "not_found", "proposal outside workspace")
		return
	}
	if pending["source"] == "preference" {
		pref, err := manager.Preferences.Approve(id)
		if err != nil {
			writeError(w, 409, "preference_conflict", err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"status": "approved", "preference": pref})
		return
	}
	result, err := longTerm.ApprovePending(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if result["status"] == "error" {
		writeError(w, http.StatusNotFound, "not_found", stringValueFrom(result["error"]))
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handlePendingReject(w http.ResponseWriter, r *http.Request) {
	longTerm, err := s.Runtime.LongTermMemory()
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "long-term memory unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("pendingID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "invalid pending id")
		return
	}
	pending, err := longTerm.GetPending(id)
	if err != nil || pending == nil {
		writeError(w, http.StatusNotFound, "not_found", "pending not found")
		return
	}
	manager, err := s.Runtime.PreferenceManager(r.URL.Query().Get("session_id"))
	if err != nil || pending["workspace_path"] != manager.Workspace {
		writeError(w, 404, "not_found", "proposal outside workspace")
		return
	}
	if err := longTerm.SetPendingStatus(id, "rejected"); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "rejected", "pending_id": id})
}

func (s *Server) handleMemoryReflect(w http.ResponseWriter, r *http.Request) {
	days := intQuery(r, "days", 7)
	maxMemories := intQuery(r, "max_memories", 50)
	manager, err := s.Runtime.PreferenceManager(r.URL.Query().Get("session_id"))
	if err != nil || manager.Workspace == "" {
		writeError(w, 400, "invalid_request", "select a session to reflect")
		return
	}
	if !manager.CanRead() || !manager.CanWrite() {
		writeError(w, 409, "paused", "memory is paused")
		return
	}
	writeJSON(w, http.StatusOK, s.Runtime.ReflectWorkspace(manager.Workspace, days, maxMemories))
}

func stringValueFrom(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func isSettableConfigKey(key string) bool {
	special := map[string]bool{
		"active_model": true, "judge_model": true, "active_provider": true,
		"model_tool_calling": true, "model_json_mode": true, "model_thinking": true,
		"model_thinking_effort": true, "model_context_length": true,
		"model_max_output_tokens": true, "model_supports_vision": true,
		"model_supports_parallel_tool_calls": true,
	}
	if special[key] {
		return true
	}
	configType := reflect.TypeOf(config.Config{})
	for index := 0; index < configType.NumField(); index++ {
		field := configType.Field(index)
		if field.Tag.Get("yaml") == key {
			return true
		}
	}
	return false
}
