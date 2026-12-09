package server

import "net/http"

func (s *Server) handleHooks(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.HookService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"hooks": []any{}, "trusted_fingerprints": []string{}, "journal": []any{}, "errors": []string{}})
		return
	}
	loaded, errors := s.Runtime.HookService().Discover(true)
	hooks := []map[string]any{}
	for _, item := range loaded {
		matcher := ""
		if item.Config.Matcher != nil {
			matcher = *item.Config.Matcher
		}
		hooks = append(hooks, map[string]any{
			"source": item.Source, "source_path": item.SourcePath,
			"event": item.Config.Event, "matcher": matcher,
			"command": item.Config.Command, "timeout": item.Config.Timeout,
			"async": item.Config.Async, "enabled": item.Config.Enabled,
			"on_failure": item.Config.OnFailure, "fingerprint": item.Fingerprint,
			"trusted": item.Trusted,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"hooks": hooks, "trusted_fingerprints": s.Runtime.HookService().TrustedFingerprints(),
		"journal": s.Runtime.HookService().Journal(50), "errors": errors,
	})
}

func (s *Server) handleHookTrust(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.HookService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "hooks unavailable")
		return
	}
	var request struct {
		Fingerprint string `json:"fingerprint"`
		Action      string `json:"action"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	switch request.Action {
	case "approve":
		if err := s.Runtime.HookService().Approve(request.Fingerprint); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
			return
		}
	case "revoke":
		if err := s.Runtime.HookService().Revoke(request.Fingerprint); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
			return
		}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":   "unknown action '" + request.Action + "'",
			"trusted": s.Runtime.HookService().TrustedFingerprints(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "trusted": s.Runtime.HookService().TrustedFingerprints(),
	})
}
