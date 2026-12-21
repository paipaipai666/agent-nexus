package skills

import (
	_ "embed"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"

	"gopkg.in/yaml.v3"
)

//go:embed assets/review.workflow.yaml
var builtinReviewWorkflow []byte

type Entry struct {
	Namespace   string   `json:"namespace"`
	WorkflowID  string   `json:"workflow_id"`
	DisplayName string   `json:"display_name"`
	Description string   `json:"description"`
	Path        string   `json:"path"`
	SourceKind  string   `json:"source_kind"`
	Aliases     []string `json:"aliases"`
	Body        string   `json:"body"`
	Enabled     bool     `json:"enabled"`
}

func (e Entry) QualifiedID() string { return e.Namespace + "/" + e.WorkflowID }

type Registry struct {
	mu               sync.RWMutex
	Entries          []Entry
	DefaultNamespace string
	Errors           []string
	workspace        string
	roots            []string
}

func NewRegistry(roots []string, workspace, defaultNamespace string) *Registry {
	if defaultNamespace == "" {
		defaultNamespace = "default"
	}
	registry := &Registry{DefaultNamespace: defaultNamespace, workspace: workspace}
	seen := map[string]struct{}{}
	for _, root := range roots {
		if root == "" {
			continue
		}
		if _, ok := seen[root]; ok {
			continue
		}
		seen[root] = struct{}{}
		registry.roots = append(registry.roots, root)
	}
	if workspace != "" {
		registry.roots = append(registry.roots, filepath.Join(workspace, ".agents", "skills"))
	}
	registry.Discover()
	return registry
}

func FromConfig(home string, extensions []string, workspace, defaultNamespace string) *Registry {
	roots := []string{
		filepath.Join(home, "skills"),
		filepath.Join(home, "..", ".agents", "skills"),
	}
	roots = append(roots, extensions...)
	return NewRegistry(roots, workspace, defaultNamespace)
}

func (r *Registry) Discover() {
	r.mu.Lock()
	defer r.mu.Unlock()
	disabled := map[string]bool{}
	for _, entry := range r.Entries {
		if !entry.Enabled {
			disabled[entry.QualifiedID()] = true
		}
	}
	defer func() {
		for i := range r.Entries {
			r.Entries[i].Enabled = !disabled[r.Entries[i].QualifiedID()]
		}
	}()
	r.Entries = []Entry{}
	r.Errors = []string{}
	seenPaths := map[string]struct{}{}
	seenIDs := map[string]struct{}{}
	for _, root := range r.roots {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil || info == nil || info.IsDir() {
				return nil
			}
			name := info.Name()
			isSkill := name == "SKILL.md"
			isWorkflow := name == "workflow.yaml" || name == "workflow.yml" ||
				strings.HasSuffix(name, ".workflow.yaml") || strings.HasSuffix(name, ".workflow.yml")
			if !isSkill && !isWorkflow {
				return nil
			}
			resolved, _ := filepath.Abs(path)
			if _, ok := seenPaths[resolved]; ok {
				return nil
			}
			seenPaths[resolved] = struct{}{}
			var entry Entry
			var err error
			if isWorkflow {
				entry, err = loadWorkflow(path)
			} else {
				entry, err = loadSkillMarkdown(path)
			}
			if err != nil {
				r.Errors = append(r.Errors, err.Error())
				return nil
			}
			entry.Namespace = namespaceFor(root, path, entry.WorkflowID, r.DefaultNamespace)
			if _, exists := seenIDs[entry.QualifiedID()]; exists {
				r.Errors = append(r.Errors, "duplicate skill id: "+entry.QualifiedID()+" at "+path)
				return nil
			}
			seenIDs[entry.QualifiedID()] = struct{}{}
			entry.Enabled = true
			r.Entries = append(r.Entries, entry)
			return nil
		})
	}
	if _, exists := seenIDs["review/code_review"]; !exists {
		if entry, err := parseWorkflow(builtinReviewWorkflow, "builtin/review/workflow.yaml"); err == nil {
			entry.Namespace = "review"
			entry.SourceKind = "builtin"
			entry.Enabled = true
			r.Entries = append(r.Entries, entry)
		}
	}
	sort.Slice(r.Entries, func(i, j int) bool {
		return r.Entries[i].QualifiedID() < r.Entries[j].QualifiedID()
	})
}

