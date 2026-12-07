package observability

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Ports tests/unit/test_alerting.py cases that map to the Go alert JSONL
// reader. The rule/channel/manager layer has no Go equivalent yet.

func TestAlertJSONLShapePort(t *testing.T) {
	home := t.TempDir()
	directory := filepath.Join(home, "alerts")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	now := float64(time.Now().Unix())
	raw, err := json.Marshal(map[string]any{
		"alert_type": "cost_exceed",
		"severity":   "warning",
		"message":    "test alert",
		"details":    map[string]any{"cost": 15.0},
		"timestamp":  now,
		"trace_id":   "t1",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	path := filepath.Join(directory, "alerts_"+time.Now().Format("2006-01-02")+".jsonl")
	if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	alerts := ReadAlerts(home, 7, "")
	if len(alerts) != 1 {
		t.Fatalf("expected one alert, got %+v", alerts)
	}
	alert := alerts[0]
	if alert.AlertType != "cost_exceed" || alert.Severity != "warning" {
		t.Fatalf("alert type/severity: %+v", alert)
	}
	if alert.Message != "test alert" || alert.TraceID != "t1" || alert.Timestamp != now {
		t.Fatalf("alert fields: %+v", alert)
	}
	if alert.Details["cost"] != 15.0 {
		t.Fatalf("alert details: %+v", alert.Details)
	}
}

func TestAlertRulesPort(t *testing.T) {
	if alert := (CostExceedRule{ThresholdCNY: 1}).Check(map[string]any{"total_cost_cny": 2.0}); alert == nil || alert.AlertType != "cost_exceed" {
		t.Fatalf("cost alert = %v", alert)
	}
	if alert := (CostExceedRule{ThresholdCNY: 1}).Check(map[string]any{"total_cost_cny": 1.0}); alert != nil {
		t.Fatal("cost boundary alerted")
	}
	if alert := (ToolFailureSpikeRule{Threshold: 0.3}).Check(map[string]any{"tool_failure_rate": 0.4, "tool_total_count": 4}); alert != nil {
		t.Fatal("spike alerted below five calls")
	}
	if alert := (ToolFailureSpikeRule{Threshold: 0.3}).Check(map[string]any{"tool_failure_rate": 0.4, "tool_total_count": 5}); alert == nil || alert.Severity != "warning" {
		t.Fatalf("spike alert = %v", alert)
	}
	if alert := (TaskSuccessRateRule{Threshold: 0.7}).Check(map[string]any{"task_success_rate": 0.5, "total_tasks": 3}); alert == nil || alert.Severity != "critical" {
		t.Fatalf("success alert = %v", alert)
	}
	if alert := (DriftCriticalRule{}).Check(map[string]any{"drift_critical_count": 2}); alert == nil || alert.AlertType != "drift" {
		t.Fatalf("drift alert = %v", alert)
	}
}

func TestAlertManagerHistoryAndTimestampPort(t *testing.T) {
	manager := NewAlertManager()
	manager.AddRule(CostExceedRule{ThresholdCNY: 0})
	alerts := manager.Evaluate(map[string]any{"total_cost_cny": 1.0})
	if len(alerts) != 1 || alerts[0].Timestamp == 0 {
		t.Fatalf("alerts = %v", alerts)
	}
	if len(manager.History()) != 1 || len(manager.GetHistory(1, "warning")) != 1 {
		t.Fatalf("history = %v", manager.History())
	}
	if filtered := manager.GetHistory(1, "critical"); len(filtered) != 0 {
		t.Fatalf("critical history = %v", filtered)
	}
}

func TestAlertSetupDefaultPort(t *testing.T) {
	manager := SetupDefaultAlerts(t.TempDir(), nil)
	if alerts := manager.Evaluate(map[string]any{"drift_critical_count": 1}); len(alerts) != 1 || alerts[0].Severity != "critical" {
		t.Fatalf("default drift alert = %v", alerts)
	}
}
