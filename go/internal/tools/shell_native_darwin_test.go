//go:build darwin

package tools

import (
	"os/exec"
	"strings"
	"testing"
)

func TestSeatbeltProfileRestrictsNetworkAndWrites(t *testing.T) {
	profile := seatbeltProfile("/tmp/work")
	for _, required := range []string{"(deny network*)", "(deny file-read*)", "(deny file-write*)", `(subpath "/tmp/work")`, "(allow file-write*"} {
		if !strings.Contains(profile, required) {
			t.Fatalf("missing %q in profile:\n%s", required, profile)
		}
	}
	if strings.Contains(profile, "(allow network") {
		t.Fatalf("network allowed:\n%s", profile)
	}
	if !strings.Contains(profile, "(allow file-read* (subpath \"/tmp/work\"))") {
		t.Fatalf("workspace read not allowed:\n%s", profile)
	}
}

func TestDarwinNativeSandboxRunsCommand(t *testing.T) {
	if _, err := exec.LookPath("sandbox-exec"); err != nil {
		t.Skip("sandbox-exec unavailable")
	}
	result, err := runNative("printf sandboxed", t.TempDir(), 30)
	if err != nil {
		t.Fatalf("sandbox: %v", err)
	}
	if !strings.Contains(result, "sandboxed") || !strings.Contains(result, "exit_code: 0") {
		t.Fatalf("result = %s", result)
	}
}
