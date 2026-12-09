package server

import (
	"net/http"
	"time"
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
		switch status {
		case "running":
			status = "thinking"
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
	subagentID := r.PathValue("subagentID")
	if r.Method == http.MethodGet {
		messages := s.Runtime.SubagentMessages(subagentID)
		if len(messages) == 0 {
			after := int64(intQuery(r, "after", 0))
			limit := intQuery(r, "limit", 500)
			messages, _ = s.Runtime.MemoryDB().ListCollaborationMessages(r.PathValue("sid"), subagentID, after, limit)
		}
		lastID := int64(0)
		if len(messages) > 0 {
			switch id := messages[len(messages)-1]["id"].(type) {
			case int:
				lastID = int64(id)
			case int64:
				lastID = id
			}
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
	var request struct {
		Content string `json:"content"`
	}
	_ = decodeBody(r, &request)
	if !s.Runtime.SendSubagentMessage(subagentID, request.Content) {
		writeError(w, http.StatusConflict, "collaboration_conflict", "subagent is not running")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "queued", "subagent_id": subagentID, "request_id": "",
	})
}

func (s *Server) handleSubagentCancel(w http.ResponseWriter, r *http.Request) {
	subagentID := r.PathValue("subagentID")
	accepted := s.Runtime.CancelSubagent(subagentID)
	if !accepted {
		writeError(w, http.StatusNotFound, "not_found", "subagent not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accepted": true, "subagent_id": subagentID,
		"subagent": map[string]any{"subagent_id": subagentID, "status": "cancelled"},
	})
}
