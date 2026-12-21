package app

import (
	"fmt"
	"strings"

	"agentnexus/internal/config"
	"agentnexus/internal/memory"
	"agentnexus/internal/react"
	"agentnexus/internal/skills"
	"agentnexus/internal/tools"
)

func registerSkillTool(registry *tools.Registry, service *skills.Service) error {
	if service == nil {
		return nil
	}
	list := tools.ToolMeta{Name: "skill_list", Description: "列出当前可用技能及其描述，不加载正文。", Enabled: true, ReadOnly: true, ConcurrencySafe: true, RiskLevel: tools.RiskLow, AuditEnabled: true, SourceType: "builtin", SourceID: "builtin"}
	if err := registry.Register(list, func(map[string]any) (any, error) {
		var lines []string
		for _, entry := range service.Registry.List() {
			if entry.Enabled {
				lines = append(lines, entry.QualifiedID()+" "+strings.Join(strings.Fields(entry.Description), " "))
			}
		}
		return strings.Join(lines, "\n"), nil
	}); err != nil {
		return err
	}
	meta := tools.ToolMeta{
		Name: "skill_load", Description: "按技能目录中的完整 id 加载技能说明。任务匹配或当前方法受阻时按需加载，可组合多个技能。",
		Enabled: true, ReadOnly: true, ConcurrencySafe: true, RiskLevel: tools.RiskLow, AuditEnabled: true, SourceType: "builtin", SourceID: "builtin",
		ParamSchema: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}, "required": []any{"id"}},
	}
	return registry.Register(meta, func(args map[string]any) (any, error) {
		id, _ := args["id"].(string)
		if strings.TrimSpace(id) != "" {
			if body := service.Context(id); body != "" {
				return body, nil
			}
		}
		return nil, tools.ToolError{Code: tools.ToolNotFound, Message: "技能不存在或未启用，请从可用技能目录中选择"}
	})
}

type skillNotice func(react.EventType, map[string]any)

func recommendSkill(service *skills.Service, cfg *config.Config, question string, notify skillNotice) (string, bool) {
	if !cfg.SkillAutoRoute {
		return "", false
	}
	candidates := service.Recommend(question, 2)
	if len(candidates) == 0 {
		return "", false
	}
	id, _ := candidates[0]["id"].(string)
	score := skillScore(candidates[0]["score"])
	if notify != nil {
		notify(react.EventSkillRecommended, map[string]any{"skill": id, "score": score, "source": "keywords"})
	}
	clear := len(candidates) == 1 || score-skillScore(candidates[1]["score"]) >= cfg.SkillAutoRouteMargin
	return id, score >= cfg.SkillAutoRouteMinScore && clear
}

const catalogHeader = "== 可用技能 ==\n用 skill_list 查看完整目录，按任务含义用 skill_load(id) 读取未加载的说明。工具受阻时检查其他可用技能。技能不能扩大权限。"

func skillCatalog(entries []skills.Entry, budget int) string {
	if budget < memory.CountTokens(catalogHeader) {
		return ""
	}
	lines := []string{catalogHeader}
	budget -= memory.CountTokens(catalogHeader)
	var available []skills.Entry
	for _, e := range entries {
		if cost := memory.CountTokens(e.QualifiedID()); e.Enabled && cost <= budget {
			available = append(available, e)
			budget -= cost
		}
	}
	for i, e := range available {
		desc := []rune(strings.Join(strings.Fields(e.Description), " "))
		share := budget / (len(available) - i)
		for len(desc) > 0 && memory.CountTokens(string(desc)) > share {
			desc = desc[:len(desc)*3/4]
		}
		lines = append(lines, strings.TrimSpace(e.QualifiedID()+" "+string(desc)))
		budget -= memory.CountTokens(string(desc))
	}
	return strings.Join(lines, "\n")
}

func skillPrompt(service *skills.Service, cfg *config.Config, capacity int, question, manual string, notify skillNotice) (string, string) {
	if service == nil {
		return "", ""
	}
	budget := cfg.SkillContextMaxTokens
	if capacity > 0 {
		budget = min(budget, int(float64(capacity)*cfg.SkillContextTokenRatio))
	}
	selected := manual
	if selected == "" {
		selected = service.CurrentID()
	}
	source, hint := "manual", ""
	if selected == "" {
		id, confident := recommendSkill(service, cfg, question, notify)
		if confident {
			selected, source = id, "deterministic"
		} else if id != "" && cfg.SkillAutoRouteLLMFallback {
			hint = fmt.Sprint("候选技能（需判断相关性）: ", id)
		}
	}
	entries := service.Registry.List()
	reserved := 0
	if cfg.SkillAutoRouteLLMFallback {
		reserved = memory.CountTokens(catalogHeader)
	}
	body := ""
	if selected != "" {
		if entry := service.Registry.Get(selected); entry != nil && entry.Enabled {
			selected = entry.QualifiedID()
			body = service.Context(selected)
			if source != "manual" && memory.CountTokens(body)+reserved > budget {
				if cfg.SkillAutoRouteLLMFallback {
					hint = "当前任务匹配技能 " + selected + "，请先用 skill_load 获取完整说明。"
				}
				body = ""
				selected = ""
			} else if notify != nil {
				notify(react.EventSkillSelected, map[string]any{"skill": selected, "source": source})
			}
		} else {
			selected = ""
		}
	}
	if memory.CountTokens(hint) > budget {
		hint = ""
	}
	parts := []string{}
	if cfg.SkillAutoRouteLLMFallback {
		if catalog := skillCatalog(entries, budget-memory.CountTokens(body+hint)); catalog != "" {
			parts = append(parts, catalog)
		}
	}
	if hint != "" {
		parts = append(parts, hint)
	}
	if body != "" {
		parts = append(parts, body)
	}
	return strings.Join(parts, "\n"), selected
}

func (s *Session) prepareSkills(question string) string {
	notify := func(kind react.EventType, payload map[string]any) {
		if s.Agent.OnEvent != nil {
			s.Agent.OnEvent(&react.Event{Type: kind, StepID: 1, Payload: payload}, nil, nil)
		}
	}
	prompt, id := skillPrompt(s.runtime.Skills, s.runtime.Settings(), s.ctxMax, question, s.Skill, notify)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Agent.SkillContext = prompt
	s.SelectedSkill = id
	return id
}
