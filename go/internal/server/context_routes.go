package server

import (
	"net/http"
	"strconv"
)

func (s *Server) handleContextSnapshot(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sid")
	runID := r.PathValue("runID")
	stepID := intQuery(r, "step", 0)
	if stepID == 0 {
		stepID, _ = strconv.Atoi(r.PathValue("stepID"))
	}
	if _, ok, err := s.Runtime.MemoryDB().TimelineRun(sessionID, r.URL.Query().Get("agent_id"), runID); err != nil || !ok {
		writeError(w, http.StatusNotFound, "not_found", "No context snapshot for step")
		return
	}
	snapshot, err := s.Runtime.MemoryDB().GetSnapshot(sessionID, runID, stepID)
	if err != nil || snapshot == nil {
		writeError(w, http.StatusNotFound, "not_found", "No context snapshot for step")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": sessionID, "run_id": runID, "step_id": stepID,
		"ts": snapshot["ts"], "message_count": snapshot["message_count"],
		"char_count": snapshot["char_count"], "messages": snapshot["messages"],
	})
}

func (s *Server) handleContextSteps(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sid")
	runID := r.PathValue("runID")
	steps, err := s.Runtime.MemoryDB().ListSnapshotSteps(sessionID, runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": sessionID, "run_id": runID, "steps": steps,
	})
}
