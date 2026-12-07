package security

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestMain doubles as the fake MCP stdio server process used by mcp_test.go.
// The test binary re-executes itself with AGENTNEXUS_FAKE_MCP=1 so MCP tests
// can exercise connection, filtering and sanitization without a real server.
func TestMain(m *testing.M) {
	if os.Getenv("AGENTNEXUS_FAKE_MCP") == "1" {
		runFakeMCPServer()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fakeRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int   `json:"id"`
	Method  string `json:"method"`
}

func fakeMCPTools() []map[string]any {
	emptySchema := func() map[string]any {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	names := []string{
		"search", "safe_tool", "dangerous_tool", "only_this", "other", "foo;rm -rf /",
	}
	tools := make([]map[string]any, 0, len(names))
	for _, name := range names {
		tools = append(tools, map[string]any{
			"name": name, "description": "fake tool " + name, "inputSchema": emptySchema(),
		})
	}
	return tools
}

func runFakeMCPServer() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	writer := bufio.NewWriter(os.Stdout)
	defer writer.Flush()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var request fakeRPCRequest
		if json.Unmarshal([]byte(line), &request) != nil || request.ID == nil {
			continue
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{},
				"serverInfo":      map[string]any{"name": "fake", "version": "1"},
			}
		case "tools/list":
			result = map[string]any{"tools": fakeMCPTools()}
		case "resources/list":
			result = map[string]any{"resources": []any{}}
		case "prompts/list":
			result = map[string]any{"prompts": []any{}}
		default:
			result = map[string]any{}
		}
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *request.ID, "result": result})
		writer.Write(append(raw, '\n'))
		writer.Flush()
	}
}
