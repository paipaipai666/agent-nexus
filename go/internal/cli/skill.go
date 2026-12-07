package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"agentnexus/internal/config"
	"agentnexus/internal/skills"
)

func openSkills() (*skills.Service, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	home, _ := config.HomeDir()
	workspace, _ := os.Getwd()
	registry := skills.FromConfig(home, cfg.ExtensionsDirs, workspace, cfg.SkillsDefaultNamespace)
	return skills.NewService(registry, cfg.DefaultSkill), nil
}

func newSkillCommand() *cobra.Command {
	command := &cobra.Command{Use: "skill", Short: "技能管理"}
	command.AddCommand(newSkillListCommand())
	command.AddCommand(newSkillGetCommand())
	command.AddCommand(newSkillValidateCommand())
	command.AddCommand(newSkillUseCommand())
	command.AddCommand(newSkillResetCommand())
	command.AddCommand(newSkillStatusCommand())
	command.AddCommand(newSkillInitCommand())
	return command
}

func newSkillListCommand() *cobra.Command {
	var namespace string
	command := &cobra.Command{
		Use:   "list",
		Short: "列出已安装的技能。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, err := openSkills()
			if err != nil {
				return err
			}
			entries := service.Registry.List()
			if namespace != "" {
				filtered := []skills.Entry{}
				for _, entry := range entries {
					if entry.Namespace == namespace {
						filtered = append(filtered, entry)
					}
				}
				entries = filtered
			}
			if len(entries) == 0 {
				fmt.Println("No skills discovered")
				return nil
			}
			fmt.Printf("%-28s %-24s %s\n", "ID", "NAME", "DESCRIPTION")
			for _, entry := range entries {
				description := entry.Description
				if len([]rune(description)) > 60 {
					description = string([]rune(description)[:60])
				}
				fmt.Printf("%-28s %-24s %s\n", entry.QualifiedID(), entry.DisplayName, description)
			}
			return nil
		},
	}
	command.Flags().StringVarP(&namespace, "namespace", "n", "", "按命名空间过滤")
	return command
}

func newSkillGetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "get ID",
		Short: "显示技能详情。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, err := openSkills()
			if err != nil {
				return err
			}
			entry := service.Registry.Get(args[0])
			if entry == nil {
				fmt.Printf("Skill not found: %s\n", args[0])
				os.Exit(1)
			}
			fmt.Printf("ID: %s\nName: %s\nDescription: %s\nPath: %s\n\n%s\n",
				entry.QualifiedID(), entry.DisplayName, entry.Description, entry.Path, entry.Body)
			return nil
		},
	}
}

func newSkillValidateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "validate [ID]",
		Short: "校验技能定义。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, err := openSkills()
			if err != nil {
				return err
			}
			ids := []string{}
			if len(args) > 0 {
				ids = append(ids, args[0])
			} else {
				for _, entry := range service.Registry.List() {
					ids = append(ids, entry.QualifiedID())
				}
			}
			failed := false
			for _, id := range ids {
				ok, problems := service.Registry.Validate(id)
				if ok {
					fmt.Printf("✓ %s\n", id)
				} else {
					failed = true
					fmt.Printf("✗ %s: %s\n", id, strings.Join(problems, "; "))
				}
			}
			if failed {
				os.Exit(1)
			}
			return nil
		},
	}
}

func newSkillUseCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "use ID",
		Short: "设置默认技能。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			service, err := openSkills()
			if err != nil {
				return err
			}
			entry := service.Use(args[0])
			if entry == nil {
				fmt.Printf("Skill not found: %s\n", args[0])
				os.Exit(1)
			}
			if err := writeSkillConfigValue("default_skill", entry.QualifiedID()); err != nil {
				return err
			}
			fmt.Printf("✓ Now using skill: %s (%s)\n", entry.DisplayName, entry.QualifiedID())
			return nil
		},
	}
}

func newSkillResetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "reset",
		Short: "清除默认技能。",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := writeSkillConfigValue("default_skill", ""); err != nil {
				return err
			}
			fmt.Println("✓ Default skill cleared.")
			return nil
		},
	}
}

func newSkillStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "显示当前技能状态。",
		RunE: func(cmd *cobra.Command, args []string) error {
			service, err := openSkills()
			if err != nil {
				return err
			}
			current := service.Current
			if current == "" {
				current = "(none)"
			}
			fmt.Printf("Current skill: %s\n", current)
			fmt.Printf("Discovered skills: %d\n", len(service.Registry.List()))
			for _, problem := range service.Registry.Errors {
				fmt.Printf("Warning: %s\n", problem)
			}
			return nil
		},
	}
}

func newSkillInitCommand() *cobra.Command {
	var name, description string
	var force, workflow bool
	command := &cobra.Command{
		Use:   "init ID",
		Short: "在 ~/.agentnexus/skills 下创建技能模板。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			target := args[0]
			namespace := cfg.SkillsDefaultNamespace
			workflowID := target
			if index := strings.Index(target, "/"); index >= 0 {
				namespace = target[:index]
				workflowID = target[index+1:]
			}
			if workflowID == "" {
				return fmt.Errorf("skill id is required")
			}
			displayName := name
			if displayName == "" {
				displayName = strings.Title(strings.NewReplacer("_", " ", "-", " ").Replace(workflowID))
			}
			if description == "" {
				description = "Custom AgentNexus skill."
			}
			home, err := config.HomeDir()
			if err != nil {
				return err
			}
			directory := filepath.Join(home, "skills", namespace)
			if err := os.MkdirAll(directory, 0o755); err != nil {
				return err
			}
			var path string
			var content string
			if workflow {
				path = filepath.Join(directory, "workflow.yaml")
				content = fmt.Sprintf(`id: %s
version: "1"
display_name: %s
description: %s
entry_mode: chat
prompt_profile:
  system: react
  fragments: []
  variables: {}
tool_policy:
  allow: []
  deny: []
  max_risk: high
  allow_subagents: false
memory_policy:
  inject_long_term: true
  allow_save: true
retrieval_policy:
  namespace: default
  view: section
  top_k: 5
  filters: {}
steps:
  - type: prompt
    id: scope
    prompt: Clarify the user's goal, constraints, and expected output.
  - type: finalize
    id: done
    prompt: Return a concise answer that satisfies the workflow success criteria.
success_criteria:
  - The answer addresses the user's request directly.
  - Important assumptions and risks are stated clearly.
`, workflowID, displayName, description)
			} else {
				path = filepath.Join(directory, "SKILL.md")
				content = fmt.Sprintf(`---
id: %s
name: %s
description: %s
version: "1"
system: react
max_risk: high
allow_subagents: false
---

# %s

Describe when this skill should be used and how the agent should behave.

## Instructions

- Clarify the user's goal and constraints.
- Use available context and tools only when they materially improve the answer.
- Return a concise answer that satisfies the user's request.

## Success Criteria

- The answer addresses the request directly.
- Important assumptions and risks are stated clearly.
`, workflowID, displayName, description, displayName)
			}
			if _, err := os.Stat(path); err == nil && !force {
				fmt.Printf("Skill already exists: %s\n", path)
				os.Exit(1)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				return err
			}
			if !workflow {
				for _, child := range []string{"scripts", "references", "assets"} {
					_ = os.MkdirAll(filepath.Join(directory, child), 0o755)
				}
			}
			fmt.Printf("✓ Created skill %s/%s\n", namespace, workflowID)
			fmt.Println(path)
			return nil
		},
	}
	command.Flags().StringVar(&name, "name", "", "显示名称")
	command.Flags().StringVar(&description, "description", "", "技能描述")
	command.Flags().BoolVar(&force, "force", false, "覆盖已存在的技能文件")
	command.Flags().BoolVar(&workflow, "workflow", false, "生成旧式 workflow.yaml")
	return command
}

func writeSkillConfigValue(key string, value any) error {
	path, err := config.ConfigPath()
	if err != nil {
		return err
	}
	data := map[string]any{}
	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		_ = yaml.Unmarshal(raw, &data)
	}
	if text, ok := value.(string); ok && text == "" {
		delete(data, key)
	} else {
		data[key] = value
	}
	return config.WriteYAML(path, data)
}
