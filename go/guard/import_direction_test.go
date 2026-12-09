package guard

import (
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const internalModulePath = "agentnexus/"

var allowedInternalImports = map[string][]string{
	"cmd/agentnexus": {"internal/cli"},
	"cmd/nexus":      {"internal/cli"},

	"internal/agent":         {"internal/react", "internal/capabilities", "internal/config", "internal/domain", "internal/hooks", "internal/jsonx", "internal/llm", "internal/memory", "internal/prompts", "internal/tools", "internal/trace"},
	"internal/app":           {"internal/agent", "internal/config", "internal/domain", "internal/eval", "internal/hooks", "internal/mcp", "internal/memory", "internal/react", "internal/skills", "internal/store", "internal/tools"},
	"internal/capabilities":  {"internal/config", "internal/domain", "internal/llm"},
	"internal/cli":           {"internal/agent", "internal/app", "internal/config", "internal/eval", "internal/hooks", "internal/mcp", "internal/memory", "internal/observability", "internal/server", "internal/skills", "internal/store", "internal/trace"},
	"internal/config":        {},
	"internal/domain":        {},
	"internal/eval":          {"internal/trace"},
	"internal/hooks":         {"internal/config"},
	"internal/jsonx":         {},
	"internal/llm":           {"internal/domain"},
	"internal/mcp":           {"internal/config", "internal/tools"},
	"internal/memory":        {"internal/config", "internal/pii"},
	"internal/observability": {"internal/trace"},
	"internal/pii":           {},
	"internal/prompts":       {"internal/config"},
	"internal/react":         {"internal/domain", "internal/jsonx"},
	"internal/server":        {"internal/agent", "internal/app", "internal/config", "internal/observability", "internal/react", "internal/tools", "internal/trace"},
	"internal/skills":        {},
	"internal/store":         {},
	"internal/tools":         {"internal/config", "internal/memory"},
	"internal/trace":         {},
}

type importGraph map[string]map[string]bool

func readImportGraph(t *testing.T) importGraph {
	t.Helper()
	goDir := filepath.Join(repoRoot(t), "go")
	graph := importGraph{}
	context := build.Default
	walkErr := filepath.WalkDir(goDir, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == "testdata" || strings.HasPrefix(name, ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		directory := filepath.Dir(current)
		matches, matchErr := context.MatchFile(directory, entry.Name())
		if matchErr != nil {
			return matchErr
		}
		if !matches {
			return nil
		}
		relative, err := filepath.Rel(goDir, directory)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		if graph[name] == nil {
			graph[name] = map[string]bool{}
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), current, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imported := range parsed.Imports {
			value := strings.Trim(imported.Path.Value, `"`)
			if !strings.HasPrefix(value, internalModulePath) {
				continue
			}
			graph[name][strings.TrimPrefix(value, internalModulePath)] = true
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk go module: %v", walkErr)
	}
	return graph
}

func sortedKeys(values map[string]bool) []string {
	out := make([]string, 0, len(values))
	for key := range values {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func TestInternalImportsMatchDeclaredMatrix(t *testing.T) {
	graph := readImportGraph(t)
	if len(graph) == 0 {
		t.Fatal("import graph is empty")
	}
	for name := range graph {
		if _, declared := allowedInternalImports[name]; !declared {
			t.Errorf("package %q has no declared import matrix; add it to allowedInternalImports", name)
		}
	}
	for name, allowed := range allowedInternalImports {
		actual, exists := graph[name]
		if !exists {
			t.Errorf("allowedInternalImports declares %q but no production source declares it", name)
			continue
		}
		permitted := map[string]bool{}
		for _, target := range allowed {
			permitted[target] = true
		}
		for _, target := range sortedKeys(actual) {
			if !permitted[target] {
				t.Errorf("%s must not import %s; add the edge to allowedInternalImports only as a reviewed architecture change", name, target)
			}
		}
		for _, target := range sortedKeys(permitted) {
			if !actual[target] {
				t.Errorf("%s no longer imports %s; delete the stale edge from allowedInternalImports", name, target)
			}
		}
	}
}
