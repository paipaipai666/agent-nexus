package hooks

import (
	"agentnexus/internal/config"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestHookTimeoutReapsDescendants(t *testing.T) {
	manager, _, workspace := newHookManager(t)
	command := "sh -c 'echo started > started; sleep 1; echo late > late'"
	if runtime.GOOS == "windows" {
		mustWrite(t, filepath.Join(workspace, "child.cmd"), "@echo started > started\r\n@ping -n 2 127.0.0.1 > nul\r\n@echo late > late\r\n")
		command = "cmd /d /c child.cmd"
	}
	hook := Loaded{Config: config.HookConfig{Command: command, Timeout: 0.35}}
	result, _, _, _ := manager.execute(hook, "agent_start", map[string]any{})
	if result.Outcome != "timeout" {
		t.Fatalf("outcome: %s %s", result.Outcome, result.Stderr)
	}
	if _, err := os.Stat(filepath.Join(workspace, "started")); err != nil {
		t.Fatal("child never started", err)
	}
	time.Sleep(time.Second)
	if _, err := os.Stat(filepath.Join(workspace, "late")); !os.IsNotExist(err) {
		t.Fatal("child continued after hook timeout", err)
	}
}
