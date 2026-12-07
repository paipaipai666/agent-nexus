package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"agentnexus/internal/agent"
	"agentnexus/internal/agents"
	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/observability"
	"agentnexus/internal/tools"
	"agentnexus/internal/trace"
)

func (s *Server) firstSession() *appSession {
	for _, session := range s.Runtime.Sessions {
		return session
	}
	return nil
}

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

func (s *Server) handleMemorySearch(w http.ResponseWriter, r *http.Request) {
	longTerm, err := s.Runtime.LongTermMemory()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "module_unavailable", err.Error())
		return
	}
	var request struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	limit := request.Limit
	if limit <= 0 {
		limit = 5
	}
	results, err := longTerm.SearchText(request.Query, "", limit, 0.25)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results, "query": request.Query})
}

func (s *Server) handleMemoryClear(w http.ResponseWriter, r *http.Request) {
	if longTerm, err := s.Runtime.LongTermMemory(); err == nil {
		_ = longTerm.ClearAll()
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
	session := s.firstSession()
	if id := r.URL.Query().Get("session_id"); id != "" {
		if found, ok := s.Runtime.GetSession(id); ok {
			session = found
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
	session := s.firstSession()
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
			latest, err := s.Runtime.MemoryStore.FindLatestSession("")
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
	limit := intQuery(r, "limit", 0)
	messages, err := session.Version.GetMessages(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"messages": messages, "count": len(messages), "session_id": session.ID,
	})
}

func (s *Server) handleMemoryPending(w http.ResponseWriter, r *http.Request) {
	longTerm, err := s.Runtime.LongTermMemory()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"pending": []any{}, "count": 0})
		return
	}
	rows, err := longTerm.ListPending("pending", intQuery(r, "limit", 50))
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
	spans := trace.ReadSpans(s.Runtime.Config.TracesDir, days)
	tasks := map[string]struct{}{}
	inputTokens, outputTokens := 0, 0
	cacheHit, cacheMiss := 0, 0
	toolTotal, toolErrors := 0, 0
	latencies := []float64{}
	byModel := map[string]map[string]any{}
	byDate := map[string]map[string]any{}
	success := 0
	for _, span := range spans {
		traceID := span.TraceID
		date := time.Unix(0, int64(span.StartTime*1e9)).Format("2006-01-02")
		if span.Name == "task" {
			tasks[traceID] = struct{}{}
			latencies = append(latencies, span.LatencyMS)
			if status, _ := span.Metadata["status"].(string); status != "error" {
				success++
			}
		}
		if span.Name == "llm" {
			in := int(numberMeta(span.Metadata, "input_tokens"))
			out := int(numberMeta(span.Metadata, "output_tokens"))
			inputTokens += in
			outputTokens += out
			cacheHit += int(numberMeta(span.Metadata, "cache_hit_tokens"))
			cacheMiss += int(numberMeta(span.Metadata, "cache_miss_tokens"))
			model, _ := span.Metadata["model"].(string)
			if model == "" {
				model = "unknown"
			}
			entry := byModel[model]
			if entry == nil {
				entry = map[string]any{"input_tokens": 0, "output_tokens": 0, "tasks": 0, "cost_cny": 0.0}
				byModel[model] = entry
			}
			entry["input_tokens"] = intValue(entry["input_tokens"]) + in
			entry["output_tokens"] = intValue(entry["output_tokens"]) + out
			entry["cost_cny"] = floatValue(entry["cost_cny"]) + float64(in)*10/1e6 + float64(out)*30/1e6
			dateEntry := byDate[date]
			if dateEntry == nil {
				dateEntry = map[string]any{"input_tokens": 0, "output_tokens": 0, "cost_cny": 0.0}
				byDate[date] = dateEntry
			}
			dateEntry["input_tokens"] = intValue(dateEntry["input_tokens"]) + in
			dateEntry["output_tokens"] = intValue(dateEntry["output_tokens"]) + out
			dateEntry["cost_cny"] = floatValue(dateEntry["cost_cny"]) + float64(in)*10/1e6 + float64(out)*30/1e6
		}
		if span.Name == "tool" {
			toolTotal++
			if status, _ := span.Metadata["status"].(string); status == "error" {
				toolErrors++
			}
		}
	}
	sort.Float64s(latencies)
	p95 := percentile(latencies, 0.95)
	p99 := percentile(latencies, 0.99)
	maxLatency := 0.0
	avgLatency := 0.0
	if len(latencies) > 0 {
		maxLatency = latencies[len(latencies)-1]
		sum := 0.0
		for _, value := range latencies {
			sum += value
		}
		avgLatency = sum / float64(len(latencies))
	}
	cost := float64(inputTokens)*10/1e6 + float64(outputTokens)*30/1e6
	successRate := 0.0
	if len(tasks) > 0 {
		successRate = float64(success) / float64(len(tasks))
	}
	failureRate := 0.0
	if toolTotal > 0 {
		failureRate = float64(toolErrors) / float64(toolTotal)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_tasks": len(tasks), "total_input_tokens": inputTokens, "total_output_tokens": outputTokens,
		"total_cost_cny": cost, "avg_latency_ms": round1(avgLatency), "p95_latency_ms": round1(p95),
		"p99_latency_ms": round1(p99), "max_latency_ms": round1(maxLatency), "avg_retries": 0,
		"cost_per_query": cost / float64(maxInt(len(tasks), 1)), "by_model": byModel, "by_date": byDate,
		"total_cache_hit_tokens": cacheHit, "total_cache_miss_tokens": cacheMiss,
		"cache_hit_rate":       float64(cacheHit) / float64(maxInt(cacheHit+cacheMiss, 1)),
		"cache_saved_cost_cny": float64(cacheHit) * 10 / 1e6, "task_success_count": success,
		"task_success_rate": successRate, "tool_error_count": toolErrors,
		"tool_total_count": toolTotal, "tool_failure_rate": failureRate,
		"avg_context_length": 0, "max_context_length": 0,
	})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	days := intQuery(r, "days", 7)
	spans := trace.ReadSpans(s.Runtime.Config.TracesDir, days)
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
	spans := trace.ReadSpans(s.Runtime.Config.TracesDir, 0)
	out := []trace.Span{}
	for _, span := range spans {
		if span.TraceID == traceID {
			out = append(out, span)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trace_id": traceID, "spans": out})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	tool := r.URL.Query().Get("tool")
	limit := intQuery(r, "limit", 50)
	entries := s.Runtime.AuditSnapshot()
	if tool != "" {
		filtered := []toolsAuditEntry{}
		for _, entry := range entries {
			if entry.ToolName == tool {
				filtered = append(filtered, entry)
			}
		}
		entries = filtered
	}
	if len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "count": len(entries)})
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
	raw, _ := json.Marshal(s.Runtime.Config)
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
	if err := config.WriteYAML(path, data); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	s.reloadConfig(data, path)
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "key": request.Key})
}