func namespaceFor(root, path, workflowID, defaultNamespace string) string {
	relative, err := filepath.Rel(root, filepath.Dir(path))
	if err != nil || relative == "." {
		return defaultNamespace
	}
	parts := strings.Split(filepath.ToSlash(relative), "/")
	if len(parts) == 1 && parts[0] == workflowID {
		return defaultNamespace
	}
	if len(parts) > 0 {
		return parts[0]
	}
	return defaultNamespace
}

var frontmatterPattern = regexp.MustCompile(`(?s)^---\s*\n(.*?)\n---\s*\n?`)
var titlePattern = regexp.MustCompile(`(?m)^#\s+(.+)$`)

func loadSkillMarkdown(path string) (Entry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, err
	}
	text := string(raw)
	metadata := map[string]any{}
	body := text
	if match := frontmatterPattern.FindStringSubmatch(text); match != nil {
		_ = yaml.Unmarshal([]byte(match[1]), &metadata)
		body = text[len(match[0]):]
	}
	workflowID := valueOr(metadata["id"], filepath.Base(filepath.Dir(path)))
	displayName := valueOr(metadata["display_name"], valueOr(metadata["name"], titleFromMarkdown(body)))
	if displayName == "" {
		displayName = workflowID
	}
	description := valueOr(metadata["description"], descriptionFromMarkdown(body))
	lines := strings.Split(body, "\n")
	if len(lines) > 500 {
		lines = lines[:500]
	}
	body = strings.TrimSpace(strings.Join(lines, "\n"))
	if body == "" {
		body = "Follow the " + displayName + " skill instructions."
	}
	return Entry{
		WorkflowID: workflowID, DisplayName: displayName, Description: description,
		Path: path, SourceKind: "skill", Aliases: stringList(metadata["aliases"]),
		Body: body,
	}, nil
}

func valueOr(value any, fallback string) string {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return fallback
}

func titleFromMarkdown(body string) string {
	if match := titlePattern.FindStringSubmatch(body); match != nil {
		return strings.TrimSpace(match[1])
	}
	return ""
}

func descriptionFromMarkdown(body string) string {
	lines := strings.Split(body, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return line
	}
	return ""
}

func stringList(value any) []string {
	switch v := value.(type) {
	case []any:
		out := []string{}
		for _, item := range v {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	case string:
		if v == "" {
			return []string{}
		}
		return []string{v}
	default:
		return []string{}
	}
}

func (r *Registry) DiscoveryErrors() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string{}, r.Errors...)
}

func (r *Registry) List() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]Entry(nil), r.Entries...)
}

func (r *Registry) Get(id string) *Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if e := r.lookup(id); e != nil {
		copy := *e
		return &copy
	}
	return nil
}

func (r *Registry) lookup(id string) *Entry {
	for index := range r.Entries {
		entry := &r.Entries[index]
		if entry.QualifiedID() == id || entry.WorkflowID == id || entry.DisplayName == id {
			return entry
		}
	}
	return nil
}

func (r *Registry) Validate(id string) (bool, []string) {
	entry := r.Get(id)
	if entry == nil {
		return false, []string{"skill not found: " + id}
	}
	errors := []string{}
	if entry.WorkflowID == "" {
		errors = append(errors, "missing id")
	}
	if strings.TrimSpace(entry.Body) == "" {
		errors = append(errors, "empty skill body")
	}
	return len(errors) == 0, errors
}

type Service struct {
	Registry *Registry
	Current  string
	Enabled  map[string]bool
}

