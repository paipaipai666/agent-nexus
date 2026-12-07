package hooks

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"agentnexus/internal/config"
)

type Loaded struct {
	Config      config.HookConfig `json:"config"`
	Source      string            `json:"source"`
	SourcePath  string            `json:"source_path"`
	Fingerprint string            `json:"fingerprint"`
	Trusted     bool              `json:"trusted"`
}

type Record struct {
	Event      string  `json:"event"`
	Hook       string  `json:"hook"`
	Kind       string  `json:"kind"`
	Outcome    string  `json:"outcome"`
	DurationMS float64 `json:"duration_ms"`
	ExitCode   *int    `json:"exit_code"`
	Stderr     string  `json:"stderr"`
	Timestamp  string  `json:"timestamp"`
	TS         float64 `json:"ts"`
}

type Result struct {
	Blocked bool
	Reason  string
	Records []Record
	Context string
	Payload map[string]any
}

type Manager struct {
	Config    *config.Config
	Home      string
	Workspace string
	mu        sync.Mutex
	journal   []Record
}

func NewManager(cfg *config.Config, home, workspace string) *Manager {
	return &Manager{Config: cfg, Home: home, Workspace: workspace}
}

func (m *Manager) Discover(includeUntrusted bool) ([]Loaded, []string) {
	errors := []string{}
	if m.Config != nil && !m.Config.HooksEnabled {
		return []Loaded{}, errors
	}
	trusted := m.loadTrusted()
	bypass := m.Config != nil && m.Config.HookTrust == "bypass"
	loaded := []Loaded{}
	add := func(source, path string, configs []config.HookConfig) {
		for _, hook := range configs {
			fingerprint := fingerprintFor(path, hook)
			isTrusted := true
			if source == "project" && !bypass {
				isTrusted = trusted[fingerprint]
			}
			if !isTrusted && !includeUntrusted {
				continue
			}
			loaded = append(loaded, Loaded{
				Config: hook, Source: source, SourcePath: path,
				Fingerprint: fingerprint, Trusted: isTrusted,
			})
		}
	}
	if m.Config != nil {
		configPath := filepath.Join(m.Home, "config.yaml")
		add("config", configPath, m.Config.Hooks)
	}
	userPath := filepath.Join(m.Home, "hooks.yaml")
	userHooks, userErrors := parseHookFile(userPath)
	errors = append(errors, userErrors...)
	add("user", userPath, userHooks)
	projectPath := filepath.Join(m.Workspace, ".agentnexus", "hooks.yaml")
	projectHooks, projectErrors := parseHookFile(projectPath)
	errors = append(errors, projectErrors...)
	add("project", projectPath, projectHooks)
	return loaded, errors
}

func parseHookFile(path string) ([]config.HookConfig, []string) {
	errors := []string{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return []config.HookConfig{}, []string{}
	}
	var document any
	if err := yaml.Unmarshal(raw, &document); err != nil {
		return []config.HookConfig{}, []string{path + ": invalid YAML (" + err.Error() + ")"}
	}
	var entries []any
	switch value := document.(type) {
	case []any:
		entries = value
	case map[string]any:
		if hooks, ok := value["hooks"].([]any); ok {
			entries = hooks
		} else {
			return []config.HookConfig{}, []string{path + ": expected a list or a mapping with a 'hooks' list"}
		}
	default:
		return []config.HookConfig{}, []string{path + ": expected a list or a mapping with a 'hooks' list"}
	}
	out := []config.HookConfig{}
	for _, entry := range entries {
		mapping, ok := entry.(map[string]any)
		if !ok {
			errors = append(errors, path+": hook entry must be a mapping")
			continue
		}
		hook := config.HookConfig{Timeout: 10, Enabled: true, OnFailure: "warn"}
		if value, ok := mapping["event"].(string); ok {
			hook.Event = value
		}
		if value, ok := mapping["command"].(string); ok {
			hook.Command = value
		}
		if value, ok := mapping["matcher"].(string); ok {
			hook.Matcher = &value
		}
		if value, ok := mapping["timeout"].(float64); ok {
			hook.Timeout = value
		}
		if value, ok := mapping["async"].(bool); ok {
			hook.Async = value
		}
		if value, ok := mapping["enabled"].(bool); ok {
			hook.Enabled = value
		}
		if value, ok := mapping["on_failure"].(string); ok {
			hook.OnFailure = value
		}
		if hook.Event == "" || hook.Command == "" {
			errors = append(errors, path+": hook entry requires event and command")
			continue
		}
		out = append(out, hook)
	}
	return out, errors
}

