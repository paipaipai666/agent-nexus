//go:build windows

package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsNativeSandboxRunsAndBlocksOutsideWrite(t *testing.T) {
	if _, err := exec.LookPath("icacls"); err != nil {
		t.Skip("icacls unavailable")
	}
	workDir := t.TempDir()
	existing := filepath.Join(workDir, "existing.txt")
	if err := os.WriteFile(existing, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inside, err := runNative(`echo updated>"`+existing+`"`, workDir, 30)
	if err != nil {
		t.Fatalf("sandbox: %v", err)
	}
	if !strings.Contains(inside, "exit_code: 0") {
		t.Fatalf("existing workspace write failed: %s", inside)
	}
	data, err := os.ReadFile(existing)
	if err != nil || !strings.Contains(string(data), "updated") {
		t.Fatalf("workspace file = %q err=%v", data, err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(home, "agentnexus-sandbox-outside.txt")
	_ = os.Remove(outside)
	defer os.Remove(outside)
	blocked, err := runNative(`echo outside>"`+outside+`"`, workDir, 30)
	if err != nil {
		t.Fatalf("sandbox: %v", err)
	}
	if strings.Contains(blocked, "exit_code: 0") {
		t.Fatalf("outside write succeeded: %s", blocked)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("outside file exists: %v", err)
	}

	secret := filepath.Join(home, "agentnexus-sandbox-secret.txt")
	if err := os.WriteFile(secret, []byte("secret\n"), 0o644); err != nil {
		t.Logf("skipping read isolation check: %v", err)
	} else {
		defer os.Remove(secret)
		icacls, _ := exec.LookPath("icacls")
		user, userErr := currentUserSID()
		if icacls == "" || userErr != nil {
			t.Logf("skipping read isolation check: icacls or user SID unavailable")
		} else if output, err := exec.Command(icacls, secret, "/inheritance:r", "/grant:r", "*"+user+":(F)").CombinedOutput(); err != nil {
			t.Logf("skipping read isolation check: %s %v", output, err)
		} else {
			acl, _ := exec.Command(icacls, secret).CombinedOutput()
			t.Logf("read fixture SID=%s ACL=%s", user, acl)
			readBlocked, err := runNative(`type "`+secret+`"`, workDir, 30)
			if err != nil {
				t.Fatalf("sandbox: %v", err)
			}
			if strings.Contains(readBlocked, "secret") || strings.Contains(readBlocked, "exit_code: 0") {
				t.Fatalf("outside read succeeded: %s", readBlocked)
			}
		}
	}
}

func currentUserSID() (string, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return "", err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

func TestWindowsSandboxEnvironmentOverridesTemp(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("AGENTNEXUS_LLM_API_KEY", "secret")
	environment := sandboxEnvironment(map[string]string{"TMP": temp, "TEMP": temp, "AGENTNEXUS_SANDBOX": "windows-restricted-user"})
	joined := strings.Join(environment, "\n")
	if strings.Contains(joined, "secret") {
		t.Fatalf("secret leaked into environment: %s", joined)
	}
	if !strings.Contains(joined, "TMP="+temp) || !strings.Contains(joined, "AGENTNEXUS_SANDBOX=windows-restricted-user") {
		t.Fatalf("environment = %s", joined)
	}
}

func TestWindowsNativeSandboxTimeoutKillsTree(t *testing.T) {
	result, err := runNative(`ping -n 30 127.0.0.1 >nul`, t.TempDir(), 1)
	if err != nil {
		t.Fatalf("sandbox: %v", err)
	}
	if !strings.Contains(result, "命令超时") {
		t.Fatalf("result = %s", result)
	}
}

func TestWindowsLocalShellAbsoluteRedirect(t *testing.T) {
	workDir := t.TempDir()
	target := filepath.Join(workDir, "redirect.txt")
	result := runLocally(`echo redirected>"`+target+`"`, workDir, 10)
	if !strings.Contains(result, "exit_code: 0") {
		t.Fatalf("result = %s", result)
	}
	data, err := os.ReadFile(target)
	if err != nil || !strings.Contains(string(data), "redirected") {
		t.Fatalf("target = %q err=%v", data, err)
	}
}
