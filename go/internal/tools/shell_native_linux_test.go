//go:build linux

package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBubblewrapArgsHardening(t *testing.T) {
	args := bubblewrapArgs("/tmp/work", "printf hello")
	joined := strings.Join(args, " ")
	for _, required := range []string{"--unshare-all", "--die-with-parent", "--new-session", "--bind /tmp/work /workspace", "--chdir /workspace"} {
		if !strings.Contains(joined, required) {
			t.Fatalf("missing %q in %s", required, joined)
		}
	}
	if strings.Contains(joined, "--share-net") {
		t.Fatalf("network sharing enabled: %s", joined)
	}
}

func TestLinuxNativeSandboxRunsCommand(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		if _, err := exec.LookPath("bubblewrap"); err != nil {
			t.Skip("bubblewrap unavailable")
		}
	}
	result, err := runNative("printf sandboxed", t.TempDir(), 30)
	if err != nil {
		t.Fatalf("sandbox: %v", err)
	}
	if !strings.Contains(result, "exit_code: 0") {
		t.Fatalf("result = %s", result)
	}
}

func TestLinuxNativeSandboxWritesWorkspaceAndIsolatesNetwork(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		if _, err := exec.LookPath("bubblewrap"); err != nil {
			t.Skip("bubblewrap unavailable")
		}
	}
	workDir := t.TempDir()
	result, err := runNative("printf sandboxed > inside.txt && cat /proc/net/dev", workDir, 30)
	if err != nil {
		t.Fatalf("sandbox: %v", err)
	}
	if !strings.Contains(result, "exit_code: 0") {
		t.Fatalf("result = %s", result)
	}
	if strings.Contains(result, "eth0") || strings.Contains(result, "enp0s") {
		t.Fatalf("network interface visible: %s", result)
	}
	data, err := os.ReadFile(filepath.Join(workDir, "inside.txt"))
	if err != nil || strings.TrimSpace(string(data)) != "sandboxed" {
		t.Fatalf("workspace file = %q err=%v", data, err)
	}
}
