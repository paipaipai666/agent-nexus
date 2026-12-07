package observability

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAlertManagerRulesAndChannels(t *testing.T) {
	directory := t.TempDir()
	manager := NewAlertManager()
	manager.AddRule(CostExceedRule{ThresholdCNY: 1})
	manager.AddRule(ToolFailureSpikeRule{Threshold: 0.2})
	manager.AddRule(TaskSuccessRateRule{Threshold: 0.7})
	manager.AddChannel(&LogAlertChannel{Directory: directory})
	alerts := manager.Evaluate(map[string]any{
		"total_cost_cny": 2.5, "tool_failure_rate": 0.5, "tool_total_count": 10,
		"task_success_rate": 0.5, "total_tasks": 4,
	})
	if len(alerts) != 3 || len(manager.History()) != 3 {
		t.Fatalf("alerts = %v", alerts)
	}
	files, _ := filepath.Glob(filepath.Join(directory, "alerts_*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("alert files = %v", files)
	}
	raw, _ := os.ReadFile(files[0])
	if !strings.Contains(string(raw), "cost_exceed") || !strings.Contains(string(raw), "tool_failure_spike") {
		t.Fatalf("alert log = %s", raw)
	}
	if filtered := manager.GetHistory(1, "critical"); len(filtered) != 1 {
		t.Fatalf("critical history = %v", filtered)
	}
}
