package skills

import (
	_ "embed"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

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

func (r *Registry) List() []Entry {
	return append([]Entry(nil), r.Entries...)
}

func (r *Registry) Get(id string) *Entry {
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

func (s *Service) Use(id string) *Entry {
	entry := s.Registry.Get(id)
	if entry == nil {
		return nil
	}
	if enabled, exists := s.Enabled[entry.QualifiedID()]; exists && !enabled {
		return nil
	}
	s.Current = entry.QualifiedID()
	return entry
}

func (s *Service) Reset() {
	s.Current = ""
}

func (s *Service) Context(id string) string {
	if id == "" {
		id = s.Current
	}
	entry := s.Registry.Get(id)
	if entry == nil {
		return ""
	}
	return "== 技能: " + entry.DisplayName + " ==\n" + entry.Body
}

func (s *Service) Recommend(text string, limit int) []map[string]any {
	terms := strings.Fields(strings.ToLower(text))
	type scored struct {
		entry Entry
		score int
	}
	scoredEntries := []scored{}
	for _, entry := range s.Registry.Entries {
		if enabled, exists := s.Enabled[entry.QualifiedID()]; exists && !enabled {
			continue
		}
		haystack := strings.ToLower(entry.DisplayName + " " + entry.Description + " " + strings.Join(entry.Aliases, " "))
		score := 0
		for _, term := range terms {
			if len([]rune(term)) < 2 {
				continue
			}
			if strings.Contains(haystack, term) {
				score++
			}
		}
		if score > 0 {
			scoredEntries = append(scoredEntries, scored{entry: entry, score: score})
		}
	}
	sort.Slice(scoredEntries, func(i, j int) bool { return scoredEntries[i].score > scoredEntries[j].score })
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
	if entry := s.Registry.Get(id); entry != nil {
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
