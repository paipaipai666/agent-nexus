package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func useHome(t *testing.T) string {
	t.Helper()
	for _, entry := range os.Environ() {
		name, _, found := strings.Cut(entry, "=")
		if found && strings.HasPrefix(name, "AGENTNEXUS_") {
			t.Setenv(name, "")
		}
	}
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	return home
}

func TestDefaultSettingsValues(t *testing.T) {
	cfg := Default()
	cases := []struct {
		name string
		got  any
		want any
	}{
		{"llm_model_id", cfg.LLMModelID, ""},
		{"llm_base_url", cfg.LLMBaseURL, ""},
		{"llm_timeout", cfg.LLMTimeout, 60},
		{"max_agent_steps", cfg.MaxAgentSteps, 50},
		{"enable_query_rewrite", cfg.EnableQueryRewrite, true},
		{"enable_multi_query", cfg.EnableMultiQuery, true},
		{"enable_hyde", cfg.EnableHyDE, false},
		{"hyde_question_only", cfg.HyDEQuestionOnly, true},
		{"enable_context_expansion", cfg.EnableContextExpansion, true},
		{"rag_multi_query_count", cfg.RAGMultiQueryCount, 3},
		{"rag_context_window", cfg.RAGContextWindow, 1},
		{"rag_context_max_chunks", cfg.RAGContextMaxChunks, 6},
		{"embedding_model", cfg.EmbeddingModel, "BAAI/bge-small-zh-v1.5"},
		{"reranker_model", cfg.RerankerModel, "BAAI/bge-reranker-v2-m3"},
		{"rag_default_namespace", cfg.RAGDefaultNamespace, "default"},
		{"rag_collection_prefix", cfg.RAGCollectionPrefix, "kb_"},
		{"default_skill", cfg.DefaultSkill, ""},
		{"skill_auto_route", cfg.SkillAutoRoute, true},
		{"skill_auto_route_llm_fallback", cfg.SkillAutoRouteLLMFallback, true},
		{"skill_auto_route_min_score", cfg.SkillAutoRouteMinScore, 2.0},
		{"skill_auto_route_margin", cfg.SkillAutoRouteMargin, 0.75},
		{"skill_context_token_ratio", cfg.SkillContextTokenRatio, 0.02},
		{"skill_context_max_tokens", cfg.SkillContextMaxTokens, 4000},
		{"memory_llm_gate", cfg.MemoryLLMGate, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if !reflect.DeepEqual(testCase.got, testCase.want) {
				t.Fatalf("%s = %#v, want %#v", testCase.name, testCase.got, testCase.want)
			}
		})
	}
}

func TestLoadReturnsDefaults(t *testing.T) {
	home := useHome(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.LLMModelID != "" || cfg.LLMBaseURL != "" || cfg.LLMTimeout != 60 {
		t.Fatalf("unexpected llm defaults: %q %q %d", cfg.LLMModelID, cfg.LLMBaseURL, cfg.LLMTimeout)
	}
	if !strings.HasPrefix(cfg.RAGCatalogDBPath, home) {
		t.Fatalf("rag catalog path %q not under %q", cfg.RAGCatalogDBPath, home)
	}
	if cfg.RAGDefaultNamespace != "default" || cfg.RAGCollectionPrefix != "kb_" {
		t.Fatalf("unexpected rag namespace defaults: %q %q", cfg.RAGDefaultNamespace, cfg.RAGCollectionPrefix)
	}
}

func TestLoadAppliesEnvOverride(t *testing.T) {
	useHome(t)
	t.Setenv("AGENTNEXUS_LLM_MODEL_ID", "gpt-4o")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.LLMModelID != "gpt-4o" {
		t.Fatalf("llm_model_id = %q", cfg.LLMModelID)
	}
}

func TestFinalizeTrimsBaseURLTrailingSlash(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"with slash", "https://api.example.com/", "https://api.example.com"},
		{"without slash", "https://api.example.com", "https://api.example.com"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			cfg, err := FromMap(map[string]any{"llm_base_url": testCase.input}, t.TempDir())
			if err != nil {
				t.Fatalf("from map: %v", err)
			}
			if err := cfg.Finalize(t.TempDir()); err != nil {
				t.Fatalf("finalize: %v", err)
			}
			if cfg.LLMBaseURL != testCase.want {
				t.Fatalf("base url = %q, want %q", cfg.LLMBaseURL, testCase.want)
			}
		})
	}
}

