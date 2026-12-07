package integration

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/mcp"
	"agentnexus/internal/tools"
)

// TestIntegrationMCPHelperProcess is the fake MCP stdio server used by the
// tests below. The test binary re-executes itself with AGENTNEXUS_FAKE_MCP=1.
func TestIntegrationMCPHelperProcess(t *testing.T) {
	if os.Getenv("AGENTNEXUS_FAKE_MCP") != "1" {
		t.Skip("helper process only")
	}
	if err := serveFakeMCP(os.Stdin, os.Stdout); err != nil {
		t.Fatalf("fake MCP server: %v", err)
	}
}

type fakeMCPRequest struct {
	ID     *int           `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params"`
}

func serveFakeMCP(reader io.Reader, writer io.Writer) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	encoder := json.NewEncoder(writer)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var request fakeMCPRequest
		if err := json.Unmarshal([]byte(line), &request); err != nil {
			continue
		}
		if request.ID == nil {
			continue
		}
		result, rpcError := fakeMCPResult(request)
		response := map[string]any{"jsonrpc": "2.0", "id": *request.ID}
		if rpcError != "" {
			response["error"] = map[string]any{"code": -32601, "message": rpcError}
		} else {
			response["result"] = result
		}
		if err := encoder.Encode(response); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func fakeMCPResult(request fakeMCPRequest) (any, string) {
	switch request.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}, "resources": map[string]any{}, "prompts": map[string]any{}},
			"serverInfo":      map[string]any{"name": "fake-mcp", "version": "1.0"},
		}, ""
	case "tools/list":
		return map[string]any{"tools": []any{
			map[string]any{
				"name":        "echo",
				"description": "Echo back message.",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"message": map[string]any{"type": "string"}}},
			},
			map[string]any{
				"name":        "add",
				"description": "Add two integers.",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "number"}, "b": map[string]any{"type": "number"}}},
			},
		}}, ""
	case "resources/list":
		return map[string]any{"resources": []any{
			map[string]any{"uri": "docs://intro", "name": "intro", "description": "Intro document."},
		}}, ""
	case "prompts/list":
		return map[string]any{"prompts": []any{
			map[string]any{"name": "summarize", "description": "Summarize a topic."},
		}}, ""
	case "tools/call":
		name, _ := request.Params["name"].(string)
		arguments, _ := request.Params["arguments"].(map[string]any)
		switch name {
		case "echo":
			message, _ := arguments["message"].(string)
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": "echo: " + message}}}, ""
		case "add":
			a, _ := arguments["a"].(float64)
			b, _ := arguments["b"].(float64)
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": strconv.Itoa(int(a + b))}}}, ""
		default:
			return nil, "unknown tool: " + name
		}
	case "resources/read":
		return map[string]any{"contents": []any{map[string]any{
			"uri": "docs://intro", "mimeType": "text/plain", "text": "AgentNexus MCP intro",
		}}}, ""
	case "prompts/get":
		arguments, _ := request.Params["arguments"].(map[string]any)
		topic, _ := arguments["topic"].(string)
		return map[string]any{
			"description": "Summarize a topic.",
			"messages": []any{map[string]any{
				"role": "user", "content": map[string]any{"type": "text", "text": "Summarize " + topic},
			}},
		}, ""
	default:
		return nil, "method not found: " + request.Method
	}
}

func integrationMCPEntry(name string, extra map[string]any) map[string]any {
	entry := map[string]any{
		"name":             name,
		"enabled":          true,
		"transport":        "stdio",
		"command":          os.Args[0],
		"args":             []any{"-test.run=TestIntegrationMCPHelperProcess"},
		"env":              map[string]any{"AGENTNEXUS_FAKE_MCP": "1"},
		"import_tools":     true,
		"import_resources": true,
		"import_prompts":   true,
		"timeout_sec":      30,
	}
	for key, value := range extra {
		entry[key] = value
	}
	return entry
}