func (s *Server) reloadConfig(data map[string]any, path string) {
	dir := filepath.Dir(path)
	cfg, err := config.FromMap(data, dir)
	if err != nil {
		return
	}
	if err := cfg.Finalize(dir); err != nil {
		return
	}
	*s.Runtime.Config = *cfg
	s.Runtime.ReloadClients()
}

func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	providers := []map[string]any{}
	for _, provider := range s.Runtime.Config.LLMProviders {
		key := provider.APIKey
		if key != "" {
			key = "****"
		}
		providers = append(providers, map[string]any{
			"name": provider.Name, "base_url": provider.BaseURL, "api_key": key,
			"timeout": provider.Timeout, "models": provider.Models,
		})
	}
	model, baseURL, _, _ := s.Runtime.Config.ActiveProfile()
	writeJSON(w, http.StatusOK, map[string]any{
		"providers": providers,
		"active":    s.Runtime.Config.ActiveProvider, "active_model": s.Runtime.Config.ActiveModel,
		"judge_model": s.Runtime.Config.JudgeModel,
		"legacy": map[string]any{
			"model_id": s.Runtime.Config.LLMModelID, "base_url": s.Runtime.Config.LLMBaseURL,
			"has_api_key": s.Runtime.Config.LLMAPIKey != "",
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
	if err := config.WriteYAML(path, data); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	s.reloadConfig(data, path)
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "count": len(providers)})
}

