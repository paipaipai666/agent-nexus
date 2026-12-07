package observability

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type AlertRule interface {
	Check(metrics map[string]any) *Alert
}

type AlertChannel interface {
	Send(alert Alert)
}

type CostExceedRule struct {
	ThresholdCNY float64
}

func (r CostExceedRule) Check(metrics map[string]any) *Alert {
	cost := floatValue(metrics["total_cost_cny"])
	if cost <= r.ThresholdCNY {
		return nil
	}
	return &Alert{
		AlertType: "cost_exceed", Severity: "warning",
		Message: fmt.Sprintf("Token 成本 %.4f CNY 超过阈值 %v CNY", cost, r.ThresholdCNY),
		Details: map[string]any{"cost": cost, "threshold": r.ThresholdCNY},
	}
}

type ToolFailureSpikeRule struct {
	Threshold float64
}

func (r ToolFailureSpikeRule) Check(metrics map[string]any) *Alert {
	rate := floatValue(metrics["tool_failure_rate"])
	total := intValue(metrics["tool_total_count"])
	if total < 5 || rate <= r.Threshold {
		return nil
	}
	return &Alert{
		AlertType: "tool_failure_spike", Severity: "warning",
		Message: fmt.Sprintf("工具失败率 %.1f%% 超过阈值 %.0f%% (%d 次调用)", rate*100, r.Threshold*100, total),
		Details: map[string]any{"failure_rate": rate, "total_calls": total},
	}
}

type TaskSuccessRateRule struct {
	Threshold float64
}

func (r TaskSuccessRateRule) Check(metrics map[string]any) *Alert {
	rate, exists := metrics["task_success_rate"]
	successRate := 1.0
	if exists {
		successRate = floatValue(rate)
	}
	total := intValue(metrics["total_tasks"])
	if total < 3 || successRate >= r.Threshold {
		return nil
	}
	return &Alert{
		AlertType: "consecutive_failure", Severity: "critical",
		Message: fmt.Sprintf("任务成功率 %.1f%% 低于阈值 %.0f%% (%d 个任务)", successRate*100, r.Threshold*100, total),
		Details: map[string]any{"success_rate": successRate, "total_tasks": total},
	}
}

type DriftCriticalRule struct{}

func (DriftCriticalRule) Check(metrics map[string]any) *Alert {
	count := intValue(metrics["drift_critical_count"])
	if count <= 0 {
		return nil
	}
	return &Alert{
		AlertType: "drift", Severity: "critical",
		Message: fmt.Sprintf("检测到 %d 个 critical 漂移信号", count),
		Details: map[string]any{"critical_count": count},
	}
}

type LogAlertChannel struct {
	Directory string
	mu        sync.Mutex
}

func (c *LogAlertChannel) Send(alert Alert) {
	if c.Directory == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.Directory, 0o755); err != nil {
		return
	}
	path := filepath.Join(c.Directory, "alerts_"+time.Now().Format("2006-01-02")+".jsonl")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	raw, _ := json.Marshal(alert)
	_, _ = file.Write(append(raw, '\n'))
}

type ConsoleAlertChannel struct {
	Output func(string)
}

func (c ConsoleAlertChannel) Send(alert Alert) {
	output := c.Output
	if output == nil {
		output = func(message string) { fmt.Println(message) }
	}
	output(fmt.Sprintf("[ALERT] %s: %s", upper(alert.Severity), alert.Message))
}

type AlertManager struct {
	mu       sync.Mutex
	rules    []AlertRule
	channels []AlertChannel
	history  []Alert
	max      int
}

func NewAlertManager() *AlertManager {
	return &AlertManager{max: 1000}
}

func (m *AlertManager) AddRule(rule AlertRule) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules = append(m.rules, rule)
}

func (m *AlertManager) AddChannel(channel AlertChannel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.channels = append(m.channels, channel)
}

func (m *AlertManager) Evaluate(metrics map[string]any) []Alert {
	m.mu.Lock()
	rules := append([]AlertRule(nil), m.rules...)
	m.mu.Unlock()
	alerts := []Alert{}
	for _, rule := range rules {
		alert := func() *Alert {
			defer func() { _ = recover() }()
			return rule.Check(metrics)
		}()
		if alert != nil {
			if alert.Timestamp == 0 {
				alert.Timestamp = float64(time.Now().UnixNano()) / 1e9
			}
			alerts = append(alerts, *alert)
			m.Emit(*alert)
		}
	}
	return alerts
}

func (m *AlertManager) Emit(alert Alert) {
	if alert.Timestamp == 0 {
		alert.Timestamp = float64(time.Now().UnixNano()) / 1e9
	}
	m.mu.Lock()
	m.history = append(m.history, alert)
	if len(m.history) > m.max {
		m.history = m.history[len(m.history)-m.max:]
	}
	channels := append([]AlertChannel(nil), m.channels...)
	m.mu.Unlock()
	for _, channel := range channels {
		func() {
			defer func() { _ = recover() }()
			channel.Send(alert)
		}()
	}
}

func (m *AlertManager) History() []Alert {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Alert(nil), m.history...)
}

func (m *AlertManager) GetHistory(days int, severity string) []Alert {
	cutoff := float64(time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix())
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Alert{}
	for _, alert := range m.history {
		if alert.Timestamp < cutoff {
			continue
		}
		if severity != "" && alert.Severity != severity {
			continue
		}
		out = append(out, alert)
	}
	return out
}

func SetupDefaultAlerts(tracesDir string, manager *AlertManager) *AlertManager {
	if manager == nil {
		manager = NewAlertManager()
	}
	manager.AddRule(CostExceedRule{ThresholdCNY: 10})
	manager.AddRule(ToolFailureSpikeRule{Threshold: 0.3})
	manager.AddRule(TaskSuccessRateRule{Threshold: 0.7})
	manager.AddRule(DriftCriticalRule{})
	manager.AddChannel(&LogAlertChannel{Directory: filepath.Join(tracesDir, "alerts")})
	return manager
}

func floatValue(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	default:
		return 0
	}
}

func intValue(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return 0
	}
}

func upper(value string) string {
	return string([]byte{byte(value[0] - 'a' + 'A')}) + value[1:]
}