func newIntegrationMCPConfig(t *testing.T, entries ...map[string]any) *config.Config {
	t.Helper()
	servers := make([]any, 0, len(entries))
	for _, entry := range entries {
		servers = append(servers, entry)
	}
	cfg, err := config.FromMap(map[string]any{
		"mcp_enabled": true,
		"mcp_servers": servers,
	}, t.TempDir())
	if err != nil {
		t.Fatalf("mcp config: %v", err)
	}
	if err := cfg.Finalize(t.TempDir()); err != nil {
		t.Fatalf("mcp finalize: %v", err)
	}
	return cfg
}

func integrationMCPToolNames(manager *mcp.Manager, serverName string) map[string]bool {
	names := map[string]bool{}
	for _, tool := range manager.ListTools(serverName) {
		names[integrationString(tool["tool"])] = true
	}
	return names
}

func TestIntegrationMCPStdioFakeServer(t *testing.T) {
	manager := mcp.NewManager(newIntegrationMCPConfig(t, integrationMCPEntry("demo", nil)))
	manager.Start()
	t.Cleanup(manager.Close)

	status := manager.Status()
	if status["connected_count"].(int) != 1 || status["failure_count"].(int) != 0 {
		t.Fatalf("status = %v", status)
	}
	servers := status["servers"].([]mcp.ServerState)
	if len(servers) != 1 || !servers[0].Connected {
		t.Fatalf("servers = %+v", servers)
	}
	if servers[0].ResourceCount != 1 || servers[0].PromptCount != 1 {
		t.Fatalf("server snapshot = %+v", servers[0])
	}

	names := integrationMCPToolNames(manager, "demo")
	if !names["mcp_demo__echo"] || !names["mcp_demo__add"] {
		t.Fatalf("tools = %v", names)
	}

	result, err := manager.CallTool("demo", "echo", map[string]any{"message": "hello world"})
	if err != nil {
		t.Fatalf("call echo: %v", err)
	}
	if !strings.Contains(fmt.Sprint(result), "echo: hello world") {
		t.Fatalf("echo result = %v", result)
	}
	result, err = manager.CallTool("demo", "add", map[string]any{"a": 2, "b": 3})
	if err != nil || !strings.Contains(fmt.Sprint(result), "5") {
		t.Fatalf("add result = %v err = %v", result, err)
	}
	if _, err := manager.CallTool("demo", "missing", map[string]any{}); err == nil {
		t.Fatal("expected unknown tool error")
	}

	resource, err := manager.ReadResource("demo", "docs://intro")
	if err != nil {
		t.Fatalf("read resource: %v", err)
	}
	encoded, _ := json.Marshal(resource)
	if !strings.Contains(string(encoded), "AgentNexus MCP intro") {
		t.Fatalf("resource = %s", encoded)
	}

	prompt, err := manager.GetPrompt("demo", "summarize", map[string]any{"topic": "MCP"})
	if err != nil {
		t.Fatalf("get prompt: %v", err)
	}
	encoded, _ = json.Marshal(prompt)
	if !strings.Contains(string(encoded), "Summarize MCP") {
		t.Fatalf("prompt = %s", encoded)
	}
}

func TestIntegrationMCPToolsRegisteredInRegistry(t *testing.T) {
	manager := mcp.NewManager(newIntegrationMCPConfig(t, integrationMCPEntry("demo", nil)))
	manager.Start()
	t.Cleanup(manager.Close)

	registry := tools.NewRegistry()
	manager.RegisterTools(registry)

	meta, ok := registry.GetMeta("mcp_demo__echo")
	if !ok || meta.SourceType != "mcp" {
		t.Fatalf("meta = %+v ok = %v", meta, ok)
	}
	result, err := registry.Invoke("mcp_demo__echo", map[string]any{"message": "hi"}, "react_agent")
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if fmt.Sprint(result) != "echo: hi" {
		t.Fatalf("result = %v", result)
	}
	audit := registry.AuditLog()
	if len(audit) != 1 || audit[0].ToolName != "mcp_demo__echo" {
		t.Fatalf("audit = %+v", audit)
	}

	openAITools := registry.ToOpenAITools("react_agent")
	names := map[string]bool{}
	for _, item := range openAITools {
		function, _ := item["function"].(map[string]any)
		names[fmt.Sprint(function["name"])] = true
	}
	if !names["mcp_demo__echo"] || !names["mcp_demo__add"] {
		t.Fatalf("openai tools = %v", names)
	}
}