func NewService(registry *Registry, current string) *Service {
	service := &Service{Registry: registry, Current: current, Enabled: map[string]bool{}}
	for _, entry := range registry.Entries {
		service.Enabled[entry.QualifiedID()] = entry.Enabled
	}
	return service
}

func (s *Service) CurrentID() string {
	s.Registry.mu.RLock()
	defer s.Registry.mu.RUnlock()
	return s.Current
}

func (s *Service) Use(id string) *Entry {
	s.Registry.mu.Lock()
	defer s.Registry.mu.Unlock()
	entry := s.Registry.lookup(id)
	if entry == nil || !entry.Enabled {
		return nil
	}
	s.Current = entry.QualifiedID()
	copy := *entry
	return &copy
}

func (s *Service) Reset() {
	s.Registry.mu.Lock()
	defer s.Registry.mu.Unlock()
	s.Current = ""
}

func (s *Service) Context(id string) string {
	if id == "" {
		id = s.CurrentID()
	}
	entry := s.Registry.Get(id)
	if entry == nil || !entry.Enabled {
		return ""
	}
	return "== 技能: " + entry.DisplayName + " ==\n" + entry.Body
}

func matchTerms(text string) map[string]int {
	terms := map[string]int{}
	var word []rune
	flush := func() {
		if len(word) > 1 {
			terms[string(word)] = 1
		}
		word = word[:0]
	}
	var prev rune
	for _, c := range strings.ToLower(text) {
		if unicode.Is(unicode.Han, c) {
			flush()
			if prev != 0 {
				terms[string([]rune{prev, c})] = 2
			}
			prev = c
			continue
		}
		prev = 0
		if unicode.IsLetter(c) || unicode.IsDigit(c) || c == '-' || c == '_' {
			word = append(word, c)
		} else {
			flush()
		}
	}
	flush()
	return terms
}

var conversationalWords = regexp.MustCompile(`一下子|一下|帮我|看看|这个|那个|怎么|如何|一个|是否|我的|先去|先别|不要|请问|可以|需要|相关|问题|使用|目前|还是|主要|进行|一些|这几|几份|项目|优化|修改|内容|整理|简单|处理|分析|检查|文件|任务`)
var searchRequest = regexp.MustCompile(`(?i)(联网搜|联网查|上网查|上网搜|网上查|网页搜索|查阅官网|市场调研|调查一下.{0,24}(市场|说法|岗位|新闻|行业)|搜索一下|查一下最新|web search|search the web)`)
var noSearch = regexp.MustCompile(`(?:不要|不用|无需|别|禁止|不)(?:再)?(?:联网|上网|搜索|调查)`)

func (s *Service) Recommend(text string, limit int) []map[string]any {
	terms := matchTerms(conversationalWords.ReplaceAllString(text, " "))
	search := searchRequest.MatchString(text) && !noSearch.MatchString(text)
	type scored struct {
		entry Entry
		score int
	}
	scoredEntries := []scored{}
	entries := s.Registry.List()
	frequency := map[string]int{}
	matches := make([]map[string]int, len(entries))
	for i, entry := range entries {
		if !entry.Enabled {
			continue
		}
		matches[i] = matchTerms(entry.WorkflowID + " " + entry.DisplayName + " " + entry.Description + " " + strings.Join(entry.Aliases, " "))
		for term := range matches[i] {
			frequency[term]++
		}
	}
	for index, entry := range entries {
		if !entry.Enabled {
			continue
		}
		score := 0
		description := strings.ToLower(entry.Description)
		if search {
			switch {
			case strings.Contains(description, "search engine"), strings.Contains(description, "搜索引擎"):
				score += 12
			case strings.Contains(description, "web search"), strings.Contains(description, "网页搜索"), strings.Contains(description, "联网搜索"):
				score += 6
			}
		}
		for term, weight := range terms {
			if matches[index][term] == 0 {
				continue
			}
			if term == strings.ToLower(entry.WorkflowID) {
				score += 16
				continue
			}
			if frequency[term] > 1 {
				weight = 1
			}
			if match := strings.Count(description, term); match > 1 && terms[term] == 2 {
				weight += min(3, match-1)
			}
			score += weight
		}
		if score > 0 {
			scoredEntries = append(scoredEntries, scored{entry: entry, score: score})
		}
	}
	sort.SliceStable(scoredEntries, func(i, j int) bool { return scoredEntries[i].score > scoredEntries[j].score })
	if limit <= 0 || limit > len(scoredEntries) {
		limit = len(scoredEntries)
	}
	out := []map[string]any{}
	for index := 0; index < limit; index++ {
		entry := scoredEntries[index].entry
		out = append(out, map[string]any{
			"id": entry.QualifiedID(), "display_name": entry.DisplayName,
			"description": entry.Description, "score": scoredEntries[index].score,
		})
	}
	return out
}

