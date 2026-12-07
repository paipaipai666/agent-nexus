package security

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/mcp"
	"agentnexus/internal/tools"
)

func validMCPServerBase() config.MCPServerConfig {
	server := config.DefaultMCPServer()
	server.MaxConcurrencyPerServer = 4
	server.TimeoutSec = 60
	return server
}

func TestMCPTransportAndRiskValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*config.MCPServerConfig)
		want   string
	}{
		{
			name: "stdio requires command",
			mutate: func(server *config.MCPServerConfig) {
				server.Transport = "stdio"
				server.Command = nil
			},
			want: "必须提供 command",
		},
		{
			name: "http requires url",
			mutate: func(server *config.MCPServerConfig) {
				server.Transport = "streamable_http"
				server.URL = nil
			},
			want: "必须提供 url",
		},
		{
			name: "unsupported transport",
			mutate: func(server *config.MCPServerConfig) {
				server.Transport = "tcp"
			},
			want: "不支持的 MCP transport",
		},
		{
			name: "url requires scheme",
			mutate: func(server *config.MCPServerConfig) {
				server.Transport = "streamable_http"
				server.URL = new("localhost:8080/mcp")
			},
			want: "MCP URL 必须",
		},
		{
			name: "unknown risk level",
			mutate: func(server *config.MCPServerConfig) {
				server.RiskLevel = "critical"
			},
			want: "不支持的风险等级",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := validMCPServerBase()
			testCase.mutate(&server)
			cfg := config.Default()
			cfg.MCPServers = []config.MCPServerConfig{server}
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("expected error containing %q, got %v", testCase.want, err)
			}
		})
	}

	validCases := []struct {
		name   string
		mutate func(*config.MCPServerConfig)
	}{
		{
			name: "valid stdio",
			mutate: func(server *config.MCPServerConfig) {
				server.Transport = "stdio"
				server.Command = new("python")
			},
		},
		{
			name: "valid http url",
			mutate: func(server *config.MCPServerConfig) {
				server.Transport = "streamable_http"
				server.URL = new("http://localhost:8080/mcp")
			},
		},
		{
			name: "valid https url",
			mutate: func(server *config.MCPServerConfig) {
				server.Transport = "streamable_http"
				server.URL = new("https://mcp.example.com")
			},
		},
	}
	for _, testCase := range validCases {
		t.Run(testCase.name, func(t *testing.T) {
			server := validMCPServerBase()
			testCase.mutate(&server)
			cfg := config.Default()
			cfg.MCPServers = []config.MCPServerConfig{server}
			if err := cfg.Validate(); err != nil {
				t.Fatalf("valid MCP config rejected: %v", err)
			}
		})
	}
}

func fakeMCPServerConfig(t *testing.T, name string, mutate func(*config.MCPServerConfig)) config.MCPServerConfig {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("test executable: %v", err)
	}
	server := config.DefaultMCPServer()
	server.Name = name
	server.Enabled = true
	server.Transport = "stdio"
	server.Command = &executable
	server.Env = map[string]string{"AGENTNEXUS_FAKE_MCP": "1"}
	server.TimeoutSec = 10
	server.RiskLevel = "medium"
	server.ImportTools = true
	if mutate != nil {
		mutate(&server)
	}
	return server
}

func newFakeMCPManager(t *testing.T, servers ...config.MCPServerConfig) *mcp.Manager {
	t.Helper()
	cfg := config.Default()
	cfg.MCPEnabled = true
	cfg.MCPServers = servers
	manager := mcp.NewManager(&cfg)
	manager.Start()
	t.Cleanup(manager.Close)
	return manager
}

func mcpToolNames(manager *mcp.Manager, serverName string) map[string]bool {
	names := map[string]bool{}
	for _, item := range manager.ListTools(serverName) {
		name, _ := item["tool"].(string)
		names[name] = true
	}
	return names
}

