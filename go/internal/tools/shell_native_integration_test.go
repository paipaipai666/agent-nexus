package tools

import (
	"fmt"
	"strings"
	"testing"

	"agentnexus/internal/config"
)

func TestShellExecNativeBackend(t *testing.T) {
	cfg := config.Default()
	cfg.ShellEnabled = true
	cfg.ShellExecutionBackend = "native"
	cfg.ShellExecutionMemoryMB = 256
	toolkit := &Toolkit{Workspace: t.TempDir(), Config: &cfg}
	value, err := toolkit.ShellExec(map[string]any{"command": "echo native-sandbox", "timeout": 30})
	if err != nil {
		t.Fatalf("shell: %v", err)
	}
	result := fmt.Sprint(value)
	if !strings.Contains(result, "native-sandbox") || !strings.Contains(result, "exit_code: 0") {
		t.Fatalf("result = %s", result)
	}
}
