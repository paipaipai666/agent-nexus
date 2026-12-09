package guard

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/memory"
	"agentnexus/internal/server"
)

const (
	maxScannedFileSize     = 4 << 20
	maxReportedViolations  = 200
	maxReportedLineLength  = 120
	removedPackageRagPath  = "go/internal/rag"
	removedPackageWikiPath = "go/internal/wiki"
)

type contentPattern struct {
	label string
	re    *regexp.Regexp
}

var forbiddenContent = []contentPattern{
	{"chroma", regexp.MustCompile(`(?i)chroma`)},
	{"embedding", regexp.MustCompile(`(?i)embed+ing`)},
	{"embedder", regexp.MustCompile(`(?i)embedder`)},
	{"vector", regexp.MustCompile(`(?i)vector`)},
	{"cosine", regexp.MustCompile(`(?i)cosine`)},
	{"bm25", regexp.MustCompile(`(?i)bm25`)},
	{"rrf", regexp.MustCompile(`\bRRF\b`)},
	{"rerank", regexp.MustCompile(`(?i)rerank`)},
	{"rag", regexp.MustCompile(`(?i)\brag[a-z0-9_]*\b`)},
	{"wiki", regexp.MustCompile(`(?i)\bwiki[a-z0-9_]*\b`)},
	{"hyde", regexp.MustCompile(`(?i)\bhyde\b`)},
	{"multi_query", regexp.MustCompile(`(?i)multi_?query`)},
	{"query_rewrite", regexp.MustCompile(`(?i)query_?rewrite`)},
	{"contextual_retrieval", regexp.MustCompile(`(?i)contextual_?retrieval`)},
	{"context_expansion", regexp.MustCompile(`(?i)context_?expansion`)},
	{"safetensors", regexp.MustCompile(`(?i)safetensors`)},
	{"sentencepiece", regexp.MustCompile(`(?i)sentencepiece`)},
	{"sugarme", regexp.MustCompile(`(?i)sugarme`)},
	{"bge_model", regexp.MustCompile(`(?i)\bbge[-_]`)},
	{"knowledge_base", regexp.MustCompile(`(?i)knowledge_?base`)},
	{"kb_search", regexp.MustCompile(`(?i)kb_?search`)},
	{"kb_id", regexp.MustCompile(`(?i)\bkb_id\b`)},
	{"kb_tables", regexp.MustCompile(`(?i)kb_(content_revisions|deletion_log|chunks_)`)},
	{"kb_symbols", regexp.MustCompile(`\b(KBID|KBSearch|kbModels|kbCommand|kbDocuments|kbIngest)\b`)},
	{"api_kb", regexp.MustCompile(`/api/kb`)},
	{"api_wiki", regexp.MustCompile(`/api/wiki`)},
	{"api_memory_search", regexp.MustCompile(`(?i)/api/memory/search`)},
	{"go_vectors", regexp.MustCompile(`go_vectors`)},
	{"memory_embeddings", regexp.MustCompile(`memory_embeddings`)},
	{"memory_search", regexp.MustCompile(`(?i)memory_?search`)},
	{"benchmark_retrieval", regexp.MustCompile(`(?i)(BenchmarkEncoder|BenchmarkIndex|RunBenchmarkRetrieval|rag_eval)`)},
	{"benchmark_datasets", regexp.MustCompile(`(?i)\b(beir|nfcorpus|scifact|arguana|multihop)\b`)},
	{"zh_knowledge_base", regexp.MustCompile(`知识库`)},
	{"zh_vector", regexp.MustCompile(`向量`)},
	{"zh_rag", regexp.MustCompile(`检索增强`)},
}

var skippedDirNames = map[string]bool{
	".git":              true,
	"node_modules":      true,
	"coverage":          true,
	"build":             true,
	"dist":              true,
	"dist-electron":     true,
	"playwright-report": true,
	"test-results":      true,
	".vite":             true,
	".tools":            true,
	".lake":             true,
	"states":            true,
}

