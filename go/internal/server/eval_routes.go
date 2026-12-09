package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (s *Server) handleEvalDatasets(w http.ResponseWriter, r *http.Request) {
	datasets := []map[string]any{}
	directories := []string{filepath.Join(s.Runtime.Settings().TracesDir, "..", "tests", "evals"), "tests/evals"}
	for _, directory := range directories {
		entries, err := os.ReadDir(directory)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
				continue
			}
			path := filepath.Join(directory, entry.Name())
			raw, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			samples := 0
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.TrimSpace(line) != "" {
					samples++
				}
			}
			datasets = append(datasets, map[string]any{
				"name":     strings.TrimSuffix(entry.Name(), ".jsonl"),
				"filename": entry.Name(), "samples": samples,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"datasets": datasets})
}

func (s *Server) handleEvalReports(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"reports": s.Runtime.EvalService().ListReports()})
}

func (s *Server) handleEvalCompare(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Baseline  string `json:"baseline"`
		Candidate string `json:"candidate"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	result, err := s.Runtime.EvalService().CompareReports(request.Baseline, request.Candidate)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleEvalTasks(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	writeJSON(w, http.StatusOK, map[string]any{
		"tasks": s.Runtime.EvalService().ListTasks(query.Get("category"), query.Get("difficulty"), query.Get("eval_type")),
	})
}

func (s *Server) handleEvalTask(w http.ResponseWriter, r *http.Request) {
	task := s.Runtime.EvalService().GetTask(r.PathValue("taskID"))
	if task == nil {
		writeError(w, http.StatusNotFound, "not_found", "Task not found: "+r.PathValue("taskID"))
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleEvalValidate(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Runtime.EvalService().ValidateDataset())
}

func (s *Server) handleEvalRunTask(w http.ResponseWriter, r *http.Request) {
	var request struct {
		NTrials int `json:"n_trials"`
	}
	_ = decodeBody(r, &request)
	if request.NTrials <= 0 {
		request.NTrials = 1
	}
	result, err := s.Runtime.EvalService().RunTask(r.Context(), r.PathValue("taskID"), request.NTrials)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleEvalSuites(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"suites": s.Runtime.EvalService().ListSuites()})
}

func (s *Server) handleEvalSuite(w http.ResponseWriter, r *http.Request) {
	suite := s.Runtime.EvalService().GetSuite(r.PathValue("suiteName"))
	if suite == nil {
		writeError(w, http.StatusNotFound, "not_found", "Suite not found: "+r.PathValue("suiteName"))
		return
	}
	writeJSON(w, http.StatusOK, suite)
}

func (s *Server) handleEvalRunSuite(w http.ResponseWriter, r *http.Request) {
	var request struct {
		NTrials     int `json:"n_trials"`
		Concurrency int `json:"concurrency"`
	}
	_ = decodeBody(r, &request)
	if request.NTrials <= 0 {
		request.NTrials = 1
	}
	if request.Concurrency <= 0 {
		request.Concurrency = 4
	}
	result, err := s.Runtime.EvalService().RunSuite(r.Context(), r.PathValue("suiteName"), request.NTrials, request.Concurrency)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleEvalBaseline(w http.ResponseWriter, r *http.Request) {
	suiteName := r.PathValue("suiteName")
	if r.Method == http.MethodGet {
		baseline := s.Runtime.EvalService().LoadBaseline(suiteName)
		if baseline == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"suite_name": suiteName, "exists": false, "message": "No baseline saved yet",
			})
			return
		}
		baseline["exists"] = true
		writeJSON(w, http.StatusOK, baseline)
		return
	}
	result, err := s.Runtime.EvalService().RunSuite(r.Context(), suiteName, 1, 4)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	path, err := s.Runtime.EvalService().SaveBaseline(suiteName, *result)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "saved", "path": path})
}

func (s *Server) handleEvalCompareBaseline(w http.ResponseWriter, r *http.Request) {
	suiteName := r.PathValue("suiteName")
	result, err := s.Runtime.EvalService().RunSuite(r.Context(), suiteName, 1, 4)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.Runtime.EvalService().CompareWithBaseline(suiteName, *result))
}

func (s *Server) handleEvalStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Runtime.EvalService().Stats())
}
