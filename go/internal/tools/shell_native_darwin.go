//go:build darwin

package tools

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

func runNative(command, workDir string, timeout int) (string, error) {
	workDir, err := filepath.Abs(workDir)
	if err != nil {
		return "", err
	}
	workDir = resolveExistingPath(workDir)
	sandboxExec, err := exec.LookPath("sandbox-exec")
	if err != nil {
		return "", shellUnavailable{message: "macOS sandbox-exec/Seatbelt is not available"}
	}
	tempDir := filepath.Join(workDir, ".agentnexus-sandbox-tmp")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		return "", err
	}
	environment := sandboxEnvironment(map[string]string{"HOME": workDir, "TMPDIR": tempDir, "TMP": tempDir, "TEMP": tempDir, "AGENTNEXUS_SANDBOX": "seatbelt"})
	result, err := runCommandEnv(sandboxExec, []string{"-p", seatbeltProfile(workDir), "/bin/sh", "-lc", command}, workDir, timeout, environment)
	if err != nil {
		return "", err
	}
	return result, nil
}

func seatbeltProfile(workDir string) string {
	work := strconv.Quote(workDir)
	return fmt.Sprintf(`(version 1)
(deny default)
(import "/System/Library/Sandbox/Profiles/bsd.sb")
(deny network*)
(deny file-read*)
(allow file-read-metadata)
(allow file-map-executable)
(allow file-read* (subpath %s))
(allow file-read* (subpath "/System") (subpath "/usr") (subpath "/bin") (subpath "/sbin") (subpath "/Library") (subpath "/private/etc") (subpath "/etc") (subpath "/private/tmp") (subpath "/tmp") (subpath "/dev") (subpath "/private/var/db") (subpath "/private/var/folders") (subpath "/var/folders") (subpath "/private/var/tmp") (subpath "/var/tmp") (subpath "/private/var/run") (subpath "/var/run") (subpath "/private/var/select") (subpath "/var/select") (subpath "/opt/homebrew") (subpath "/usr/local"))
(deny file-write*)
(allow file-write* (subpath %s))
(allow file-write* (subpath "/private/tmp") (subpath "/tmp"))
(allow file-write* (literal "/dev/null") (literal "/dev/stdout") (literal "/dev/stderr"))
(allow process-exec)
(allow process-fork)
(allow signal)
(allow sysctl-read)
(allow mach-lookup)
`, work, work)
}
