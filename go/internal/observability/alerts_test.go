package observability

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeAlertLine(t *testing.T, path string, alert Alert) {
	t.Helper()
	raw, err := json.Marshal(alert)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer file.Close()
	if _, err := file.Write(append(raw, '\n')); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestReadAlertsFiltersByRecencyAndSeverity(t *testing.T) {
	home := t.TempDir()
	directory := filepath.Join(home, "alerts")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join(directory, "alerts_"+time.Now().Format("2006-01-02")+".jsonl")
	now := float64(time.Now().Unix())
	writeAlertLine(t, path, Alert{AlertType: "cost_exceed", Severity: "warning", Message: "recent-warning", Timestamp: now - 60, TraceID: "t1"})
	writeAlertLine(t, path, Alert{AlertType: "drift", Severity: "critical", Message: "recent-critical", Timestamp: now - 120})
	writeAlertLine(t, path, Alert{AlertType: "drift", Severity: "critical", Message: "ancient", Timestamp: now - 10*24*3600})
	writeAlertLine(t, path, Alert{AlertType: "drift", Severity: "info", Message: "info", Timestamp: now - 30})
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatalf("open invalid: %v", err)
	}
	if _, err := file.WriteString("not json\n"); err != nil {
		t.Fatalf("append invalid: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	writeAlertLine(t, path, Alert{AlertType: "cost_exceed", Severity: "warning", Message: "recent-warning-2", Timestamp: now - 30})

	alerts := ReadAlerts(home, 7, "")
	if len(alerts) != 4 {
		t.Fatalf("expected four recent alerts, got %+v", alerts)
	}
	if alerts[0].Timestamp < alerts[len(alerts)-1].Timestamp {
		t.Fatalf("alerts not sorted newest first: %+v", alerts)
	}
	var warning Alert
	for _, alert := range alerts {
		if alert.Message == "recent-warning" {
			warning = alert
		}
	}
	if warning.AlertType != "cost_exceed" || warning.TraceID != "t1" {
		t.Fatalf("alert fields: %+v", warning)
	}

	critical := ReadAlerts(home, 7, "critical")
	if len(critical) != 1 || critical[0].Message != "recent-critical" {
		t.Fatalf("severity filter: %+v", critical)
	}
	if got := ReadAlerts(home, 7, "error"); len(got) != 0 {
		t.Fatalf("unexpected severity matches: %+v", got)
	}
}

func TestReadAlertsMissingDirectoryIsEmpty(t *testing.T) {
	if alerts := ReadAlerts(t.TempDir(), 7, ""); len(alerts) != 0 {
		t.Fatalf("expected empty, got %+v", alerts)
	}
}

func TestReadAlertsScansOlderFiles(t *testing.T) {
	home := t.TempDir()
	directory := filepath.Join(home, "alerts")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	yesterday := time.Now().Add(-24 * time.Hour)
	path := filepath.Join(directory, "alerts_"+yesterday.Format("2006-01-02")+".jsonl")
	writeAlertLine(t, path, Alert{AlertType: "drift", Severity: "critical", Message: "yesterday", Timestamp: float64(time.Now().Add(-20 * time.Hour).Unix())})
	alerts := ReadAlerts(home, 7, "")
	if len(alerts) != 1 || alerts[0].Message != "yesterday" {
		t.Fatalf("older file not scanned: %+v", alerts)
	}
	if alerts := ReadAlerts(home, 1, ""); len(alerts) != 1 {
		t.Fatalf("one-day window should include yesterday: %+v", alerts)
	}
}