func TestMCPIncludeExcludeToolFiltering(t *testing.T) {
	t.Run("exclude removes tool", func(t *testing.T) {
		server := fakeMCPServerConfig(t, "api", func(server *config.MCPServerConfig) {
			server.ExcludeTools = []string{"dangerous_tool"}
		})
		manager := newFakeMCPManager(t, server)
		names := mcpToolNames(manager, "api")
		if names["mcp_api__dangerous_tool"] {
			t.Fatalf("excluded tool imported: %+v", names)
		}
		if !names["mcp_api__safe_tool"] {
			t.Fatalf("safe tool missing: %+v", names)
		}
	})

	t.Run("include restricts to allowlist", func(t *testing.T) {
		server := fakeMCPServerConfig(t, "api", func(server *config.MCPServerConfig) {
			server.IncludeTools = []string{"only_this"}
		})
		manager := newFakeMCPManager(t, server)
		names := mcpToolNames(manager, "api")
		if len(names) != 1 || !names["mcp_api__only_this"] {
			t.Fatalf("include allowlist not enforced: %+v", names)
		}
	})

	t.Run("empty include allows all", func(t *testing.T) {
		server := fakeMCPServerConfig(t, "api", nil)
		manager := newFakeMCPManager(t, server)
		names := mcpToolNames(manager, "api")
		if len(names) < 5 || !names["mcp_api__other"] {
			t.Fatalf("empty include list filtered tools: %+v", names)
		}
	})
}

func TestMCPToolAndServerNamesAreSanitized(t *testing.T) {
	server := fakeMCPServerConfig(t, "api;rm -rf /", nil)
	manager := newFakeMCPManager(t, server)

	names := mcpToolNames(manager, "api;rm -rf /")
	if len(names) == 0 {
		t.Fatal("no tools imported from fake server")
	}
	for name := range names {
		for _, forbidden := range []string{";", "|", "`", "$", "/", " "} {
			if strings.Contains(name, forbidden) {
				t.Fatalf("tool name %q contains shell/path character %q", name, forbidden)
			}
		}
	}
	if !names["mcp_api_rm_rf__search"] {
		t.Fatalf("sanitized search name missing: %+v", names)
	}
	if !names["mcp_api_rm_rf__foo_rm_rf"] {
		t.Fatalf("injected remote tool name not sanitized: %+v", names)
	}
}

func TestDisabledMCPServerIsNotConnected(t *testing.T) {
	enabled := fakeMCPServerConfig(t, "api", nil)
	disabled := fakeMCPServerConfig(t, "hidden", func(server *config.MCPServerConfig) {
		server.Enabled = false
	})
	manager := newFakeMCPManager(t, enabled, disabled)

	status := manager.Status()
	if count, _ := status["server_count"].(int); count != 1 {
		t.Fatalf("disabled server counted as active: %+v", status)
	}
	names := mcpToolNames(manager, "")
	for name := range names {
		if strings.HasPrefix(name, "mcp_hidden__") {
			t.Fatalf("disabled server tools imported: %+v", names)
		}
	}
}

func TestMCPEnvDoesNotLeakIntoDescriptors(t *testing.T) {
	server := fakeMCPServerConfig(t, "api", func(server *config.MCPServerConfig) {
		server.Env = map[string]string{"AGENTNEXUS_FAKE_MCP": "1", "API_KEY": "sk-super-secret"}
	})
	manager := newFakeMCPManager(t, server)

	raw, err := json.Marshal(manager.ListTools("api"))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "sk-super-secret") || strings.Contains(string(raw), "API_KEY") {
		t.Fatalf("env leaked into tool descriptors: %s", raw)
	}
}

func TestMCPMetadataPropagatesToRegistry(t *testing.T) {
	server := fakeMCPServerConfig(t, "api", func(server *config.MCPServerConfig) {
		server.AllowedAgents = []string{"react_agent"}
		server.RiskLevel = "high"
		server.RequireHITL = true
		server.TimeoutSec = 7
		server.RateLimitPerMin = 3
	})
	manager := newFakeMCPManager(t, server)

	registry := tools.NewRegistry()
	manager.RegisterTools(registry)
	meta, ok := registry.GetMeta("mcp_api__search")
	if !ok {
		t.Fatalf("MCP tool not registered: %+v", registry.List())
	}
	if meta.RiskLevel != tools.RiskHigh || !meta.RequireHITL {
		t.Fatalf("risk/HITL not propagated: %+v", meta)
	}
	if meta.TimeoutSec != 7 || meta.RateLimitPerMin != 3 {
		t.Fatalf("timeout/rate not propagated: %+v", meta)
	}
	if len(meta.AllowedAgents) != 1 || meta.AllowedAgents[0] != "react_agent" {
		t.Fatalf("allowed agents not propagated: %+v", meta.AllowedAgents)
	}
	if meta.SourceType != "mcp" || meta.SourceID != "api" {
		t.Fatalf("source metadata not propagated: %+v", meta)
	}
}
