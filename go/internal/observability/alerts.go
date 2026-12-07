package observability

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Alert struct {
	AlertType string         `json:"alert_type"`
	Severity  string         `json:"severity"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details"`
	Timestamp float64        `json:"timestamp"`
	TraceID   string         `json:"trace_id"`
}

func ReadAlerts(home string, days int, severity string) []Alert {
	if days <= 0 {
		days = 7
	}
	directory := filepath.Join(home, "alerts")
	cutoff := float64(time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix())
	alerts := []Alert{}
	for offset := 0; offset <= days; offset++ {
		date := time.Now().Add(-time.Duration(offset) * 24 * time.Hour).Format("2006-01-02")
		path := filepath.Join(directory, "alerts_"+date+".jsonl")
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var alert Alert
			if json.Unmarshal([]byte(line), &alert) != nil {
				continue
			}
			if alert.Timestamp < cutoff {
				continue
			}
			if severity != "" && alert.Severity != severity {
				continue
			}
			alerts = append(alerts, alert)
		}
		file.Close()
	}
	sort.Slice(alerts, func(i, j int) bool { return alerts[i].Timestamp > alerts[j].Timestamp })
	return alerts
}