var skippedFileNames = map[string]bool{
	"package-lock.json": true,
	"go.sum":            true,
}

var skippedExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".ico": true,
	".pdf": true, ".safetensors": true, ".model": true, ".vocab": true, ".db": true,
	".jar": true, ".zip": true, ".exe": true, ".dll": true, ".so": true, ".dylib": true,
	".woff": true, ".woff2": true, ".ttf": true, ".eot": true, ".mp3": true, ".mp4": true,
	".wasm": true, ".bin": true,
}

var whitelistedPaths = map[string]bool{
	"CHANGELOG.md": true,
	"docs/adr/2026-12-09-remove-rag-wiki-vector-stack.md": true,
	"go/guard/removed_stack_test.go":                      true,
	"go/internal/store/legacy_cleanup.go":                 true,
	"go/internal/store/legacy_cleanup_test.go":            true,
	"scripts/verify-removal.sh":                           true,
	"docs/Modularity-Plan.md":                             true,
	"docs/Modularity-Implementation.md":                   true,
	"docs/modularity-candidate-a.md":                      true,
	"docs/modularity-candidate-b.md":                      true,
	"docs/fsm-redesign-proposal.md":                       true,
	"docs/tui-interface-plan.md":                          true,
	"docs/tui-keyboard-redesign.md":                       true,
	"docs/tui-modernization-plan.md":                      true,
	"docs/tui-parity-verification.md":                     true,
	"docs/tui-terminal-native.md":                         true,
	"docs/tui-workflow-redesign.md":                       true,
	"docs/failure-recovery-verification.md":               true,
	"docs/startup-performance.md":                         true,
	"docs/subagent-collaboration-plan.md":                 true,
	"docs/Capability-Protocol-Plan.md":                    true,
}

var whitelistedPrefixes = []string{
	"log/",
	".audit/",
	".codegraph/",
	".benchmarks/",
}

var forbiddenModulePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)chroma`),
	regexp.MustCompile(`(?i)onnx`),
	regexp.MustCompile(`(?i)faiss`),
	regexp.MustCompile(`(?i)hnsw`),
	regexp.MustCompile(`(?i)weaviate`),
	regexp.MustCompile(`(?i)qdrant`),
	regexp.MustCompile(`(?i)pinecone`),
	regexp.MustCompile(`(?i)milvus`),
	regexp.MustCompile(`(?i)sentencepiece`),
	regexp.MustCompile(`(?i)tokenizer`),
	regexp.MustCompile(`(?i)safetensors`),
	regexp.MustCompile(`(?i)gorgonia`),
	regexp.MustCompile(`(?i)embedding`),
	regexp.MustCompile(`(?i)sugarme`),
}

var forbiddenNpmNamePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)chroma`),
	regexp.MustCompile(`(?i)onnx`),
	regexp.MustCompile(`(?i)transformers`),
	regexp.MustCompile(`(?i)embedding`),
	regexp.MustCompile(`(?i)vectra`),
	regexp.MustCompile(`(?i)hnsw`),
	regexp.MustCompile(`(?i)faiss`),
	regexp.MustCompile(`(?i)langchain`),
	regexp.MustCompile(`(?i)llamaindex`),
	regexp.MustCompile(`(?i)qdrant`),
	regexp.MustCompile(`(?i)weaviate`),
	regexp.MustCompile(`(?i)pinecone`),
	regexp.MustCompile(`(?i)milvus`),
}

var forbiddenConfigNames = regexp.MustCompile(`(?i)(rag|wiki|embed|rerank|chroma|vector|retrieval|hyde|multi_?query|query_?rewrite|context_?expansion|knowledge|kb)`)

