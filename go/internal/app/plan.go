package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	_ = registry.RegisterWithReview(meta, func(params map[string]any) (string, error) {
		if !session.PlanModeEnabled() {
			return "", fmt.Errorf("[exit_plan_mode] 当前不在计划模式，未提交任何计划供审批。")
		}
		plan, _ := params["plan"].(string)
		if strings.TrimSpace(plan) == "" {
			return "", fmt.Errorf("[exit_plan_mode] 计划文档不能为空。请把完整计划作为 plan 参数重新提交。")
		}
		return "[PLAN_REVIEW]\n" + plan, nil
	}, func(params map[string]any) (any, error) {
		if !session.PlanModeEnabled() {
			return nil, fmt.Errorf("[exit_plan_mode] 计划模式已关闭，未保存计划。")
		}
		plan, _ := params["plan"].(string)
		path, err := savePlan(session.Workspace, plan)
		if err != nil {
			return nil, fmt.Errorf("[exit_plan_mode] 计划保存失败: %w", err)
		}
		session.SetPlanMode(false)
		return "[exit_plan_mode] 计划已获批准，计划模式已退出。计划已保存到 " + path + "。现在可以执行写入工具，请按计划实施。", nil
	})
}

func savePlan(workspace, plan string) (string, error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return "", err
	}
	defer root.Close()
	directory := filepath.Join(".agentnexus", "plans")
	if err := root.MkdirAll(directory, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(directory, "plan-"+time.Now().Format("20060102-150405.000000000")+".md")
	file, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	_, writeErr := file.WriteString(plan + "\n")
	closeErr := file.Close()
	if writeErr != nil {
		return "", writeErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return filepath.Join(workspace, path), nil
}
