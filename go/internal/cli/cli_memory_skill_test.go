package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/memory"
	"agentnexus/internal/store"
)

func saveMemory(t *testing.T, content, category string, importance float64) {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	memoryStore, err := store.OpenMemory(cfg.MemoryDBPath)
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	defer memoryStore.Close()
	longTerm, err := memory.NewLongTerm(memoryStore.DB, cfg.MaxMemories, cfg.MemoryTTLDays, nil)
	if err != nil {
		t.Fatalf("long term: %v", err)
	}
	if _, err := longTerm.Save("test-session", content, category, importance, nil, nil); err != nil {
		t.Fatalf("save memory: %v", err)
	}
}

func TestMemoryListEmpty(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "memory", "list")
	if err != nil {
		t.Fatalf("memory list: %v", err)
	}
	if !strings.Contains(out, "No memories") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestMemoryListWithData(t *testing.T) {
	setHome(t)
	saveMemory(t, "test memory", "fact", 3.5)
	out, err := runCLI(t, "memory", "list")
	if err != nil {
		t.Fatalf("memory list: %v", err)
	}
	for _, needle := range []string{"test memory", "fact", "importance="} {
		if !strings.Contains(out, needle) {
			t.Fatalf("output missing %q:\n%s", needle, out)
		}
	}
}

func TestMemoryListLimit(t *testing.T) {
	setHome(t)
	for index := range 3 {
		saveMemory(t, "memory "+strconv.Itoa(index), "fact", 0.5)
	}
	out, err := runCLI(t, "memory", "list", "--limit", "2")
	if err != nil {
		t.Fatalf("memory list: %v", err)
	}
	if count := strings.Count(out, "importance="); count != 2 {
		t.Fatalf("rendered %d memories, want 2:\n%s", count, out)
	}
}

func TestMemoryClear(t *testing.T) {
	setHome(t)
	saveMemory(t, "stale memory", "fact", 0.5)
	out, err := runCLI(t, "memory", "clear")
	if err != nil {
		t.Fatalf("memory clear: %v", err)
	}
	if !strings.Contains(out, "All memories cleared") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	memoryStore, err := store.OpenMemory(cfg.MemoryDBPath)
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	defer memoryStore.Close()
	longTerm, err := memory.NewLongTerm(memoryStore.DB, cfg.MaxMemories, cfg.MemoryTTLDays, nil)
	if err != nil {
		t.Fatalf("long term: %v", err)
	}
	rows, err := longTerm.ListRecent(10)
	if err != nil {
		t.Fatalf("list recent: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("memories remain: %#v", rows)
	}
}

func writeUserSkill(t *testing.T, home, namespace, id, name string) string {
	t.Helper()
	directory := filepath.Join(home, "skills", namespace, id)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("mkdir skill: %v", err)
	}
	content := "---\nid: " + id + "\nname: " + name + "\ndescription: Test skill\n---\n\n# " + name + "\n\nFollow these instructions.\n"
	path := filepath.Join(directory, "SKILL.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write skill: %v", err)
	}
	return path
}

func TestSkillListShowsUserSkill(t *testing.T) {
	home := setHome(t)
	writeUserSkill(t, home, "review", "code_review", "Code Review")
	out, err := runCLI(t, "skill", "list")
	if err != nil {
		t.Fatalf("skill list: %v", err)
	}
	for _, needle := range []string{"review/code_review", "DESCRIPTION", "Code Review"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("output missing %q:\n%s", needle, out)
		}
	}
}

func TestSkillValidateUserSkill(t *testing.T) {
	home := setHome(t)
	writeUserSkill(t, home, "review", "code_review", "Code Review")
	out, err := runCLI(t, "skill", "validate", "review/code_review")
	if err != nil {
		t.Fatalf("skill validate: %v", err)
	}
	if !strings.Contains(out, "✓ review/code_review") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestSkillInitCreatesSkillFile(t *testing.T) {
	setHome(t)
	workspace := t.TempDir()
	t.Chdir(workspace)
	out, err := runCLI(t, "skill", "init", "writer/draft", "--name", "Draft Writer")
	if err != nil {
		t.Fatalf("skill init: %v", err)
	}
	if !strings.Contains(out, "Created skill") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	home, _ := config.HomeDir()
	path := filepath.Join(home, "skills", "writer", "SKILL.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read skill: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "name: Draft Writer") || !strings.Contains(text, "# Draft Writer") || !strings.Contains(text, "id: draft") {
		t.Fatalf("unexpected skill content:\n%s", text)
	}
	listOut, err := runCLI(t, "skill", "list")
	if err != nil {
		t.Fatalf("skill list: %v", err)
	}
	if !strings.Contains(listOut, "writer/draft") {
		t.Fatalf("unexpected list output:\n%s", listOut)
	}
}

func TestSkillUsePersistsDefault(t *testing.T) {
	home := setHome(t)
	writeUserSkill(t, home, "review", "code_review", "Code Review")
	out, err := runCLI(t, "skill", "use", "review/code_review")
	if err != nil {
		t.Fatalf("skill use: %v", err)
	}
	if !strings.Contains(out, "Now using skill") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	data, err := config.LoadYAML(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if data["default_skill"] != "review/code_review" {
		t.Fatalf("default_skill = %#v", data["default_skill"])
	}
}

func TestSkillUseIgnoresInvalidWorkflow(t *testing.T) {
	home := setHome(t)
	broken := filepath.Join(home, "skills", "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatalf("mkdir broken: %v", err)
	}
	if err := os.WriteFile(filepath.Join(broken, "workflow.yaml"), []byte("id: ["), 0o644); err != nil {
		t.Fatalf("write broken workflow: %v", err)
	}
	writeUserSkill(t, home, "review", "code_review", "Code Review")
	out, err := runCLI(t, "skill", "use", "review/code_review")
	if err != nil {
		t.Fatalf("skill use: %v", err)
	}
	if !strings.Contains(out, "Now using skill") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	data, err := config.LoadYAML(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if data["default_skill"] != "review/code_review" {
		t.Fatalf("default_skill = %#v", data["default_skill"])
	}
}

func TestSkillResetClearsDefault(t *testing.T) {
	home := setHome(t)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("default_skill: review/code_review\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	out, err := runCLI(t, "skill", "reset")
	if err != nil {
		t.Fatalf("skill reset: %v", err)
	}
	if !strings.Contains(out, "Default skill cleared") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	data, err := config.LoadYAML(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if value, _ := data["default_skill"].(string); value != "" {
		t.Fatalf("default_skill = %#v", data["default_skill"])
	}
}

func TestSkillStatusShowsDefault(t *testing.T) {
	home := setHome(t)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("default_skill: review/code_review\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	out, err := runCLI(t, "skill", "status")
	if err != nil {
		t.Fatalf("skill status: %v", err)
	}
	if !strings.Contains(out, "Current skill: review/code_review") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}
