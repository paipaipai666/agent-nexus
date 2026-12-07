package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverSkillMarkdownAndWorkflow(t *testing.T) {
	workspace := t.TempDir()
	skillDir := filepath.Join(workspace, ".agents", "skills", "review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: Reviewer\ndescription: Review code\n---\n\n# Reviewer\n\nRead the diff.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	workflowDir := filepath.Join(workspace, ".agents", "skills", "deploy")
	if err := os.MkdirAll(workflowDir, 0o755); err != nil {
		t.Fatal(err)
	}
	workflow := "id: deploy\ndisplay_name: Deployer\ndescription: Deploy safely\nsteps:\n  - type: prompt\n    id: plan\n    prompt: Write the deployment plan.\n"
	if err := os.WriteFile(filepath.Join(workflowDir, "workflow.yaml"), []byte(workflow), 0o644); err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry(nil, workspace, "default")
	if len(registry.Entries) != 3 {
		t.Fatalf("entries: %+v", registry.Entries)
	}
	if builtin := registry.Get("review/code_review"); builtin == nil || builtin.SourceKind != "builtin" {
		t.Fatalf("builtin entry: %+v", builtin)
	}
	deployer := registry.Get("deploy")
	if deployer == nil || deployer.SourceKind != "workflow" || deployer.DisplayName != "Deployer" {
		t.Fatalf("workflow entry: %+v", deployer)
	}
	if body := registry.Get("review"); body == nil || body.DisplayName != "Reviewer" {
		t.Fatalf("skill entry: %+v", body)
	}
	service := NewService(registry, "")
	if selected := service.Use("deploy"); selected == nil {
		t.Fatal("use failed")
	}
	if context := service.Context(""); context == "" {
		t.Fatal("empty context")
	}
}
