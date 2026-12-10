package server

import (
	"errors"
	"net/http"
	"time"

	"agentnexus/internal/app"
)

func (s *Server) handleSubagents(w http.ResponseWriter, r *http.Request) {
	records := s.Runtime.Subagents(r.PathValue("sid"))
	subagents := []map[string]any{}
	for _, record := range records {
		id, _ := record["id"].(string)
		name, _ := record["name"].(string)
		role, _ := record["role"].(string)
		task, _ := record["task"].(string)
		status, _ := record["status"].(string)
		waiting := 0
		if questions, ok := record["questions"].([]map[string]any); ok && status == "running" {
			for _, question := range questions {
				if question["status"] == "pending" {
					waiting++
				}
			}
		}
		switch status {
		case "running":
			status = "thinking"
			if waiting > 0 {
				status = "waiting"
			}
		case "cancelled":
			status = "interrupted"
		}
		errorText, _ := record["error"].(string)
		started := timestampValue(record["started_at"])
		var finished any
		if value, ok := record["finished_at"]; ok {
			finished = timestampValue(value)
		}
		subagents = append(subagents, map[string]any{
			"subagent_id": id, "name": name, "role": role, "task": task,
			"status": status, "current_tool": "", "started_at": started,
			"finished_at": finished, "steps_used": 0, "error": errorText,
			"child_run_id": record["child_run_id"], "collaborative": record["collaborative"], "waiting_questions": waiting,
			"updated_at": record["updated_at"],
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": r.PathValue("sid"), "subagents": subagents,
		"collaboration_enabled": s.Runtime.Settings().SubagentCollaborationEnabled,
	})
}

func timestampValue(value any) float64 {
	switch typed := value.(type) {
	case string:
		if parsed, err := time.Parse(time.RFC3339, typed); err == nil {
			return float64(parsed.UnixNano()) / 1e9
		}
	case float64:
		return typed
	}
	return 0
}

func (s *Server) handleSubagentMessages(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sid")
	subagentID := r.PathValue("subagentID")
	if r.Method == http.MethodGet {
		after := int64(intQuery(r, "after", 0))
		limit := min(500, max(1, intQuery(r, "limit", 500)))
		messages, err := s.Runtime.MemoryDB().ReadSubagentMessages(sessionID, subagentID, after, limit)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "collaboration_read_failed", "无法读取协作消息，请重试")
			return
		}
		lastID := after
		if len(messages) > 0 {
			lastID, _ = messages[len(messages)-1]["id"].(int64)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"messages": messages, "last_id": lastID, "count": len(messages),
		})
		return
	}
	if !s.Runtime.Settings().SubagentCollaborationEnabled {
		writeError(w, http.StatusConflict, "collaboration_disabled", "subagent collaboration is disabled")
		return
	}
	var request app.SubagentMessageInput
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "协作消息格式无效")
		return
	}
	if request.RequestID == "" && request.ChildRunID == "" && request.QuestionID == 0 {
		if !s.Runtime.SendSessionSubagentMessage(sessionID, subagentID, request.Content) {
			writeError(w, http.StatusConflict, "collaboration_conflict", "子任务无法接收消息")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "queued", "subagent_id": subagentID, "request_id": ""})
		return
	}
	receipt, err := s.Runtime.SubmitSubagentMessage(sessionID, subagentID, request)
	switch {
	case errors.Is(err, app.ErrSubagentNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, app.ErrSubagentMessage):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, app.ErrSubagentConflict):
		writeError(w, http.StatusConflict, "collaboration_conflict", err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "collaboration_save_failed", "无法保存协作消息，请重试")
	default:
		writeJSON(w, http.StatusOK, receipt)
	}
}

func (s *Server) handleSubagentCancel(w http.ResponseWriter, r *http.Request) {
	subagentID := r.PathValue("subagentID")
	status, found := s.Runtime.CancelSessionSubagent(r.PathValue("sid"), subagentID)
	if !found {
		writeError(w, http.StatusNotFound, "not_found", "subagent not found")
		return
	}
	if status == "cancelled" {
		status = "interrupted"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accepted": true, "subagent_id": subagentID,
		"subagent": map[string]any{"subagent_id": subagentID, "status": status},
	})
}