func TestIntegrationMCPToolPolicyAndRateLimit(t *testing.T) {
	hitlManager := mcp.NewManager(newIntegrationMCPConfig(t,
		integrationMCPEntry("risky", map[string]any{"require_hitl": true, "risk_level": "high"}),
	))
	hitlManager.Start()
	t.Cleanup(hitlManager.Close)
	hitlRegistry := tools.NewRegistry()
	hitlManager.RegisterTools(hitlRegistry)
	result, err := hitlRegistry.Invoke("mcp_risky__echo", map[string]any{"message": "x"}, "react_agent")
	if err != nil {
		t.Fatalf("hitl invoke: %v", err)
	}
	if !strings.Contains(fmt.Sprint(result), "blocked") {
		t.Fatalf("hitl result = %v", result)
	}

	lockedManager := mcp.NewManager(newIntegrationMCPConfig(t,
		integrationMCPEntry("locked", map[string]any{"allowed_agents": []any{"admin"}}),
	))
	lockedManager.Start()
	t.Cleanup(lockedManager.Close)
	lockedRegistry := tools.NewRegistry()
	lockedManager.RegisterTools(lockedRegistry)
	if _, err := lockedRegistry.Invoke("mcp_locked__echo", map[string]any{"message": "x"}, "react_agent"); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("rbac err = %v", err)
	}

	limitedManager := mcp.NewManager(newIntegrationMCPConfig(t,
		integrationMCPEntry("limited", map[string]any{"rate_limit_per_min": 1}),
	))
	limitedManager.Start()
	t.Cleanup(limitedManager.Close)
	limitedRegistry := tools.NewRegistry()
	limitedManager.RegisterTools(limitedRegistry)
	if _, err := limitedRegistry.Invoke("mcp_limited__echo", map[string]any{"message": "x"}, "react_agent"); err != nil {
		t.Fatalf("first invoke: %v", err)
	}
	if _, err := limitedRegistry.Invoke("mcp_limited__echo", map[string]any{"message": "x"}, "react_agent"); err == nil || !strings.Contains(err.Error(), "Rate limit") {
		t.Fatalf("rate limit err = %v", err)
	}
}

func TestIntegrationMCPIncludeFilter(t *testing.T) {
	manager := mcp.NewManager(newIntegrationMCPConfig(t,
		integrationMCPEntry("demo", map[string]any{"include_tools": []any{"echo"}}),
	))
	manager.Start()
	t.Cleanup(manager.Close)

	names := integrationMCPToolNames(manager, "demo")
	if !names["mcp_demo__echo"] || names["mcp_demo__add"] {
		t.Fatalf("tools = %v", names)
	}
}

func TestIntegrationMCPUnavailableServerReported(t *testing.T) {
	entry := integrationMCPEntry("missing", map[string]any{
		"command": "agentnexus-missing-mcp-command-xyz",
		"env":     map[string]any{},
	})
	manager := mcp.NewManager(newIntegrationMCPConfig(t, entry))
	manager.Start()
	t.Cleanup(manager.Close)

	status := manager.Status()
	if status["failure_count"].(int) != 1 || status["connected_count"].(int) != 0 {
		t.Fatalf("status = %v", status)
	}
	servers := status["servers"].([]mcp.ServerState)
	if len(servers) != 1 || servers[0].LastError == "" {
		t.Fatalf("servers = %+v", servers)
	}
	if _, err := manager.CallTool("missing", "echo", map[string]any{}); err == nil {
		t.Fatal("expected not-connected error")
	}
}
