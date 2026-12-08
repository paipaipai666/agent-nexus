package cli

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/store"
)

func captureStream(t *testing.T, target **os.File, fn func() error) (string, error) {
	t.Helper()
	readEnd, writeEnd, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	original := *target
	*target = writeEnd
	defer func() { *target = original }()
	result := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(readEnd)
		result <- string(data)
	}()
	runErr := fn()
	if err := writeEnd.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	return <-result, runErr
}

func captureStdout(t *testing.T, fn func() error) (string, error) {
	return captureStream(t, &os.Stdout, fn)
}

func captureStderr(t *testing.T, fn func() error) (string, error) {
	return captureStream(t, &os.Stderr, fn)
}

func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return captureStdout(t, func() error {
		command := NewRootCommand()
		command.SetArgs(args)
		command.SetOut(io.Discard)
		command.SetErr(io.Discard)
		return command.Execute()
	})
}

func setHome(t *testing.T) string {
	t.Helper()
	for _, entry := range os.Environ() {
		name, _, found := strings.Cut(entry, "=")
		if found && strings.HasPrefix(name, "AGENTNEXUS_") {
			t.Setenv(name, "")
		}
	}
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	return home
}

func withStdin(t *testing.T, content string) {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatalf("stdin file: %v", err)
	}
	if _, err := file.WriteString(content); err != nil {
		t.Fatalf("write stdin: %v", err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("seek stdin: %v", err)
	}
	original := os.Stdin
	os.Stdin = file
	t.Cleanup(func() {
		os.Stdin = original
		file.Close()
	})
}

func createSession(t *testing.T, sessionID, workspace, question, answer string) {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	memoryStore, err := store.OpenMemory(cfg.MemoryDBPath)
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	defer memoryStore.Close()
	manager, err := store.NewVersionManager(memoryStore, sessionID, workspace, "")
	if err != nil {
		t.Fatalf("version manager: %v", err)
	}
	if _, err := manager.Commit(question, answer, 2); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

func TestConfigCommandDefaultView(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "config")
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	for _, needle := range []string{"llm_model_id", "Key", "Source", "Config file:"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("output missing %q:\n%s", needle, out)
		}
	}
}