func (s *Service) SetEnabled(id string, enabled bool) {
	s.Registry.mu.Lock()
	defer s.Registry.mu.Unlock()
	if entry := s.Registry.lookup(id); entry != nil {
		s.Enabled[entry.QualifiedID()] = enabled
		entry.Enabled = enabled
		if !enabled && s.Current == entry.QualifiedID() {
			s.Current = ""
		}
	}
}

type workflowDocument struct {
	ID            string   `yaml:"id"`
	Version       string   `yaml:"version"`
	DisplayName   string   `yaml:"display_name"`
	Description   string   `yaml:"description"`
	EntryMode     string   `yaml:"entry_mode"`
	Aliases       []string `yaml:"aliases"`
	PromptSystem  string   `yaml:"system"`
	Fragments     []string `yaml:"fragments"`
	PromptProfile struct {
		System    string   `yaml:"system"`
		Fragments []string `yaml:"fragments"`
	} `yaml:"prompt_profile"`
	Steps []struct {
		Type   string `yaml:"type"`
		ID     string `yaml:"id"`
		Prompt string `yaml:"prompt"`
		Tool   string `yaml:"tool"`
	} `yaml:"steps"`
	SuccessCriteria []string `yaml:"success_criteria"`
}

func loadWorkflow(path string) (Entry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, err
	}
	return parseWorkflow(raw, path)
}

func parseWorkflow(raw []byte, path string) (Entry, error) {
	var document workflowDocument
	if err := yaml.Unmarshal(raw, &document); err != nil {
		return Entry{}, err
	}
	workflowID := document.ID
	if workflowID == "" {
		workflowID = strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".yaml"), ".yml")
		workflowID = strings.TrimSuffix(workflowID, ".workflow")
	}
	displayName := document.DisplayName
	if displayName == "" {
		displayName = workflowID
	}
	lines := []string{}
	system := document.PromptProfile.System
	if system == "" {
		system = document.PromptSystem
	}
	if system != "" {
		lines = append(lines, system)
	}
	fragments := document.PromptProfile.Fragments
	if len(fragments) == 0 {
		fragments = document.Fragments
	}
	lines = append(lines, fragments...)
	for _, step := range document.Steps {
		if step.Prompt == "" {
			continue
		}
		label := step.ID
		if label == "" {
			label = step.Type
		}
		lines = append(lines, "["+label+"] "+step.Prompt)
	}
	if len(document.SuccessCriteria) > 0 {
		lines = append(lines, "成功标准:")
		for _, criterion := range document.SuccessCriteria {
			lines = append(lines, "- "+criterion)
		}
	}
	body := strings.TrimSpace(strings.Join(lines, "\n"))
	if body == "" {
		body = "Follow the " + displayName + " workflow."
	}
	return Entry{
		WorkflowID: workflowID, DisplayName: displayName, Description: document.Description,
		Path: path, SourceKind: "workflow", Aliases: document.Aliases, Body: body,
	}, nil
}
