package server

import "net/http"

func (s *Server) handleMCPStatus(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"started": false, "servers": []any{}, "total_tools": 0,
			"total_resources": 0, "total_prompts": 0,
		})
		return
	}
	writeJSON(w, http.StatusOK, s.Runtime.MCPService().Status())
}

func (s *Server) handleMCPTools(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"tools": []any{}, "count": 0})
		return
	}
	tools := s.Runtime.MCPService().ListTools(r.URL.Query().Get("server"))
	writeJSON(w, http.StatusOK, map[string]any{"tools": tools, "count": len(tools)})
}

func (s *Server) handleMCPResources(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"resources": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resources": s.Runtime.MCPService().ListResources(r.URL.Query().Get("server"))})
}

func (s *Server) handleMCPPrompts(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"prompts": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"prompts": s.Runtime.MCPService().ListPrompts(r.URL.Query().Get("server"))})
}

func (s *Server) handleMCPFailures(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"failures": []any{}, "count": 0})
		return
	}
	failures := s.Runtime.MCPService().Failures()
	writeJSON(w, http.StatusOK, map[string]any{"failures": failures, "count": len(failures)})
}

func (s *Server) handleMCPRetry(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "MCP manager not initialized")
		return
	}
	result := s.Runtime.MCPService().Retry(r.URL.Query().Get("server"))
	writeJSON(w, http.StatusOK, map[string]any{"status": "retried", "result": result})
}

func (s *Server) handleMCPReload(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "MCP manager not initialized")
		return
	}
	result := s.Runtime.MCPService().Reload(r.URL.Query().Get("server"))
	writeJSON(w, http.StatusOK, map[string]any{"status": "reloaded", "result": result})
}

func (s *Server) handleMCPToggle(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "MCP manager not initialized")
		return
	}
	name := r.PathValue("serverName")
	enable := len(r.URL.Path) >= 7 && r.URL.Path[len(r.URL.Path)-7:] == "/enable"
	if err := s.Runtime.MCPService().SetEnabled(name, enable); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	status := map[string]string{"status": "disabled"}
	if enable {
		status["status"] = "enabled"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": status["status"], "server": name, "snapshot": s.Runtime.MCPService().Status(),
	})
}

func (s *Server) handleMCPResourceRead(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "MCP manager not initialized")
		return
	}
	result, err := s.Runtime.MCPService().ReadResource(r.PathValue("serverName"), r.URL.Query().Get("uri"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func (s *Server) handleMCPPromptGet(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.MCPService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "MCP manager not initialized")
		return
	}
	var request struct {
		Arguments map[string]any `json:"arguments"`
	}
	_ = decodeBody(r, &request)
	result, err := s.Runtime.MCPService().GetPrompt(r.PathValue("serverName"), r.PathValue("promptName"), request.Arguments)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}