func TestConfigCommandEnvSource(t *testing.T) {
	setHome(t)
	t.Setenv("AGENTNEXUS_LLM_MODEL_ID", "gpt-4o")
	out, err := runCLI(t, "config")
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if !strings.Contains(out, "llm_model_id") || !strings.Contains(out, "gpt-4o") || !strings.Contains(out, "env") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestConfigCommandYAMLSource(t *testing.T) {
	home := setHome(t)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("llm_model_id: claude-3-opus\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	out, err := runCLI(t, "config")
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if !strings.Contains(out, "claude-3-opus") || !strings.Contains(out, "config.yaml") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestConfigSetValidKey(t *testing.T) {
	home := setHome(t)
	out, err := runCLI(t, "config", "--set", "llm_model_id", "--value", "some-model")
	if err != nil {
		t.Fatalf("config set: %v", err)
	}
	if !strings.Contains(out, "Saved") || !strings.Contains(out, "llm_model_id") || !strings.Contains(out, "some-model") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	data, err := config.LoadYAML(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatalf("load yaml: %v", err)
	}
	if data["llm_model_id"] != "some-model" {
		t.Fatalf("llm_model_id = %#v", data["llm_model_id"])
	}
}

func TestConfigSetInvalidKey(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "config", "--set", "invalid_key", "--value", "x")
	if err != nil {
		t.Fatalf("config set: %v", err)
	}
	if !strings.Contains(out, "Invalid") || !strings.Contains(out, "invalid_key") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestConfigSetWithoutValue(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "config", "--set", "llm_model_id")
	if err != nil {
		t.Fatalf("config set: %v", err)
	}
	if !strings.Contains(out, "--value") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestInitCommandWritesConfig(t *testing.T) {
	home := setHome(t)
	withStdin(t, "sk-test-key\nmy-model\nhttps://custom.url\n")
	out, err := runCLI(t, "init")
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	if !strings.Contains(out, "Configuration complete") || !strings.Contains(out, "nexus tui") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	data, err := config.LoadYAML(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatalf("load yaml: %v", err)
	}
	if data["llm_api_key"] != "sk-test-key" {
		t.Fatalf("llm_api_key = %#v", data["llm_api_key"])
	}
	if data["llm_model_id"] != "my-model" {
		t.Fatalf("llm_model_id = %#v", data["llm_model_id"])
	}
	if data["llm_base_url"] != "https://custom.url" {
		t.Fatalf("llm_base_url = %#v", data["llm_base_url"])
	}
}

func TestInitCommandRetriesEmptyAPIKey(t *testing.T) {
	home := setHome(t)
	withStdin(t, "\n\nsk-real-key\nmodel\nhttps://custom.url\n")
	out, err := runCLI(t, "init")
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	if !strings.Contains(out, "API Key cannot be empty") {
		t.Fatalf("missing retry message:\n%s", out)
	}
	if !strings.Contains(out, "Configuration complete") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	data, err := config.LoadYAML(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatalf("load yaml: %v", err)
	}
	if data["llm_api_key"] != "sk-real-key" {
		t.Fatalf("llm_api_key = %#v", data["llm_api_key"])
	}
}

func TestSessionsCommandNoSessions(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "sessions")
	if err != nil {
		t.Fatalf("sessions: %v", err)
	}
	if !strings.Contains(out, "No previous sessions found") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestSessionsCommandWithSessions(t *testing.T) {
	setHome(t)
	workspace, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for index := range 3 {
		id := "session_" + strconv.Itoa(index)
		createSession(t, id, workspace, "Question "+strconv.Itoa(index), "Answer "+strconv.Itoa(index))
	}
	out, err := runCLI(t, "sessions")
	if err != nil {
		t.Fatalf("sessions: %v", err)
	}
	for _, id := range []string{"session_0", "session_1", "session_2"} {
		if !strings.Contains(out, id) {
			t.Fatalf("output missing %s:\n%s", id, out)
		}
	}
}

func TestSessionsCommandWithLimit(t *testing.T) {
	setHome(t)
	workspace, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for index := range 3 {
		id := "session_" + strconv.Itoa(index)
		createSession(t, id, workspace, "Question "+strconv.Itoa(index), "Answer "+strconv.Itoa(index))
	}
	out, err := runCLI(t, "sessions", "--limit", "2")
	if err != nil {
		t.Fatalf("sessions: %v", err)
	}
	if !strings.Contains(out, "session_2") || !strings.Contains(out, "session_1") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	if strings.Contains(out, "session_0") {
		t.Fatalf("limit not applied:\n%s", out)
	}
}

func TestSessionsRestoreRejectsOtherWorkspace(t *testing.T) {
	setHome(t)
	other := t.TempDir()
	createSession(t, "session_other", other, "Question", "Answer")
	out, err := runCLI(t, "sessions", "--restore", "session_other")
	if err == nil {
		t.Fatal("expected restore error")
	}
	if !strings.Contains(out, "Session not found in this directory") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestServeDefaultFlags(t *testing.T) {
	command := newServeCommand()
	cases := []struct {
		flag string
		want string
	}{
		{"port", "18765"},
		{"host", "127.0.0.1"},
		{"no-auth", "false"},
	}
	for _, testCase := range cases {
		flag := command.Flags().Lookup(testCase.flag)
		if flag == nil {
			t.Fatalf("missing flag %s", testCase.flag)
		}
		if flag.DefValue != testCase.want {
			t.Fatalf("%s default = %q, want %q", testCase.flag, flag.DefValue, testCase.want)
		}
	}
}

func TestTUIHelpListsCommands(t *testing.T) {
	out, err := captureStdout(t, func() error {
		printTUIHelp()
		return nil
	})
	if err != nil {
		t.Fatalf("help: %v", err)
	}
	for _, needle := range []string{"/exit", "/config", "/resume ID", "/history"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("help missing %q:\n%s", needle, out)
		}
	}
}

func TestLineTUIReportsUnconfiguredLLM(t *testing.T) {
	setHome(t)
	t.Setenv("AGENTNEXUS_LLM_MODEL_ID", "")
	t.Setenv("AGENTNEXUS_LLM_BASE_URL", "")
	t.Setenv("AGENTNEXUS_LLM_API_KEY", "")
	withStdin(t, "")
	out, err := captureStdout(t, func() error {
		return runTUI("")
	})
	if err != nil {
		t.Fatalf("tui: %v", err)
	}
	if !strings.Contains(out, "LLM is not configured") {
		t.Fatalf("missing unconfigured message:\n%s", out)
	}
}

func TestContinueNoSessions(t *testing.T) {
	setHome(t)
	t.Setenv("AGENTNEXUS_LLM_MODEL_ID", "")
	t.Setenv("AGENTNEXUS_LLM_BASE_URL", "")
	t.Setenv("AGENTNEXUS_LLM_API_KEY", "")
	var handled bool
	var code int
	errText, err := captureStderr(t, func() error {
		handled, code = continueFlag([]string{"--continue"})
		return nil
	})
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	if !handled || code != 1 {
		t.Fatalf("handled=%v code=%d", handled, code)
	}
	if !strings.Contains(errText, "No previous sessions found in this directory") {
		t.Fatalf("unexpected stderr:\n%s", errText)
	}
}

func TestContinueRejectsExtraArgs(t *testing.T) {
	setHome(t)
	var handled bool
	var code int
	out, err := captureStdout(t, func() error {
		handled, code = continueFlag([]string{"--continue", "one", "two"})
		return nil
	})
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	if !handled || code != 2 {
		t.Fatalf("handled=%v code=%d", handled, code)
	}
	if !strings.Contains(out, "--continue accepts at most one session_id") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestContinueLaunchesLatestSession(t *testing.T) {
	setHome(t)
	t.Setenv("AGENTNEXUS_LLM_MODEL_ID", "")
	t.Setenv("AGENTNEXUS_LLM_BASE_URL", "")
	t.Setenv("AGENTNEXUS_LLM_API_KEY", "")
	workspace, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	createSession(t, "session_latest", workspace, "Question", "Answer")
	withStdin(t, "")
	var handled bool
	var code int
	out, err := captureStdout(t, func() error {
		handled, code = continueFlag([]string{"--continue"})
		return nil
	})
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	if !handled || code != 0 {
		t.Fatalf("handled=%v code=%d output=%s", handled, code, out)
	}
	if !strings.Contains(out, "LLM is not configured") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestContinueSpecificSession(t *testing.T) {
	setHome(t)
	t.Setenv("AGENTNEXUS_LLM_MODEL_ID", "")
	t.Setenv("AGENTNEXUS_LLM_BASE_URL", "")
	t.Setenv("AGENTNEXUS_LLM_API_KEY", "")
	workspace, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	createSession(t, "session_specific", workspace, "Question", "Answer")
	withStdin(t, "")
	var handled bool
	var code int
	out, err := captureStdout(t, func() error {
		handled, code = continueFlag([]string{"--continue=session_specific"})
		return nil
	})
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	if !handled || code != 0 {
		t.Fatalf("handled=%v code=%d output=%s", handled, code, out)
	}
	if !strings.Contains(out, "LLM is not configured") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}
