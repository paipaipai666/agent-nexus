package server

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

func (s *Server) handleDiscoverModels(w http.ResponseWriter, r *http.Request) {
	var request struct {
		BaseURL  string `json:"base_url"`
		APIKey   string `json:"api_key"`
		Provider string `json:"provider"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	baseURL := strings.TrimRight(strings.TrimSpace(request.BaseURL), "/")
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		writeError(w, http.StatusBadRequest, "bad_request", "base_url must start with http(s)://")
		return
	}
	apiKey := request.APIKey
	if apiKey == "" && request.Provider != "" {
		for _, provider := range s.Runtime.Settings().LLMProviders {
			if provider.Name == request.Provider {
				apiKey = provider.APIKey
				break
			}
		}
	}
	client := &http.Client{Timeout: 20 * time.Second}
	httpRequest, err := http.NewRequest(http.MethodGet, baseURL+"/models", nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	if apiKey != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+apiKey)
	} else {
		httpRequest.Header.Set("Authorization", "Bearer not-needed")
	}
	response, err := client.Do(httpRequest)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", "拉取模型列表失败: "+err.Error())
		return
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode >= 300 {
		writeError(w, http.StatusBadGateway, "upstream_error", "拉取模型列表失败: HTTP "+response.Status)
		return
	}
	var document struct {
		Data []struct {
			ID            string `json:"id"`
			ContextLength *int   `json:"context_length"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", "拉取模型列表失败: invalid response")
		return
	}
	models := []map[string]any{}
	for _, model := range document.Data {
		models = append(models, map[string]any{"id": model.ID, "context_length": model.ContextLength})
	}
	sort.Slice(models, func(i, j int) bool {
		return models[i]["id"].(string) < models[j]["id"].(string)
	})
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}