func TestHomeAndConfigDirUseOverride(t *testing.T) {
	home := useHome(t)
	got, err := HomeDir()
	if err != nil {
		t.Fatalf("home dir: %v", err)
	}
	if got != home {
		t.Fatalf("home dir = %q, want %q", got, home)
	}
	dir, err := ConfigDir()
	if err != nil {
		t.Fatalf("config dir: %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("config dir not created: %v", err)
	}
	path, err := ConfigPath()
	if err != nil {
		t.Fatalf("config path: %v", err)
	}
	if path != filepath.Join(home, "config.yaml") {
		t.Fatalf("config path = %q", path)
	}
}

func TestDefaultPathsUseHome(t *testing.T) {
	home := useHome(t)
	dir, err := HomeDir()
	if err != nil {
		t.Fatalf("home dir: %v", err)
	}
	paths := DefaultPaths(dir)
	want := map[string]string{
		"memory_db_path":      filepath.Join(home, "memory.db"),
		"traces_dir":          filepath.Join(home, "traces"),
		"chroma_persist_dir":  filepath.Join(home, "chroma"),
		"rag_catalog_db_path": filepath.Join(home, "rag_catalog.db"),
	}
	for key, expected := range want {
		if paths[key] != expected {
			t.Fatalf("%s = %q, want %q", key, paths[key], expected)
		}
	}
}

func TestShellExecutionBackend(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    string
		wantErr string
	}{
		{"native", "native", "native", ""},
		{"normalized", "local-unsafe", "local_unsafe", ""},
		{"invalid", "unknown", "", "Unsupported shell execution backend"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			cfg, err := FromMap(map[string]any{"shell_execution_backend": testCase.input}, t.TempDir())
			if err != nil {
				t.Fatalf("from map: %v", err)
			}
			err = cfg.Finalize(t.TempDir())
			if testCase.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
					t.Fatalf("error = %v, want %q", err, testCase.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("finalize: %v", err)
			}
			if cfg.ShellExecutionBackend != testCase.want {
				t.Fatalf("backend = %q, want %q", cfg.ShellExecutionBackend, testCase.want)
			}
		})
	}
	cfg := Default()
	if cfg.ShellExecutionMemoryMB != 256 {
		t.Fatalf("memory mb = %d", cfg.ShellExecutionMemoryMB)
	}
	if cfg.ShellExecutionDockerImage != "python:3.11-slim" {
		t.Fatalf("docker image = %q", cfg.ShellExecutionDockerImage)
	}
}