func (s *Server) handleActiveProvider(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Name string `json:"name"`
	}
	_ = decodeBody(r, &request)
	selector := strings.TrimSpace(request.Name)
	providerName := selector
	modelID := ""
	if index := strings.Index(selector, "/"); index >= 0 {
		providerName = selector[:index]
		modelID = selector[index+1:]
	}
	found := false
	for _, provider := range s.Runtime.Config.LLMProviders {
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
	path, _ := config.ConfigPath()
	data, _ := config.LoadYAML(path)
	data["active_provider"] = providerName
	data["active_model"] = providerName + "/" + modelID
	if err := config.WriteYAML(path, data); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	s.reloadConfig(data, path)
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "active": request.Name, "model_id": modelID})
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	session := s.firstSession()
	var caps agentsCaps
	model, baseURL, _, _ := s.Runtime.Config.ActiveProfile()
	if session != nil && session.Agent != nil {
		caps = session.Agent.Client.Caps
	} else {
		caps = agent.DetectCapabilities(s.Runtime.Config, model, baseURL)
	}
	source := "config"
	discoveryStatus := "ready"
	if caps.FromDefaultFallback {
		source = "unknown"
		discoveryStatus = "unknown"
	}
	disabled := []string{}
	writeJSON(w, http.StatusOK, map[string]any{
		"model": model, "base_url": baseURL, "source": source, "discovery_status": discoveryStatus,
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
	path, _ := config.ConfigPath()
	data, _ := config.LoadYAML(path)
	serialized, _ := json.Marshal(persona)
	var payload map[string]any
	_ = json.Unmarshal(serialized, &payload)
	data["persona"] = payload
	if err := config.WriteYAML(path, data); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	s.reloadConfig(data, path)
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "persona": persona})
}

func (s *Server) handleExtensions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": s.Runtime.Config.ExtensionsEnabled, "discovered": []any{},
		"load_report": map[string]any{"loaded": []any{}, "disabled": []any{}, "failed": []any{}},
	})
}

func (s *Server) handleVersionStatus(w http.ResponseWriter, r *http.Request) {
	session, ok := s.sessionFromQuery(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "unknown session_id")
		return
	}
	writeJSON(w, http.StatusOK, session.Version.Status())
}

func (s *Server) handleVersionLog(w http.ResponseWriter, r *http.Request) {
	session, ok := s.sessionFromQuery(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "unknown session_id")
		return
	}
	checkpoints, err := session.Version.ListCheckpoints(intQuery(r, "limit", 10))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkpoints": checkpoints, "total": len(checkpoints)})
}

func (s *Server) handleVersionUndo(w http.ResponseWriter, r *http.Request) {
	if session, ok := s.sessionFromQuery(r); ok && session.IsRunning() {
		writeError(w, http.StatusConflict, "run_in_progress", "任务执行中，暂不能修改会话历史")
		return
	}
	session, ok := s.sessionFromQuery(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "unknown session_id")
		return
	}
	checkpoint, err := session.Version.Undo()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if checkpoint == nil {
		writeError(w, http.StatusConflict, "no_undo", "no checkpoint to undo")
		return
	}
	s.restoreSessionMemory(session)
	writeJSON(w, http.StatusOK, map[string]any{"status": "undone", "checkpoint": checkpoint})
}

