package server

import (
	"net/http"

	"agentnexus/internal/app"
)

func (s *Server) handlePreferences(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("session_id")
	m, err := s.Runtime.PreferenceManager(id)
	if err != nil {
		writeError(w, 404, "not_found", err.Error())
		return
	}
	var pref app.Preference
	switch r.Method {
	case http.MethodGet:
		rows, err := m.Preferences.List(r.Context())
		if err != nil {
			writeError(w, 500, "read_failed", err.Error())
			return
		}
		pending, err := m.LongTerm.ListPending("pending", 50, m.Workspace)
		if err != nil {
			writeError(w, 500, "read_failed", err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"preferences": rows, "usage": m.LastUsage(), "pending": pending, "read": m.CanRead(), "write": m.CanWrite(), "workspace": m.Workspace})
		return
	case http.MethodPatch:
		var patch struct {
			Read  *bool `json:"read"`
			Write *bool `json:"write"`
		}
		if id == "" || decodeBody(r, &patch) != nil || patch.Read == nil || patch.Write == nil {
			writeError(w, 400, "invalid_request", "session_id, read and write required")
			return
		}
		m.SetAccess(*patch.Read, *patch.Write)
		writeJSON(w, 200, map[string]bool{"read": m.CanRead(), "write": m.CanWrite()})
		return
	case http.MethodPut, http.MethodDelete:
		if err := decodeBody(r, &pref); err != nil {
			writeError(w, 400, "invalid_request", err.Error())
			return
		}
		if r.Method == http.MethodPut {
			pref, err = m.Preferences.Set(pref)
		} else {
			err = m.Preferences.Remove(pref)
		}
		if err != nil {
			writeError(w, 409, "preference_conflict", err.Error())
			return
		}
		writeJSON(w, 200, pref)
	}
}
