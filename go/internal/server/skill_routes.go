package server

import (
	"net/http"
	"strings"
)

func (s *Server) handleSkills(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"skills": []any{}})
		return
	}
	skills := []map[string]any{}
	for _, entry := range s.Runtime.SkillService().Registry.List() {
		skills = append(skills, map[string]any{
			"id": entry.QualifiedID(), "namespace": entry.Namespace,
			"workflow_id": entry.WorkflowID, "display_name": entry.DisplayName,
			"description": entry.Description, "path": entry.Path,
			"source_kind": entry.SourceKind, "aliases": entry.Aliases,
			"enabled": entry.Enabled,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": skills, "count": len(skills)})
}

func (s *Server) handleSkillStatus(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"current": "", "discovered": 0})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"current":    s.Runtime.SkillService().CurrentID(),
		"discovered": len(s.Runtime.SkillService().Registry.List()),
		"errors":     s.Runtime.SkillService().Registry.DiscoveryErrors(),
	})
}

func (s *Server) handleSkillGet(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "skills unavailable")
		return
	}
	entry := s.Runtime.SkillService().Registry.Get(r.PathValue("skillID"))
	if entry == nil {
		writeError(w, http.StatusNotFound, "not_found", "skill not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": entry.QualifiedID(), "namespace": entry.Namespace,
		"workflow_id": entry.WorkflowID, "display_name": entry.DisplayName,
		"description": entry.Description, "path": entry.Path,
		"source_kind": entry.SourceKind, "aliases": entry.Aliases,
		"enabled": entry.Enabled, "body": entry.Body,
	})
}

func (s *Server) handleSkillUse(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "skills unavailable")
		return
	}
	entry := s.Runtime.SkillService().Use(r.PathValue("skillID"))
	if entry == nil {
		writeError(w, http.StatusNotFound, "not_found", "skill not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "current": entry.QualifiedID(), "display_name": entry.DisplayName,
	})
}

func (s *Server) handleSkillReset(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() != nil {
		s.Runtime.SkillService().Reset()
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "current": ""})
}

func (s *Server) handleSkillToggle(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "skills unavailable")
		return
	}
	enabled := strings.HasSuffix(r.URL.Path, "/enable")
	skillID := r.PathValue("skillID")
	s.Runtime.SkillService().SetEnabled(skillID, enabled)
	status := "disabled"
	if enabled {
		status = "enabled"
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "skill_id": skillID, "enabled": enabled})
}

func (s *Server) handleSkillRefresh(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() != nil {
		s.Runtime.SkillService().Registry.Discover()
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleSkillValidate(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "skills unavailable")
		return
	}
	valid, problems := s.Runtime.SkillService().Registry.Validate(r.PathValue("skillID"))
	status := http.StatusOK
	if !valid {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]any{"valid": valid, "errors": problems})
}

func (s *Server) handleSkillRecommend(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"recommendations": []any{}})
		return
	}
	query := r.URL.Query().Get("query")
	writeJSON(w, http.StatusOK, map[string]any{
		"recommendations": s.Runtime.SkillService().Recommend(query, 5),
	})
}

func (s *Server) handleSkillContext(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"context": ""})
		return
	}
	query := r.URL.Query().Get("query")
	recommendations := []map[string]any{}
	if query != "" {
		for _, item := range s.Runtime.SkillService().Recommend(query, 5) {
			recommendations = append(recommendations, map[string]any{
				"skill_id": item["id"], "score": item["score"], "reason": "keyword match",
			})
		}
	}
	context := s.Runtime.SkillService().Context(r.URL.Query().Get("id"))
	if context == "" && query != "" && len(recommendations) > 0 {
		context = s.Runtime.SkillService().Context(recommendations[0]["skill_id"].(string))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"context": context, "recommendations": recommendations,
	})
}

func (s *Server) handleSkillUseBody(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "skills unavailable")
		return
	}
	var request struct {
		SkillID string `json:"skill_id"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	entry := s.Runtime.SkillService().Use(request.SkillID)
	if entry == nil {
		writeError(w, http.StatusNotFound, "not_found", "skill not found: "+request.SkillID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": entry.QualifiedID(), "display_name": entry.DisplayName,
		"description": entry.Description,
	})
}

func (s *Server) handleSkillValidateBody(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "skills unavailable")
		return
	}
	skillID := r.URL.Query().Get("skill_id")
	valid, problems := s.Runtime.SkillService().Registry.Validate(skillID)
	if skillID == "" {
		problems = []string{}
		for _, entry := range s.Runtime.SkillService().Registry.List() {
			ok, entryProblems := s.Runtime.SkillService().Registry.Validate(entry.QualifiedID())
			if !ok {
				problems = append(problems, entryProblems...)
			}
		}
		valid = len(problems) == 0
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": valid, "errors": problems})
}

func (s *Server) handleSkillBulkToggle(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeError(w, http.StatusNotFound, "not_found", "skills unavailable")
		return
	}
	var request struct {
		Enabled map[string]bool `json:"enabled"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	for id, enabled := range request.Enabled {
		s.Runtime.SkillService().SetEnabled(id, enabled)
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "count": len(request.Enabled)})
}

func (s *Server) handleSkillRecommendBody(w http.ResponseWriter, r *http.Request) {
	if s.Runtime.SkillService() == nil {
		writeJSON(w, http.StatusOK, map[string]any{"recommendations": []any{}})
		return
	}
	var request struct {
		Text string `json:"text"`
	}
	_ = decodeBody(r, &request)
	writeJSON(w, http.StatusOK, map[string]any{
		"recommendations": s.Runtime.SkillService().Recommend(request.Text, 5),
	})
}