func fingerprintFor(path string, hook config.HookConfig) string {
	digest := sha256.New()
	digest.Write([]byte(path))
	digest.Write([]byte{0})
	digest.Write([]byte(hook.Event))
	digest.Write([]byte{0})
	digest.Write([]byte(hook.Command))
	return hex.EncodeToString(digest.Sum(nil))
}

func (m *Manager) trustPath() string { return filepath.Join(m.Home, "hook_trust.json") }

func (m *Manager) loadTrusted() map[string]bool {
	out := map[string]bool{}
	raw, err := os.ReadFile(m.trustPath())
	if err != nil {
		return out
	}
	var document struct {
		Trusted []string `json:"trusted"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return out
	}
	for _, item := range document.Trusted {
		out[item] = true
	}
	return out
}

func (m *Manager) TrustedFingerprints() []string {
	trusted := m.loadTrusted()
	out := []string{}
	for key := range trusted {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func (m *Manager) Approve(fingerprint string) error {
	return m.updateTrust(fingerprint, true)
}

func (m *Manager) Revoke(fingerprint string) error {
	return m.updateTrust(fingerprint, false)
}

func (m *Manager) updateTrust(fingerprint string, approve bool) error {
	trusted := m.loadTrusted()
	if approve {
		trusted[fingerprint] = true
	} else {
		delete(trusted, fingerprint)
	}
	values := []string{}
	for key := range trusted {
		values = append(values, key)
	}
	sort.Strings(values)
	if err := os.MkdirAll(m.Home, 0o755); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(map[string]any{"trusted": values}, "", "  ")
	return os.WriteFile(m.trustPath(), raw, 0o600)
}

func (m *Manager) Run(event string, payload map[string]any) Result {
	result := Result{Records: []Record{}}
	loaded, _ := m.Discover(false)
	for _, hook := range loaded {
		cfg := hook.Config
		if !cfg.Enabled || cfg.Event != event {
			continue
		}
		if cfg.Matcher != nil && *cfg.Matcher != "" {
			name, _ := payload["name"].(string)
			matched, err := regexp.MatchString(*cfg.Matcher, name)
			if err != nil || !matched {
				continue
			}
		}
		record, blocked, contextText, updated := m.execute(hook, event, payload)
		result.Records = append(result.Records, record)
		if contextText != "" {
			result.Context = contextText
		}
		if len(updated) > 0 {
			if result.Payload == nil {
				result.Payload = map[string]any{}
			}
			for key, value := range updated {
				result.Payload[key] = value
			}
		}
		if blocked {
			result.Blocked = true
			result.Reason = record.Stderr
			if result.Reason == "" {
				result.Reason = "command hook blocked (" + truncate(cfg.Command, 60) + ")"
			}
			break
		}
	}
	m.mu.Lock()
	m.journal = append(m.journal, result.Records...)
	if len(m.journal) > 200 {
		m.journal = m.journal[len(m.journal)-200:]
	}
	m.mu.Unlock()
	m.writeJournal(result.Records)
	return result
}

func (m *Manager) execute(hook Loaded, event string, payload map[string]any) (Record, bool, string, map[string]any) {
	start := time.Now()
	record := Record{
		Event: event, Hook: truncate(hook.Config.Command, 80), Kind: "command",
		Outcome: "ok", Timestamp: time.Now().UTC().Format(time.RFC3339),
		TS: float64(time.Now().UnixNano()) / 1e9,
	}
	timeout := hook.Config.Timeout
	if timeout <= 0 {
		timeout = 10
	}
	stdinPayload, _ := json.Marshal(map[string]any{
		"hook_event": event, "session_id": payload["session_id"],
		"workspace": m.Workspace, "payload": payload,
		"abort_supported": isInterceptable(event),
	})
	var command *exec.Cmd
	if runtime.GOOS == "windows" {
		command = exec.Command("cmd", "/c", hook.Config.Command)
	} else {
		command = exec.Command("sh", "-c", hook.Config.Command)
	}
	command.Dir = m.Workspace
	command.Env = scrubbedEnv()
	command.Stdin = bytes.NewReader(stdinPayload)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		record.Outcome = "error"
		record.Stderr = err.Error()
		record.DurationMS = float64(time.Since(start).Milliseconds())
		return record, false, "", nil
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	select {
	case <-done:
		record.DurationMS = float64(time.Since(start).Milliseconds())
		code := command.ProcessState.ExitCode()
		record.ExitCode = &code
		record.Stderr = truncate(stderr.String(), 4000)
		if code == 0 {
			record.Outcome = "ok"
		} else if code == 2 {
			record.Outcome = "blocked"
		} else {
			record.Outcome = "error"
		}
		contextText, updated := parseHookOutput(stdout.String())
		if code == 2 && isInterceptable(event) {
			return record, true, contextText, updated
		}
		if code != 0 && code != 2 {
			record.Outcome = "error"
		}
		return record, false, contextText, updated
	case <-time.After(time.Duration(timeout * float64(time.Second))):
		terminateProcess(command)
		record.Outcome = "timeout"
		record.Stderr = "timeout after " + formatFloat(timeout) + "s"
		record.DurationMS = float64(time.Since(start).Milliseconds())
		return record, false, "", nil
	}
}

func terminateProcess(command *exec.Cmd) {
	if command == nil || command.Process == nil {
		return
	}
	if runtime.GOOS == "windows" {
		_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(command.Process.Pid)).Run()
		return
	}
	_ = command.Process.Kill()
}

func isInterceptable(event string) bool {
	return len(event) > 7 && event[:7] == "before_" ||
		event == "user_prompt_submit" || event == "agent_stop" || event == "permission_request"
}

func parseHookOutput(stdout string) (string, map[string]any) {
	var document map[string]any
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		return "", nil
	}
	contextText, _ := document["context"].(string)
	payload, _ := document["payload"].(map[string]any)
	return contextText, payload
}

func scrubbedEnv() []string {
	allow := map[string]bool{
		"PATH": true, "HOME": true, "USERPROFILE": true, "TEMP": true, "TMP": true,
		"SYSTEMROOT": true, "COMSPEC": true, "LANG": true, "LC_ALL": true,
		"APPDATA": true, "LOCALAPPDATA": true,
	}
	out := []string{}
	for _, entry := range os.Environ() {
		key := entry
		for index := 0; index < len(entry); index++ {
			if entry[index] == '=' {
				key = entry[:index]
				break
			}
		}
		if allow[key] || len(key) >= 11 && key[:11] == "AGENTNEXUS_" {
			out = append(out, entry)
		}
	}
	return out
}

func (m *Manager) Journal(limit int) []Record {
	if limit <= 0 {
		limit = 100
	}
	if path := m.journalPath(); path != "" {
		if records := readJournalFile(path, limit); len(records) > 0 {
			return records
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit > len(m.journal) {
		limit = len(m.journal)
	}
	out := make([]Record, limit)
	copy(out, m.journal[len(m.journal)-limit:])
	return out
}

func (m *Manager) journalPath() string {
	if m.Config == nil || !m.Config.HooksJournal || m.Config.TracesDir == "" {
		return ""
	}
	return filepath.Join(m.Config.TracesDir, "hooks.jsonl")
}

func (m *Manager) writeJournal(records []Record) {
	if len(records) == 0 {
		return
	}
	path := m.journalPath()
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	for _, record := range records {
		raw, err := json.Marshal(record)
		if err != nil {
			continue
		}
		file.Write(append(raw, '\n'))
	}
}

func readJournalFile(path string, limit int) []Record {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(raw), "\n")
	out := []Record{}
	for index := len(lines) - 1; index >= 0 && len(out) < limit; index-- {
		line := strings.TrimSpace(lines[index])
		if line == "" {
			continue
		}
		var record Record
		if json.Unmarshal([]byte(line), &record) == nil {
			out = append(out, record)
		}
	}
	return out
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}

func formatFloat(value float64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
