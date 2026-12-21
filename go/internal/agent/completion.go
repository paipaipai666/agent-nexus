package agent

import (
	"path/filepath"
	"regexp"
	"strings"

	"agentnexus/internal/react"
)

var onlineTask = regexp.MustCompile(`(?i)(联网(?:搜索|检索|查|核|调研|调查|验证)|上网(?:查|搜|核|调)|搜索网页|查阅官网|市场调研|调查一下.{0,24}(?:市场|岗位|说法|新闻|行业)|\b(?:search the web|research online|look up online)\b)`)
var offlineTask = regexp.MustCompile(`(?i)(?:不要|不用|禁止|无需|不许|别|不)(?:再)?(?:联网|上网)|\b(?:offline|without (?:web|internet)|do not browse)\b`)

var sourceURL = regexp.MustCompile(`https?://[^\s<>"'()\[\]，。；]+`)

type completionEvidence struct {
	needSources, source, cited, progress, failed, todos, denied bool
	writes                                                      map[string]bool
}

func collectEvidence(ctx *react.Context) completionEvidence {
	e := completionEvidence{needSources: onlineTask.MatchString(ctx.Run.Question) && !offlineTask.MatchString(ctx.Run.Question), writes: map[string]bool{}}
	for _, step := range ctx.Steps {
		for _, out := range step.ToolOutputs {
			if out["not_executed"] == true {
				continue
			}
			name, _ := out["tool"].(string)
			text, _ := out["output"].(string)
			path, _ := out["path"].(string)
			web := name == "web_search" || name == "web_fetch"
			e.needSources = e.needSources || web
			if out["error"] == true {
				e.failed = true
				e.denied = e.denied || strings.HasPrefix(text, "[blocked]") || strings.HasPrefix(text, "[PLAN_MODE_BLOCKED]")
				continue
			}
			switch name {
			case "todo_update", "todo_add":
				e.todos = true
				continue
			case "skill_load", "skill_list", "todo_list", "express_reaction", "subagent_start":
				continue
			case "file_write":
				e.writes[filepath.Clean(path)] = true
			case "file_read":
				delete(e.writes, filepath.Clean(path))
			case "shell_exec":
				if strings.HasSuffix(strings.TrimSpace(text), "exit_code: 0") {
					clear(e.writes)
				}
			}
			e.progress = true
			if web || name == "shell_exec" || name == "subagent_run" || name == "subagent_wait" || out["external"] == true {
				for _, url := range sourceURL.FindAllString(text, -1) {
					e.source = true
					if strings.Contains(*ctx.LastAnswer, strings.TrimRight(url, ".,;")) {
						e.cited = true
					}
				}
			}
		}
	}
	return e
}

func (a *Agent) checkCompletion(ctx *react.Context, _ *react.Event) []react.Event {
	if ctx.LastAnswer == nil || *ctx.LastAnswer == "" {
		return nil
	}
	e := collectEvidence(ctx)
	reason := ctx.Run.CompletionReason
	status := "partial"
	if !e.progress {
		status = "blocked"
	}
	if reason == "" {
		switch {
		case e.denied:
			reason = "操作受权限或计划模式限制，请核对已授权范围。"
		case e.needSources && !e.source:
			reason = "尚未取得可核实的外部来源，请检查可用搜索技能和独立数据源。"
		case e.needSources && !e.cited:
			reason = "调研回复缺少可核实的引用，请附上实际查阅的来源链接。"
		case e.failed && !e.progress:
			reason = "本轮工具没有取得有效结果，请检查错误和替代方案。"
		case len(e.writes) > 0:
			reason = "写入后尚未验证，请读取变更文件或运行相关检查。"
		case e.todos && a.Todo != nil && !a.Todo.AllDone():
			status = "partial"
			reason = "本轮清单还有未完成项，请核对任务和验证结果。"
		}
	}
	hookBlocked := false
	if a.Hooks != nil {
		hook := a.Hooks.Run("agent_stop", map[string]any{"answer": *ctx.LastAnswer, "session_id": a.TraceID()})
		if hook.Blocked {
			reason = "agent_stop 拦截了回答。" + hook.Reason
			hookBlocked = true
			status = "blocked"
		}
	}
	if reason == "" {
		ctx.Run.CompletionReason = ""
		return nil
	}
	if ctx.Run.CompletionStatus == "" && !e.denied && ctx.Run.StopVetoes < 2 && (ctx.Run.MaxSteps == 0 || ctx.Run.CurrentStep < ctx.Run.MaxSteps) {
		if ctx.Run.StopVetoes == 0 || hookBlocked || len(ctx.Steps) > 1 && len(ctx.Steps[len(ctx.Steps)-2].ToolOutputs) > 0 {
			ctx.Run.StopVetoes++
			return []react.Event{{Type: react.EventAnswerVetoed, Payload: map[string]any{"reason": reason}}}
		}
	}
	if hookBlocked {
		ctx.LastAnswer = &reason
	}
	if ctx.Run.CompletionStatus == "" || hookBlocked {
		ctx.Run.CompletionStatus = status
	}
	ctx.Run.CompletionReason = reason
	return nil
}