func TestMCPServerConfigDefaults(t *testing.T) {
	home := t.TempDir()
	cfg, err := FromMap(map[string]any{
		"mcp_enabled": true,
		"mcp_servers": []any{map[string]any{
			"name":      "demo",
			"transport": "stdio",
			"command":   "python",
			"args":      []any{"server.py"},
		}},
	}, home)
	if err != nil {
		t.Fatalf("from map: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if !cfg.MCPEnabled || len(cfg.MCPServers) != 1 {
		t.Fatalf("unexpected mcp config: %v %d", cfg.MCPEnabled, len(cfg.MCPServers))
	}
	server := cfg.MCPServers[0]
	if server.Name != "demo" || server.Transport != "stdio" || server.Command == nil || *server.Command != "python" {
		t.Fatalf("unexpected server: %+v", server)
	}
	if !reflect.DeepEqual(server.Args, []string{"server.py"}) {
		t.Fatalf("args = %#v", server.Args)
	}
	checks := []struct {
		name string
		got  any
		want any
	}{
		{"import_tools", server.ImportTools, true},
		{"import_resources", server.ImportResources, true},
		{"import_prompts", server.ImportPrompts, true},
		{"auto_context", server.AutoContext, true},
		{"auto_context_max_items", server.AutoContextMaxItems, 20},
		{"auto_context_max_chars", server.AutoContextMaxChars, 4000},
		{"health_check_interval_sec", server.HealthCheckIntervalSec, 30},
		{"reconnect_initial_delay_sec", server.ReconnectInitialDelaySec, 1},
		{"reconnect_max_delay_sec", server.ReconnectMaxDelaySec, 60},
		{"reconnect_max_attempts", server.ReconnectMaxAttempts, 0},
		{"max_concurrency_per_server", server.MaxConcurrencyPerServer, 4},
	}
	for _, check := range checks {
		if !reflect.DeepEqual(check.got, check.want) {
			t.Fatalf("%s = %#v, want %#v", check.name, check.got, check.want)
		}
	}
}

func TestMCPServerConfigStreamableHTTP(t *testing.T) {
	home := t.TempDir()
	cfg, err := FromMap(map[string]any{
		"mcp_enabled": true,
		"mcp_servers": []any{map[string]any{
			"name":      "remote",
			"transport": "streamable-http",
			"url":       "https://example.com/mcp/",
			"headers":   map[string]any{"Authorization": "Bearer token"},
		}},
	}, home)
	if err != nil {
		t.Fatalf("from map: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	server := cfg.MCPServers[0]
	if server.Transport != "streamable_http" {
		t.Fatalf("transport = %q", server.Transport)
	}
	if server.URL == nil || *server.URL != "https://example.com/mcp" {
		t.Fatalf("url = %v", server.URL)
	}
	if !reflect.DeepEqual(server.Headers, map[string]string{"Authorization": "Bearer token"}) {
		t.Fatalf("headers = %#v", server.Headers)
	}
}

func TestMCPValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		server  map[string]any
		wantErr string
	}{
		{
			name:    "stdio requires command",
			server:  map[string]any{"name": "demo", "transport": "stdio"},
			wantErr: "command",
		},
		{
			name:    "http requires url",
			server:  map[string]any{"name": "demo", "transport": "streamable_http"},
			wantErr: "url",
		},
		{
			name:    "sse unsupported",
			server:  map[string]any{"name": "old", "transport": "sse", "url": "https://x/mcp"},
			wantErr: "transport",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			home := t.TempDir()
			cfg, err := FromMap(map[string]any{
				"mcp_enabled": true,
				"mcp_servers": []any{testCase.server},
			}, home)
			if err != nil {
				t.Fatalf("from map: %v", err)
			}
			err = cfg.Finalize(home)
			if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, testCase.wantErr)
			}
		})
	}
}

func TestPersonaConfigDefaults(t *testing.T) {
	home := t.TempDir()
	cfg, err := FromMap(map[string]any{
		"persona": map[string]any{
			"agent_name": "Hermes",
			"identity":   "操作员",
			"tone":       "直接",
			"projects": []any{
				map[string]any{"name": "P1", "focus": "开发"},
				map[string]any{"name": "P2"},
			},
		},
	}, home)
	if err != nil {
		t.Fatalf("from map: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if cfg.Persona.AgentName != "Hermes" || cfg.Persona.Identity != "操作员" || cfg.Persona.Tone != "直接" {
		t.Fatalf("unexpected persona: %+v", cfg.Persona)
	}
	if len(cfg.Persona.Projects) != 2 {
		t.Fatalf("projects = %d", len(cfg.Persona.Projects))
	}
	if cfg.Persona.Projects[0].Focus != "开发" {
		t.Fatalf("first focus = %q", cfg.Persona.Projects[0].Focus)
	}
	if cfg.Persona.Projects[1].Focus != "进行中" {
		t.Fatalf("default focus = %q", cfg.Persona.Projects[1].Focus)
	}
}

func TestPersonaConfigEmpty(t *testing.T) {
	cfg := Default()
	if cfg.Persona.AgentName != "" || cfg.Persona.Identity != "" || cfg.Persona.Tone != "" {
		t.Fatalf("persona not empty: %+v", cfg.Persona)
	}
	if len(cfg.Persona.Projects) != 0 {
		t.Fatalf("projects = %#v", cfg.Persona.Projects)
	}
}
