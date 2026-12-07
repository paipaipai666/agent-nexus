package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"agentnexus/internal/config"
)

var (
	mtimePattern   = regexp.MustCompile(`\d{4}-\d{2}-\d{2} \d{2}:\d{2}`)
	versionPattern = regexp.MustCompile(`[0-9a-f]{64}`)
)

type toolCase struct {
	name string
	call func(*Toolkit) (any, error)
}

func setupWorkspace(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{
		"small.txt":      "alpha\nbeta\ngamma\ndelta\nepsilon\n",
		"unicode.txt":    "第一行\n\n第三行 空格   \n没有换行结尾",
		"medium.txt":     repeatLines("line %d\n", 1, 250),
		"large.txt":      repeatLines("row %d\n", 1, 1200),
		"existing.txt":   "old\ncontent\n",
		"sub/a.py":       "print('a')\nneedle here\n",
		"src/app.py":     "def needle():\n    return 'needle'\n",
		"docs/readme.md": "nothing to see\n",
		"sub/b.txt":      "b\nneedle in text\n",
		"sub/note.md":    "# note\n",
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatalf("mkdir empty: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "binary.bin"), []byte{0xff, 0xfe, 0, 1}, 0o644); err != nil {
		t.Fatalf("write binary: %v", err)
	}
}

func repeatLines(format string, start, end int) string {
	var builder strings.Builder
	for i := start; i <= end; i++ {
		builder.WriteString(strings.Replace(format, "%d", itoa(i), 1))
	}
	return builder.String()
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func newTestToolkit(t *testing.T) (*Toolkit, string) {
	t.Helper()
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	setupWorkspace(t, workspace)
	t.Setenv("AGENTNEXUS_HOME", home)
	cfg, err := config.FromMap(map[string]any{}, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	cfg.ShellExecutionBackend = "local_unsafe"
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize config: %v", err)
	}
	return &Toolkit{Config: cfg, Workspace: workspace, NonInteractive: true}, workspace
}

func normalizeToolValue(value any, workspace string) any {
	switch v := value.(type) {
	case string:
		normalized := strings.ReplaceAll(v, workspace, "<WS>")
		normalized = mtimePattern.ReplaceAllString(normalized, "<MTIME>")
		return versionPattern.ReplaceAllString(normalized, "<HASH>")
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = normalizeToolValue(v[i], workspace)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			out[key] = normalizeToolValue(item, workspace)
		}
		if _, hasPath := out["path"]; hasPath {
			if stats, ok := out["stats"].(map[string]any); ok {
				stats["before_bytes"] = "<BYTES>"
				stats["after_bytes"] = "<BYTES>"
			}
		}
		return out
	default:
		return value
	}
}

func toJSONValue(t *testing.T, value any) any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func normalizeGrepResult(value any) any {
	text, ok := value.(string)
	if !ok || !strings.HasPrefix(text, "grep 搜索结果") {
		return value
	}
	lines := strings.Split(text, "\n")
	body := append([]string(nil), lines[1:]...)
	for index, line := range body {
		body[index] = strings.ReplaceAll(line, "\\", "/")
		body[index] = strings.ReplaceAll(body[index], "  ./", "  ")
		body[index] = strings.TrimPrefix(body[index], "./")
	}
	sort.Strings(body)
	return lines[0] + "\n" + strings.Join(body, "\n")
}

func TestToolParity(t *testing.T) {
	raw, err := os.ReadFile("../../../parity/fixtures/tools.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fixtures []struct {
		Name   string `json:"name"`
		Result any    `json:"result"`
	}
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}

	cases := []toolCase{
		{"read_small", func(k *Toolkit) (any, error) { return k.FileRead(map[string]any{"path": "small.txt"}) }},
		{"read_offset", func(k *Toolkit) (any, error) {
			return k.FileRead(map[string]any{"path": "small.txt", "offset": 2, "limit": 2})
		}},
		{"read_zero_limit", func(k *Toolkit) (any, error) {
			return k.FileRead(map[string]any{"path": "small.txt", "offset": 0, "limit": 0})
		}},
		{"read_medium", func(k *Toolkit) (any, error) { return k.FileRead(map[string]any{"path": "medium.txt"}) }},
		{"read_large", func(k *Toolkit) (any, error) { return k.FileRead(map[string]any{"path": "large.txt"}) }},
		{"read_unicode", func(k *Toolkit) (any, error) { return k.FileRead(map[string]any{"path": "unicode.txt"}) }},
		{"read_missing", func(k *Toolkit) (any, error) { return k.FileRead(map[string]any{"path": "nope.txt"}) }},
		{"read_directory", func(k *Toolkit) (any, error) { return k.FileRead(map[string]any{"path": "sub"}) }},
		{"list_default", func(k *Toolkit) (any, error) { return k.FileList(map[string]any{}) }},
		{"list_sub", func(k *Toolkit) (any, error) { return k.FileList(map[string]any{"path": "sub"}) }},
		{"list_pattern", func(k *Toolkit) (any, error) {
			return k.FileList(map[string]any{"path": "sub", "pattern": "*.py"})
		}},
		{"list_empty", func(k *Toolkit) (any, error) { return k.FileList(map[string]any{"path": "empty"}) }},
		{"list_missing", func(k *Toolkit) (any, error) { return k.FileList(map[string]any{"path": "nope"}) }},
		{"list_file", func(k *Toolkit) (any, error) { return k.FileList(map[string]any{"path": "small.txt"}) }},
		{"write_create", func(k *Toolkit) (any, error) {
			return k.FileWrite(map[string]any{"path": "new/dir/created.txt", "content": "hello\nworld\n"})
		}},
		{"write_overwrite", func(k *Toolkit) (any, error) {
			return k.FileWrite(map[string]any{"path": "existing.txt", "content": "new\ncontent\n", "mode": "overwrite"})
		}},
		{"write_append", func(k *Toolkit) (any, error) {
			return k.FileWrite(map[string]any{"path": "existing.txt", "content": "tail\n", "mode": "append"})
		}},
		{"write_exists", func(k *Toolkit) (any, error) {
			return k.FileWrite(map[string]any{"path": "existing.txt", "content": "x"})
		}},
		{"write_missing_append", func(k *Toolkit) (any, error) {
			return k.FileWrite(map[string]any{"path": "absent.txt", "content": "x", "mode": "append"})
		}},
		{"write_bad_mode", func(k *Toolkit) (any, error) {
			return k.FileWrite(map[string]any{"path": "x.txt", "content": "x", "mode": "replace"})
		}},
		{"write_version_ok", func(k *Toolkit) (any, error) {
			version := fingerprintFile(filepath.Join(k.Workspace, "existing.txt"))
			return k.FileWrite(map[string]any{"path": "existing.txt", "content": "next\n", "mode": "overwrite", "expected_version": version})
		}},
		{"write_version_conflict", func(k *Toolkit) (any, error) {
			return k.FileWrite(map[string]any{"path": "existing.txt", "content": "next\n", "mode": "overwrite", "expected_version": "deadbeef"})
		}},
		{"grep_basic", func(k *Toolkit) (any, error) { return k.GrepSearch(map[string]any{"pattern": "needle"}) }},
		{"grep_glob", func(k *Toolkit) (any, error) {
			return k.GrepSearch(map[string]any{"pattern": "needle", "glob": "*.py"})
		}},
		{"grep_regex", func(k *Toolkit) (any, error) {
			return k.GrepSearch(map[string]any{"pattern": `needle\s+here`, "literal": false})
		}},
		{"grep_short", func(k *Toolkit) (any, error) { return k.GrepSearch(map[string]any{"pattern": "a"}) }},
		{"grep_missing", func(k *Toolkit) (any, error) { return k.GrepSearch(map[string]any{"pattern": "zzzz"}) }},
		{"grep_bad_path", func(k *Toolkit) (any, error) {
			return k.GrepSearch(map[string]any{"pattern": "needle", "path": "nope"})
		}},
		{"shell_echo", func(k *Toolkit) (any, error) { return k.ShellExec(map[string]any{"command": "echo hello"}) }},
		{"shell_exit", func(k *Toolkit) (any, error) { return k.ShellExec(map[string]any{"command": "exit 3"}) }},
		{"shell_stderr", func(k *Toolkit) (any, error) { return k.ShellExec(map[string]any{"command": "echo oops 1>&2"}) }},
		{"shell_blocked", func(k *Toolkit) (any, error) { return k.ShellExec(map[string]any{"command": "shutdown -h now"}) }},
	}

	byName := map[string]any{}
	for _, fixture := range fixtures {
		byName[fixture.Name] = fixture.Result
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			want, exists := byName[testCase.name]
			if !exists {
				t.Fatalf("missing fixture %s", testCase.name)
			}
			toolkit, workspace := newTestToolkit(t)
			value, err := testCase.call(toolkit)
			if err != nil {
				t.Fatalf("call: %v", err)
			}
			got := normalizeGrepResult(normalizeToolValue(toJSONValue(t, value), workspace))
			expected := normalizeGrepResult(normalizeToolValue(toJSONValue(t, want), "<WS>"))
			if !reflect.DeepEqual(got, expected) {
				gotRaw, _ := json.MarshalIndent(got, "", "  ")
				wantRaw, _ := json.MarshalIndent(expected, "", "  ")
				t.Fatalf("mismatch:\n got %s\nwant %s", gotRaw, wantRaw)
			}
		})
	}
}
