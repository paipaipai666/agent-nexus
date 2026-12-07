package app

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"agentnexus/internal/tools"
)

func registerPlanModeTool(registry *tools.Registry, session *Session) {
	meta := tools.ToolMeta{
		Name: "exit_plan_mode",
		Description: "仅在计划模式下使用：提交最终计划文档并申请退出计划模式。" +
			"参数: plan(必填，完整的 Markdown 计划文档)，将完整展示给用户审批。" +
			"批准后计划模式关闭，写入工具恢复可用。" +
			"[不适用] 非计划模式下调用（直接正常干活即可）。",
		ParamSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"plan": map[string]any{"type": "string", "description": "完整计划文档 (Markdown)"},
			},
			"required": []any{"plan"},
		},
		RiskLevel: tools.RiskLow, TimeoutSec: 120, AuditEnabled: true,
		SourceType: "builtin", SourceID: "builtin", Enabled: true, ReadOnly: true,
	}
	_ = registry.Register(meta, func(params map[string]any) (any, error) {
		session.mu.Lock()
		active := session.PlanMode
		session.mu.Unlock()
		if !active {
			return "[exit_plan_mode] 当前不在计划模式，未提交任何计划供审批。", nil
		}
		plan, _ := params["plan"].(string)
		if plan == "" {
			return "[exit_plan_mode] 计划文档不能为空。", nil
		}
		return approvePlan(session, plan), nil
	})
}

func approvePlan(session *Session, plan string) string {
	directory := filepath.Join(session.Workspace, ".agentnexus", "plans")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Sprintf("（计划保存失败: %v）", err)
	}
	path := filepath.Join(directory, "plan-"+time.Now().Format("20060102-150405")+".md")
	if err := os.WriteFile(path, []byte(plan+"\n"), 0o644); err != nil {
		return fmt.Sprintf("（计划保存失败: %v）", err)
	}
	session.mu.Lock()
	session.PlanMode = false
	session.mu.Unlock()
	return "计划已保存到 " + path + "。"
}