func (s *Server) handleVersionRedo(w http.ResponseWriter, r *http.Request) {
	if session, ok := s.sessionFromQuery(r); ok && session.IsRunning() {
		writeError(w, http.StatusConflict, "run_in_progress", "任务执行中，暂不能修改会话历史")
		return
	}
	session, ok := s.sessionFromQuery(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "unknown session_id")
		return
	}
	checkpoint, err := session.Version.Redo()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if checkpoint == nil {
		writeError(w, http.StatusConflict, "no_redo", "no checkpoint to redo")
		return
	}
	s.restoreSessionMemory(session)
	writeJSON(w, http.StatusOK, map[string]any{"status": "redone", "checkpoint": checkpoint})
}

func (s *Server) handleVersionReset(w http.ResponseWriter, r *http.Request) {
	if session, ok := s.sessionFromQuery(r); ok && session.IsRunning() {
		writeError(w, http.StatusConflict, "run_in_progress", "任务执行中，暂不能修改会话历史")
		return
	}
	session, ok := s.sessionFromQuery(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "unknown session_id")
		return
	}
	if err := session.Version.Reset(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	session.Memory.ShortTerm.Clear()
	writeJSON(w, http.StatusOK, map[string]any{"status": "reset"})
}

func (s *Server) handleVersionJump(w http.ResponseWriter, r *http.Request) {
	if session, ok := s.sessionFromQuery(r); ok && session.IsRunning() {
		writeError(w, http.StatusConflict, "run_in_progress", "任务执行中，暂不能修改会话历史")
		return
	}
	session, ok := s.sessionFromQuery(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "unknown session_id")
		return
	}
	checkpoint, err := session.Version.Jump(r.URL.Query().Get("cp_id"))
	if err != nil || checkpoint == nil {
		writeError(w, http.StatusNotFound, "not_found", "checkpoint not found")
		return
	}
	s.restoreSessionMemory(session)
	writeJSON(w, http.StatusOK, map[string]any{"status": "restored", "checkpoint": checkpoint})
}

func (s *Server) handleVersionCompact(w http.ResponseWriter, r *http.Request) {
	if session, ok := s.sessionFromQuery(r); ok && session.IsRunning() {
		writeError(w, http.StatusConflict, "run_in_progress", "任务执行中，暂不能修改会话历史")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "compacted", "tokens_saved": 0})
}

func (s *Server) sessionFromQuery(r *http.Request) (*app.Session, bool) {
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		session := s.firstSession()
		return session, session != nil
	}
	if session, ok := s.Runtime.GetSession(sessionID); ok {
		return session, true
	}
	session, err := s.Runtime.RestoreSession(sessionID, "")
	if err != nil {
		return nil, false
	}
	return session, true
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

func (s *Server) restoreSessionMemory(session *app.Session) {
	if session == nil || session.Memory == nil {
		return
	}
	snapshot, ok := session.Version.RestoreSnapshot(50)
	if ok {
		session.Memory.RestoreSnapshot(snapshot)
	}
}

func numberMeta(metadata map[string]any, key string) float64 {
	switch value := metadata[key].(type) {
	case float64:
		return value
	case int:
		return float64(value)
	case int64:
		return float64(value)
	default:
		return 0
	}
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

func floatValue(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	default:
		return 0
	}
}

func percentile(sorted []float64, ratio float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	index := int(float64(len(sorted))*ratio) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

func round1(value float64) float64 {
	return float64(int(value*10+0.5)) / 10
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type toolsAuditEntry = tools.AuditEntry
type agentsCaps = agents.ModelCapabilities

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
	if err := longTerm.SetPendingStatus(id, "rejected"); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "rejected", "pending_id": id})
}

func (s *Server) handleMemoryReflect(w http.ResponseWriter, r *http.Request) {
	days := intQuery(r, "days", 7)
	maxMemories := intQuery(r, "max_memories", 50)
	writeJSON(w, http.StatusOK, s.Runtime.ReflectMemory(days, maxMemories))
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
