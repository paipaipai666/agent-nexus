package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"agentnexus/internal/agent"
	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func (s *Server) handleConnectProvider(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Name    string `json:"name"`
		BaseURL string `json:"base_url"`
		APIKey  string `json:"api_key"`
		ModelID string `json:"model_id"`
	}
	if err := decodeBody(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "请填写服务地址和模型 ID")
		return
	}
	baseURL := strings.TrimRight(strings.TrimSpace(request.BaseURL), "/")
	endpoint, err := url.ParseRequestURI(baseURL)
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
		endpoint.User != nil || endpoint.ForceQuery || endpoint.RawQuery != "" || endpoint.Fragment != "" || strings.Contains(baseURL, "#") {
		writeError(w, http.StatusBadRequest, "invalid_provider_url", "请输入有效的 HTTP 或 HTTPS 服务地址，例如本地模型服务的 /v1 地址")
		return
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		name = endpoint.Host
	}
	modelID := strings.TrimSpace(request.ModelID)
	apiKey := strings.TrimSpace(request.APIKey)
	if strings.ContainsAny(name, "/\r\n") || modelID == "" || strings.ContainsAny(modelID, "\r\n") || apiKey == "****" {
		writeError(w, http.StatusBadRequest, "invalid_provider_configuration", "请确认提供商名称、模型 ID 和完整密钥")
		return
	}
	status, err := agent.ProbeProvider(r.Context(), baseURL, modelID, apiKey)
	if err != nil {
		writeProviderProbeError(w, status, err)
		return
	}

	s.configWriteMu.Lock()
	defer s.configWriteMu.Unlock()
	if r.Context().Err() != nil {
		return
	}
	path, err := config.ConfigPath()
	if err != nil {
		writeReloadError(w, errConfigWrite)
		return
	}
	data, err := config.LoadYAML(path)
	if err != nil {
		writeReloadError(w, errConfigWrite)
		return
	}
	current, err := config.FromMap(data, filepath.Dir(path))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_config", "现有配置无法读取，请在设置中检查后重试")
		return
	}
	providers := current.LLMProviders
	index := slices.IndexFunc(providers, func(provider config.LLMProvider) bool { return provider.Name == name })
	if index < 0 {
		providers = append(providers, config.LLMProvider{Name: name, BaseURL: baseURL, APIKey: apiKey, Timeout: 60, Models: []config.ModelEntry{{ModelID: modelID}}})
	} else {
		provider := &providers[index]
		if strings.TrimRight(strings.TrimSpace(provider.BaseURL), "/") != baseURL {
			writeError(w, http.StatusConflict, "provider_name_exists", "已有同名提供商使用其他地址，请填写一个不同的名称")
			return
		}
		provider.APIKey = apiKey
		if !slices.ContainsFunc(provider.Models, func(model config.ModelEntry) bool { return model.ModelID == modelID }) {
			provider.Models = append(provider.Models, config.ModelEntry{ModelID: modelID})
		}
	}
	active := name + "/" + modelID
	data["llm_providers"] = providers
	data["active_provider"] = name
	data["active_model"] = active
	if err := s.applyConfig(data, path); err != nil {
		if errors.Is(err, errConfigWrite) || errors.Is(err, app.ErrSessionRunning) {
			writeReloadError(w, err)
		} else {
			writeError(w, http.StatusBadRequest, "invalid_config", "当前配置无法使用此模型，请检查设置后重试")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "connected", "active_model": active, "model_id": modelID})
}

func writeProviderProbeError(w http.ResponseWriter, status int, err error) {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		writeError(w, status, "provider_auth", "模型服务拒绝了凭据，请检查 API 密钥和模型权限")
	case status == http.StatusTooManyRequests:
		writeError(w, status, "provider_rate_limit", "模型服务暂时限流，请检查额度后重试")
	case status == http.StatusNotFound || status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		writeError(w, http.StatusBadRequest, "provider_model", "模型服务未接受验证请求，请检查服务地址和模型 ID")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "provider_timeout", "未在限定时间内收到模型回复，请检查网络或本地模型服务")
	default:
		writeError(w, http.StatusBadGateway, "provider_reply_failed", "未收到可用的模型回复，请检查服务地址、连接和模型 ID")
	}
}
