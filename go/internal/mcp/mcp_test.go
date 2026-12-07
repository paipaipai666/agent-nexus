package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"agentnexus/internal/config"
	"agentnexus/internal/tools"
)

func TestMain(m *testing.M) {
	if os.Getenv("MCP_FAKE_SERVER") == "1" {
		runFakeServer(os.Getenv("MCP_FAKE_MODE"))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type rpcRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      *int           `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

func writeRPC(writer *bufio.Writer, id int, result any, message string) {
	response := map[string]any{"jsonrpc": "2.0", "id": id}
	if message != "" {
		response["error"] = map[string]any{"code": -32603, "message": message}
	} else {
		response["result"] = result
	}
	raw, _ := json.Marshal(response)
	writer.Write(append(raw, '\n'))
	writer.Flush()
}

func runFakeServer(mode string) {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	writer := bufio.NewWriter(os.Stdout)
	defer writer.Flush()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var request rpcRequest
		if json.Unmarshal([]byte(line), &request) != nil || request.ID == nil {
			continue
		}
		if mode == "silent" {
			continue
		}
		if mode == "error" {
			writeRPC(writer, *request.ID, nil, "fake initialize failure")
			continue
		}
		switch request.Method {
		case "initialize":
			writeRPC(writer, *request.ID, map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}, "resources": map[string]any{}, "prompts": map[string]any{}},
				"serverInfo":      map[string]any{"name": "fake", "version": "1.0"},
			}, "")
		case "tools/list":
			writeRPC(writer, *request.ID, map[string]any{"tools": []any{
				map[string]any{
					"name":        "echo",
					"description": "Echo input",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"msg": map[string]any{"type": "string"}}},
				},
				map[string]any{"name": "search", "description": "Search docs"},
				map[string]any{"name": "hidden-tool", "description": "Should be excluded"},
			}}, "")
		case "resources/list":
			writeRPC(writer, *request.ID, map[string]any{"resources": []any{
				map[string]any{"uri": "file:///doc.md", "name": "Doc", "description": "Docs"},
			}}, "")
		case "prompts/list":
			writeRPC(writer, *request.ID, map[string]any{"prompts": []any{
				map[string]any{"name": "review", "description": "Review prompt"},
			}}, "")
		case "tools/call":
			if mode == "tool_error" {
				writeRPC(writer, *request.ID, nil, "tool failed")
				continue
			}
			if mode == "slow_call" {
				continue
			}
			name, _ := request.Params["name"].(string)
			arguments, _ := request.Params["arguments"].(map[string]any)
			text := fmt.Sprintf("called %s", name)
			if message, ok := arguments["msg"].(string); ok {
				text = "echoed: " + message
			}
			writeRPC(writer, *request.ID, map[string]any{"content": []any{
				map[string]any{"type": "text", "text": text},
				map[string]any{"type": "text", "text": "second line"},
			}}, "")
		case "resources/read":
			writeRPC(writer, *request.ID, map[string]any{"contents": []any{
				map[string]any{"uri": "file:///doc.md", "text": "doc body"},
			}}, "")
		case "prompts/get":
			writeRPC(writer, *request.ID, map[string]any{"messages": []any{
				map[string]any{"role": "user", "content": map[string]any{"type": "text", "text": "prompt text"}},
			}}, "")
		default:
			writeRPC(writer, *request.ID, nil, "method not found: "+request.Method)
		}
	}
}

func fakeServerConfig(t *testing.T, mode string) config.MCPServerConfig {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	server := config.DefaultMCPServer()
	server.Name = "fake"
	server.Command = &executable
	server.Env = map[string]string{"MCP_FAKE_SERVER": "1", "MCP_FAKE_MODE": mode}
	server.TimeoutSec = 3
	server.ExcludeTools = []string{"hidden-tool"}
	server.ImportTools = true
	return server
}

func newManagerWith(servers ...config.MCPServerConfig) *Manager {
	cfg := config.Default()
	cfg.MCPEnabled = true
	cfg.MCPServers = servers
	return NewManager(&cfg)
}

func requestHandlerWith(sessionID string, calls *[]string, failed bool) http.HandlerFunc {
	var mu sync.Mutex
	return func(writer http.ResponseWriter, request *http.Request) {
		var rpc rpcRequest
		if err := json.NewDecoder(request.Body).Decode(&rpc); err != nil {
			http.Error(writer, "bad request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		*calls = append(*calls, rpc.Method+"|"+request.Header.Get("Mcp-Session-Id"))
		mu.Unlock()
		if sessionID != "" && rpc.Method == "initialize" {
			writer.Header().Set("Mcp-Session-Id", sessionID)
		}
		writer.Header().Set("Content-Type", "application/json")
		if rpc.ID == nil {
			writer.WriteHeader(http.StatusAccepted)
			return
		}
		response := map[string]any{"jsonrpc": "2.0", "id": *rpc.ID}
		if failed && rpc.Method == "initialize" {
			response["error"] = map[string]any{"code": -32603, "message": "http initialize failed"}
		} else {
			switch rpc.Method {
			case "initialize":
				response["result"] = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}}
			case "tools/list":
				response["result"] = map[string]any{"tools": []any{
					map[string]any{"name": "http_echo", "description": "HTTP echo", "inputSchema": map[string]any{"type": "object"}},
				}}
			case "resources/list":
				response["result"] = map[string]any{"resources": []any{}}
			case "prompts/list":
				response["result"] = map[string]any{"prompts": []any{}}
			case "tools/call":
				response["result"] = map[string]any{"content": []any{map[string]any{"text": "http result"}}}
			default:
				response["error"] = map[string]any{"code": -32601, "message": "unsupported"}
			}
		}
		json.NewEncoder(writer).Encode(response)
	}
}

func TestManagerStdioLifecycleAndStatus(t *testing.T) {
	manager := newManagerWith(fakeServerConfig(t, "normal"))
	manager.Start()
	defer manager.Close()

	status := manager.Status()
	if status["started"] != true || status["server_count"] != 1 || status["connected_count"] != 1 || status["failure_count"] != 0 {
		t.Fatalf("status: %+v", status)
	}
	if status["total_tools"] != 2 || status["total_resources"] != 1 || status["total_prompts"] != 1 {
		t.Fatalf("status totals: %+v", status)
	}
	servers, _ := status["servers"].([]ServerState)
	if len(servers) != 1 {
		t.Fatalf("servers: %+v", status["servers"])
	}
	server := servers[0]
	if server.State != "healthy" || !server.Connected || server.LastError != "" || server.LastPingAt == nil {
		t.Fatalf("server state: %+v", server)
	}
	if strings.Join(server.ToolNames, ",") != "mcp_fake__echo,mcp_fake__search" {
		t.Fatalf("tool names: %v", server.ToolNames)
	}
	if server.ResourceCount != 1 || server.PromptCount != 1 {
		t.Fatalf("capability counts: %+v", server)
	}
	if len(server.ResourceToolNames) != 2 || len(server.PromptToolNames) != 1 {
		t.Fatalf("bridge names: %+v", server)
	}

	list := manager.ListTools("")
	if len(list) != 2 || list[0]["remote_tool"] != "echo" || list[0]["server"] != "fake" {
		t.Fatalf("tools: %+v", list)
	}
	if len(manager.ListTools("other")) != 0 {
		t.Fatalf("server filter failed")
	}
	resources := manager.ListResources("fake")
	if len(resources) != 1 || resources[0]["resource_count"] != 1 {
		t.Fatalf("resources: %+v", resources)
	}
	prompts := manager.ListPrompts("fake")
	if len(prompts) != 1 || prompts[0]["prompt_count"] != 1 {
		t.Fatalf("prompts: %+v", prompts)
	}
	if failures := manager.Failures(); len(failures) != 0 {
		t.Fatalf("failures: %+v", failures)
	}
}

func TestManagerToolAndCapabilityCalls(t *testing.T) {
	manager := newManagerWith(fakeServerConfig(t, "normal"))
	manager.Start()
	defer manager.Close()

	value, err := manager.CallTool("fake", "echo", map[string]any{"msg": "hi"})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if value != "echoed: hi\nsecond line" {
		t.Fatalf("call result %q", value)
	}
	if _, err := manager.CallTool("missing", "echo", nil); err == nil || !strings.Contains(err.Error(), "unknown MCP server") {
		t.Fatalf("unknown server error: %v", err)
	}
	resource, err := manager.ReadResource("fake", "file:///doc.md")
	if err != nil {
		t.Fatalf("read resource: %v", err)
	}
	if mapping, _ := resource.(map[string]any); mapping["contents"] == nil {
		t.Fatalf("resource result: %+v", resource)
	}
	prompt, err := manager.GetPrompt("fake", "review", nil)
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if mapping, _ := prompt.(map[string]any); mapping["messages"] == nil {
		t.Fatalf("prompt result: %+v", prompt)
	}

	registry := tools.NewRegistry()
	manager.RegisterTools(registry)
	if !registry.Has("mcp_fake__echo") {
		t.Fatalf("registered tools: %v", registry.List())
	}
	meta, _ := registry.GetMeta("mcp_fake__echo")
	if meta.SourceType != "mcp" || meta.SourceID != "fake" || !meta.AuditEnabled || meta.RiskLevel != tools.RiskMedium {
		t.Fatalf("tool meta: %+v", meta)
	}
	result, err := registry.Invoke("mcp_fake__echo", map[string]any{"msg": "via registry"}, "react_agent")
	if err != nil || result != "echoed: via registry\nsecond line" {
		t.Fatalf("registry invoke: %v %v", result, err)
	}
}

func TestManagerDisconnectedCalls(t *testing.T) {
	manager := newManagerWith(fakeServerConfig(t, "normal"))
	if _, err := manager.CallTool("fake", "echo", nil); err == nil || !strings.Contains(err.Error(), "is not connected") {
		t.Fatalf("call error: %v", err)
	}
	if _, err := manager.ReadResource("fake", "file:///doc.md"); err == nil || !strings.Contains(err.Error(), "is not connected") {
		t.Fatalf("resource error: %v", err)
	}
	if _, err := manager.GetPrompt("fake", "review", nil); err == nil || !strings.Contains(err.Error(), "is not connected") {
		t.Fatalf("prompt error: %v", err)
	}
	if _, err := manager.CallTool("ghost", "echo", nil); err == nil || !strings.Contains(err.Error(), "unknown MCP server") {
		t.Fatalf("unknown error: %v", err)
	}
	status := manager.Status()
	if status["started"] != false || status["server_count"] != 1 || status["failure_count"] != 1 {
		t.Fatalf("disconnected status: %+v", status)
	}
	failures := manager.Failures()
	if len(failures) != 1 || failures[0]["name"] != "fake" || failures[0]["state"] != "disconnected" {
		t.Fatalf("failures: %+v", failures)
	}
}

func TestManagerEnableDisableAndRetry(t *testing.T) {
	manager := newManagerWith(fakeServerConfig(t, "normal"))
	manager.Start()
	defer manager.Close()

	if err := manager.SetEnabled("fake", false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if len(manager.ListTools("")) != 0 {
		t.Fatalf("disabled tools still listed")
	}
	if status := manager.Status(); status["server_count"] != 0 {
		t.Fatalf("disabled server still counted: %+v", status)
	}
	if err := manager.SetEnabled("fake", true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if status := manager.Status(); status["connected_count"] != 1 {
		t.Fatalf("reconnect failed: %+v", status)
	}
	if err := manager.SetEnabled("ghost", true); err == nil || !strings.Contains(err.Error(), "unknown MCP server") {
		t.Fatalf("unknown enable: %v", err)
	}
	retried := manager.Retry("fake")
	if retried["fake"] == nil {
		t.Fatalf("retry result: %+v", retried)
	}
}

func TestManagerConnectionFailures(t *testing.T) {
	cases := []struct {
		name    string
		server  config.MCPServerConfig
		want    string
		elapsed time.Duration
	}{
		{
			name: "missing_command",
			server: func() config.MCPServerConfig {
				server := config.DefaultMCPServer()
				server.Name = "no-command"
				return server
			}(),
			want: "requires a command",
		},
		{
			name: "missing_url",
			server: func() config.MCPServerConfig {
				server := config.DefaultMCPServer()
				server.Name = "no-url"
				server.Transport = "http"
				return server
			}(),
			want: "requires a url",
		},
		{
			name: "unsupported_transport",
			server: func() config.MCPServerConfig {
				server := config.DefaultMCPServer()
				server.Name = "sse"
				server.Transport = "sse"
				return server
			}(),
			want: "unsupported MCP transport",
		},
		{
			name: "initialize_error",
			server: func() config.MCPServerConfig {
				server := fakeServerConfig(t, "error")
				return server
			}(),
			want: "fake initialize failure",
		},
		{
			name: "initialize_timeout",
			server: func() config.MCPServerConfig {
				server := fakeServerConfig(t, "silent")
				server.TimeoutSec = 1
				return server
			}(),
			want:    "timed out",
			elapsed: 900 * time.Millisecond,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			manager := newManagerWith(testCase.server)
			start := time.Now()
			manager.Start()
			defer manager.Close()
			if testCase.elapsed > 0 && time.Since(start) < testCase.elapsed {
				t.Fatalf("timeout returned too quickly: %v", time.Since(start))
			}
			failures := manager.Failures()
			if len(failures) != 1 || !strings.Contains(fmt.Sprint(failures[0]["last_error"]), testCase.want) {
				t.Fatalf("failures: %+v", failures)
			}
			if retried := manager.Retry(testCase.server.Name); retried[testCase.server.Name] == nil {
				t.Fatalf("retry result: %+v", retried)
			}
		})
	}
}

func TestManagerHTTPTransportAndSession(t *testing.T) {
	var calls []string
	handler := requestHandlerWith("sess-1", &calls, false)
	server := httptest.NewServer(handler)
	defer server.Close()
	url := server.URL
	cfg := config.DefaultMCPServer()
	cfg.Name = "remote"
	cfg.Transport = "http"
	cfg.URL = &url
	cfg.TimeoutSec = 5
	manager := newManagerWith(cfg)
	manager.Start()
	defer manager.Close()

	status := manager.Status()
	if status["connected_count"] != 1 || status["total_tools"] != 1 {
		t.Fatalf("status: %+v", status)
	}
	value, err := manager.CallTool("remote", "http_echo", map[string]any{"x": 1})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if value != "http result" {
		t.Fatalf("http result %q", value)
	}
	for _, call := range calls {
		if call == "tools/call|sess-1" {
			return
		}
	}
	t.Fatalf("session header not propagated: %v", calls)
}

func TestManagerHTTPInitializeFailure(t *testing.T) {
	var calls []string
	server := httptest.NewServer(requestHandlerWith("", &calls, true))
	defer server.Close()
	url := server.URL
	cfg := config.DefaultMCPServer()
	cfg.Name = "remote"
	cfg.Transport = "http"
	cfg.URL = &url
	cfg.TimeoutSec = 5
	manager := newManagerWith(cfg)
	manager.Start()
	defer manager.Close()
	failures := manager.Failures()
	if len(failures) != 1 || !strings.Contains(fmt.Sprint(failures[0]["last_error"]), "http initialize failed") {
		t.Fatalf("failures: %+v", failures)
	}
	if status := manager.Status(); status["connected_count"] != 0 {
		t.Fatalf("status: %+v", status)
	}
}

func TestToolNameHelpers(t *testing.T) {
	prefix := "my_prefix"
	serverWithPrefix := config.DefaultMCPServer()
	serverWithPrefix.Name = "my-server"
	serverWithPrefix.ToolPrefix = &prefix
	if name := localToolName(serverWithPrefix, "search-tool"); name != "mcp_my_prefix__search_tool" {
		t.Fatalf("prefixed name %q", name)
	}
	plain := config.DefaultMCPServer()
	plain.Name = "my-server"
	if name := localToolName(plain, "do-something"); name != "mcp_my_server__do_something" {
		t.Fatalf("server name %q", name)
	}
	emptyPrefix := ""
	fallback := config.DefaultMCPServer()
	fallback.Name = "fallback"
	fallback.ToolPrefix = &emptyPrefix
	if name := localToolName(fallback, "tool"); name != "mcp_fallback__tool" {
		t.Fatalf("empty prefix %q", name)
	}

	sanitizeCases := map[string]string{
		"foo bar!baz@123": "foo_bar_baz_123",
		"__hello__":       "hello",
		"tool_123":        "tool_123",
		"a@@@b":           "a_b",
	}
	for input, want := range sanitizeCases {
		if got := sanitizeName(input); got != want {
			t.Fatalf("sanitize %q = %q want %q", input, got, want)
		}
	}
	t.Run("empty_name_fallback", func(t *testing.T) {
		if got := sanitizeName("  @@@ "); got != "tool" {
			t.Fatalf("empty sanitize = %q", got)
		}
	})
	t.Run("lowercases", func(t *testing.T) {
		if got := sanitizeName("My Tool"); got != "my_tool" {
			t.Fatalf("lowercase sanitize = %q", got)
		}
	})
}

func TestIncludeToolFilters(t *testing.T) {
	localInclude := config.DefaultMCPServer()
	localInclude.Name = "x"
	localInclude.ImportTools = true
	localInclude.IncludeTools = []string{"mcp_x__search"}
	if !includeTool(localInclude, "search") || includeTool(localInclude, "write") {
		t.Fatalf("local include filter failed")
	}
	base := config.DefaultMCPServer()
	base.Name = "x"
	base.ImportTools = true
	if !includeTool(base, "search") {
		t.Fatalf("default should import")
	}
	noImport := base
	noImport.ImportTools = false
	if includeTool(noImport, "search") {
		t.Fatalf("import_tools=false must skip")
	}
	excluded := base
	excluded.ExcludeTools = []string{"search"}
	if includeTool(excluded, "search") {
		t.Fatalf("exclude failed")
	}
	included := base
	included.IncludeTools = []string{"search"}
	if !includeTool(included, "search") || includeTool(included, "write") {
		t.Fatalf("include filter failed")
	}
	both := included
	both.ExcludeTools = []string{"search"}
	if includeTool(both, "search") {
		t.Fatalf("exclude must override include")
	}
	t.Run("local_name_in_include", func(t *testing.T) {
		server := config.DefaultMCPServer()
		server.Name = "x"
		server.ImportTools = true
		server.IncludeTools = []string{"mcp_x__search"}
		if !includeTool(server, "search") || includeTool(server, "write") {
			t.Fatal("local include name not matched")
		}
		server.ExcludeTools = []string{"mcp_x__search"}
		if includeTool(server, "search") {
			t.Fatal("local exclude name not matched")
		}
	})
}

func TestParseCapabilities(t *testing.T) {
	cfg := config.DefaultMCPServer()
	cfg.Name = "api"
	toolsList := map[string]any{"tools": []any{
		map[string]any{"name": "echo", "description": "Echo", "inputSchema": map[string]any{"type": "object"}},
		map[string]any{"name": "no-schema", "description": "No schema"},
		map[string]any{"description": "missing name"},
	}}
	parsed := parseTools(toolsList, cfg)
	if len(parsed) != 2 {
		t.Fatalf("parsed tools: %+v", parsed)
	}
	if parsed[0].Name != "mcp_api__echo" || parsed[0].RemoteName != "echo" {
		t.Fatalf("tool naming: %+v", parsed[0])
	}
	if schema := parsed[1].InputSchema; schema["type"] != "object" {
		t.Fatalf("default schema: %+v", schema)
	}

	resources := parseResources(map[string]any{"resources": []any{
		map[string]any{"uri": "file:///a", "name": "A"},
		map[string]any{"name": "no-uri"},
	}})
	if len(resources) != 1 || resources[0].URI != "file:///a" {
		t.Fatalf("resources: %+v", resources)
	}
	prompts := parsePrompts(map[string]any{"prompts": []any{
		map[string]any{"name": "review", "description": "R"},
		map[string]any{"description": "no name"},
	}})
	if len(prompts) != 1 || prompts[0].Name != "review" {
		t.Fatalf("prompts: %+v", prompts)
	}
}

func TestManagerCallToolErrorAndTimeout(t *testing.T) {
	errorManager := newManagerWith(fakeServerConfig(t, "tool_error"))
	errorManager.Start()
	defer errorManager.Close()
	if _, err := errorManager.CallTool("fake", "echo", map[string]any{}); err == nil || !strings.Contains(err.Error(), "tool failed") {
		t.Fatalf("tool error: %v", err)
	}

	slowServer := fakeServerConfig(t, "slow_call")
	slowServer.TimeoutSec = 1
	slowManager := newManagerWith(slowServer)
	slowManager.Start()
	defer slowManager.Close()
	start := time.Now()
	if _, err := slowManager.CallTool("fake", "echo", map[string]any{}); err == nil || !strings.Contains(err.Error(), "MCP request timed out: tools/call") {
		t.Fatalf("tool timeout error: %v", err)
	}
	if time.Since(start) < 900*time.Millisecond {
		t.Fatalf("tool timeout returned too quickly: %v", time.Since(start))
	}
}

func TestManagerStartIsIdempotent(t *testing.T) {
	manager := newManagerWith(fakeServerConfig(t, "normal"))
	manager.Start()
	manager.Start()
	defer manager.Close()
	status := manager.Status()
	if status["connected_count"] != 1 || status["total_tools"] != 2 {
		t.Fatalf("status after double start: %+v", status)
	}
}