var removedRoutes = []string{
	"GET /api/kb/models",
	"POST /api/kb/models/embedding/prepare",
	"GET /api/kb/documents",
	"POST /api/kb/documents",
	"POST /api/kb/search",
	"GET /api/kb/documents/runs",
	"GET /api/kb/documents/deletions",
	"GET /api/wiki/stats",
	"GET /api/wiki/pages",
	"POST /api/wiki/query",
	"POST /api/wiki/ingest",
	"POST /api/wiki/lint",
	"GET /api/wiki/review",
	"GET /api/wiki/calibration",
	"GET /api/eval/benchmark/suites",
	"POST /api/eval/benchmark/run",
	"GET /api/eval/benchmark/reports",
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func isWhitelisted(rel string) bool {
	if whitelistedPaths[rel] {
		return true
	}
	for _, prefix := range whitelistedPrefixes {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}

func truncateLine(line string) string {
	runes := []rune(line)
	if len(runes) <= maxReportedLineLength {
		return line
	}
	return string(runes[:maxReportedLineLength]) + "..."
}

func TestRepositoryHasNoRemovedStackContent(t *testing.T) {
	root := repoRoot(t)
	violations := []string{}
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
		if rel == "" {
			rel = "."
		}
		if entry.IsDir() {
			if skippedDirNames[entry.Name()] || isWhitelisted(rel+"/") {
				return fs.SkipDir
			}
			return nil
		}
		if skippedFileNames[entry.Name()] || skippedExtensions[strings.ToLower(filepath.Ext(entry.Name()))] {
			return nil
		}
		if isWhitelisted(rel) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() > maxScannedFileSize {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for index, line := range strings.Split(string(raw), "\n") {
			scanned := strings.ReplaceAll(line, "vector-effect", "")
			for _, pattern := range forbiddenContent {
				if pattern.re.MatchString(scanned) {
					violations = append(violations, fmt.Sprintf("%s:%d [%s] %s", rel, index+1, pattern.label, truncateLine(strings.TrimSpace(line))))
					break
				}
			}
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk repository: %v", walkErr)
	}
	if len(violations) == 0 {
		return
	}
	sort.Strings(violations)
	shown := violations
	if len(shown) > maxReportedViolations {
		shown = shown[:maxReportedViolations]
	}
	for _, violation := range shown {
		t.Errorf("removed stack reference: %s", violation)
	}
	if len(violations) > len(shown) {
		t.Errorf("%d additional violations not shown", len(violations)-len(shown))
	}
}

func TestRemovedPackagesAreGone(t *testing.T) {
	root := repoRoot(t)
	for _, dir := range []string{removedPackageRagPath, removedPackageWikiPath} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(dir))); err == nil {
			t.Errorf("package directory %s still exists", dir)
		}
	}
}

func moduleFields(line string) []string {
	fields := []string{}
	for _, field := range strings.Fields(line) {
		field = strings.Trim(field, `"`)
		switch field {
		case "require", "replace", "exclude", "module", "go", "toolchain", "=>":
			continue
		}
		if strings.HasPrefix(field, "//") || strings.HasPrefix(field, "h1:") || strings.Contains(field, "=") {
			continue
		}
		if len(field) > 1 && field[0] == 'v' && field[1] >= '0' && field[1] <= '9' {
			continue
		}
		if !strings.Contains(field, "/") {
			continue
		}
		fields = append(fields, field)
	}
	return fields
}

func TestGoModuleHasNoVectorDependencies(t *testing.T) {
	root := repoRoot(t)
	for _, name := range []string{"go/go.mod", "go/go.sum"} {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for index, line := range strings.Split(string(raw), "\n") {
			for _, field := range moduleFields(line) {
				for _, pattern := range forbiddenModulePatterns {
					if pattern.MatchString(field) {
						t.Errorf("%s:%d references forbidden module %q", name, index+1, field)
					}
				}
			}
		}
	}
}

