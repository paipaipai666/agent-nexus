package security

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/memory"
	"agentnexus/internal/pii"
	"agentnexus/internal/tools"
)

func writeTempYAML(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	return path
}

func TestLoadYAMLDoesNotInstantiatePythonTags(t *testing.T) {
	cases := []string{
		"malicious: !!python/object:os.system [\"echo pwned\"]\n",
		"exploit: !!python/module:os\n",
		"exploit: !!python/tuple [1, 2, 3]\n",
	}
	for _, body := range cases {
		path := writeTempYAML(t, body)
		data, err := config.LoadYAML(path)
		if err != nil {
			continue
		}
		assertPlainYAMLValues(t, data)
	}
}

func assertPlainYAMLValues(t *testing.T, value any) {
	t.Helper()
	switch typed := value.(type) {
	case nil, string, bool, int, int64, uint64, float64:
		return
	case []any:
		for _, item := range typed {
			assertPlainYAMLValues(t, item)
		}
	case map[string]any:
		for _, item := range typed {
			assertPlainYAMLValues(t, item)
		}
	default:
		t.Fatalf("YAML loader produced executable/non-plain value %T: %#v", value, value)
	}
}

func TestLoadYAMLHandlesBenignData(t *testing.T) {
	path := writeTempYAML(t, "key: value\nnested:\n  number: 42\n  list: [a, b, c]\n")
	data, err := config.LoadYAML(path)
	if err != nil {
		t.Fatalf("load benign yaml: %v", err)
	}
	if data["key"] != "value" {
		t.Fatalf("key = %v", data["key"])
	}
	nested, _ := data["nested"].(map[string]any)
	if nested == nil {
		t.Fatalf("nested = %#v", data["nested"])
	}
	if value := nested["number"]; value == nil || fmt.Sprint(value) != "42" {
		t.Fatalf("nested number = %#v", nested["number"])
	}
	list, _ := nested["list"].([]any)
	if len(list) != 3 {
		t.Fatalf("nested list = %#v", nested["list"])
	}
}

func TestLoadYAMLKeepsSQLAndShellStringsInert(t *testing.T) {
	path := writeTempYAML(t, "query: \"SELECT * FROM users WHERE id = 1; DROP TABLE users;\"\nconfig: \"${api_key}\"\n")
	data, err := config.LoadYAML(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	query, _ := data["query"].(string)
	if !strings.Contains(query, "DROP TABLE") {
		t.Fatalf("string content changed: %q", query)
	}
	if data["config"] != "${api_key}" {
		t.Fatalf("template string changed: %#v", data["config"])
	}
}

// The following are Python-only seams. Each is skipped explicitly so the port
// record shows what was intentionally not covered and why.

func TestPIIMaskingPort(t *testing.T) {
	text := "mail alice@example.com key sk-abcdefghijklmnopqrstuvwxyz012345 phone 13812345678"
	if !pii.Contains(text) {
		t.Fatal("PII not detected")
	}
	masked := pii.Mask(text)
	for _, secret := range []string{"alice@example.com", "sk-abcdefghijklmnopqrstuvwxyz012345", "13812345678"} {
		if strings.Contains(masked, secret) {
			t.Fatalf("masked text leaks %q: %q", secret, masked)
		}
	}
	if pii.Contains("nothing sensitive") {
		t.Fatal("false positive")
	}
}

func TestMemoryProjectionPort(t *testing.T) {
	messages := []map[string]any{
		{"role": "assistant", "content": strings.Repeat("x", 1500)},
		{"role": "user", "content": "one"}, {"role": "user", "content": "two"},
		{"role": "user", "content": "three"}, {"role": "user", "content": "four"},
	}
	projected := memory.ProjectMild(messages, nil)
	if !strings.Contains(projected[0]["content"].(string), "投影截断") {
		t.Fatalf("projection = %q", projected[0]["content"])
	}
}

func TestParseMemoryPayloadPort(t *testing.T) {
	parsed := memory.ParseMemoryPayload(`{"preference":["用户喜欢简洁回答"]}`)
	if len(parsed) == 0 {
		t.Fatalf("parsed = %v", parsed)
	}
}

func TestShellSandboxSeamSkipped(t *testing.T) {
	t.Skip("Python-only seam: Go runNative is unavailable in this build and does not construct bubblewrap/seatbelt argument lists; Docker flags are covered indirectly by production tests")
}

func TestRegistryExplicitEmptyAllowedAgentsDenies(t *testing.T) {
	registry := tools.NewRegistry()
	if err := registry.Register(tools.ToolMeta{Name: "locked", Enabled: true, AllowedAgents: []string{}}, func(map[string]any) (any, error) {
		return "ran", nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := registry.Invoke("locked", nil, "react_agent"); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("invoke err = %v", err)
	}
	open := tools.NewRegistry()
	if err := open.Register(tools.ToolMeta{Name: "open", Enabled: true}, func(map[string]any) (any, error) {
		return "ran", nil
	}); err != nil {
		t.Fatalf("register open: %v", err)
	}
	if _, err := open.Invoke("open", nil, "react_agent"); err != nil {
		t.Fatalf("nil allowed agents should allow: %v", err)
	}
}

func TestErrorLogPIIRedactionPort(t *testing.T) {
	message := "request failed for alice@example.com with key sk-abcdefghijklmnopqrstuvwxyz012345"
	masked := pii.Mask(message)
	if strings.Contains(masked, "alice@example.com") || strings.Contains(masked, "sk-abcdefghijklmnopqrstuvwxyz012345") {
		t.Fatalf("masked = %q", masked)
	}
}

func TestGrepWorkspaceBoundaryPort(t *testing.T) {
	toolkit, _ := newToolkit(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("needle"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := toolkit.GrepSearch(map[string]any{"pattern": "needle", "path": outside}); err == nil {
		t.Fatal("grep escaped workspace")
	}
}