func TestDesktopHasNoVectorDependencies(t *testing.T) {
	root := repoRoot(t)
	names := map[string]bool{}
	manifestRaw, err := os.ReadFile(filepath.Join(root, "desktop", "package.json"))
	if err != nil {
		t.Fatalf("read desktop/package.json: %v", err)
	}
	var manifest struct {
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatalf("parse desktop/package.json: %v", err)
	}
	for _, group := range []map[string]string{manifest.Dependencies, manifest.DevDependencies, manifest.OptionalDependencies, manifest.PeerDependencies} {
		for name := range group {
			names[name] = true
		}
	}
	lockRaw, err := os.ReadFile(filepath.Join(root, "desktop", "package-lock.json"))
	if err != nil {
		t.Fatalf("read desktop/package-lock.json: %v", err)
	}
	installed := regexp.MustCompile(`"node_modules/((?:@[^/"]+/)?[^/"]+)"`)
	for _, match := range installed.FindAllStringSubmatch(string(lockRaw), -1) {
		names[match[1]] = true
	}
	collected := make([]string, 0, len(names))
	for name := range names {
		collected = append(collected, name)
	}
	sort.Strings(collected)
	for _, name := range collected {
		for _, pattern := range forbiddenNpmNamePatterns {
			if pattern.MatchString(name) {
				t.Errorf("desktop dependency %q matches forbidden pattern %s", name, pattern)
			}
		}
	}
}

func assertNoForbiddenConfigFields(t *testing.T, typ reflect.Type, path string) {
	t.Helper()
	switch typ.Kind() {
	case reflect.Struct:
		for index := 0; index < typ.NumField(); index++ {
			field := typ.Field(index)
			name := path + "." + field.Name
			for _, candidate := range []string{field.Name, field.Tag.Get("yaml"), field.Tag.Get("json")} {
				if candidate == "" || candidate == "-" {
					continue
				}
				if forbiddenConfigNames.MatchString(candidate) {
					t.Errorf("config field %s still exposes %q", name, candidate)
				}
			}
			assertNoForbiddenConfigFields(t, field.Type, name)
		}
	case reflect.Pointer, reflect.Slice, reflect.Array:
		assertNoForbiddenConfigFields(t, typ.Elem(), path)
	case reflect.Map:
		assertNoForbiddenConfigFields(t, typ.Elem(), path)
	}
}

func TestConfigHasNoRetrievalFields(t *testing.T) {
	assertNoForbiddenConfigFields(t, reflect.TypeOf(config.Config{}), "Config")
}

func TestLongTermMemoryHasNoVectorSearch(t *testing.T) {
	longTerm := reflect.TypeOf(memory.LongTerm{})
	if _, ok := longTerm.FieldByName("Embedder"); ok {
		t.Error("memory.LongTerm still has an Embedder field")
	}
	pointer := reflect.PointerTo(longTerm)
	for _, method := range []string{"Search", "SearchText"} {
		if _, ok := pointer.MethodByName(method); ok {
			t.Errorf("memory.LongTerm still exposes %s", method)
		}
	}
	constructor := reflect.TypeOf(memory.NewLongTerm)
	for index := 0; index < constructor.NumIn(); index++ {
		parameter := constructor.In(index)
		if parameter.Kind() != reflect.Interface {
			continue
		}
		if _, ok := parameter.MethodByName("Encode"); ok {
			t.Errorf("memory.NewLongTerm parameter %d still accepts an encoder", index)
		}
	}
}

func TestServerHasNoRemovedRoutes(t *testing.T) {
	handler := server.New(nil, "127.0.0.1", 0, "").Handler()
	for _, route := range removedRoutes {
		method, path, found := strings.Cut(route, " ")
		if !found {
			t.Fatalf("malformed route %q", route)
		}
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, path, strings.NewReader("{}"))
		status := func() (code int) {
			defer func() {
				if recover() != nil {
					code = http.StatusInternalServerError
				}
			}()
			handler.ServeHTTP(recorder, request)
			return recorder.Code
		}()
		if status != http.StatusNotFound {
			t.Errorf("route %s is still registered (status %d)", route, status)
		}
	}
}
