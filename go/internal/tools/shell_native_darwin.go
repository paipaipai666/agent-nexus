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
(allow process-exec process-fork)
(allow sysctl-read mach-lookup signal)
(allow file-read* (literal "/bin") (literal "/usr") (literal "/System") (literal "/Library") (literal "/private/etc"))
(allow file-read* (subpath "/bin") (subpath "/usr") (subpath "/System") (subpath "/Library") (subpath "/private/etc"))
(allow file-read* (literal "/dev/null") (literal "/dev/zero") (literal "/dev/random") (literal "/dev/urandom") (literal "/dev/stdout") (literal "/dev/stderr"))
(allow file-read* (subpath %s))
(allow file-write* (subpath %s))
(allow file-write* (subpath "/private/tmp") (subpath "/tmp"))
(allow file-write* (literal "/dev/null") (literal "/dev/stdout") (literal "/dev/stderr"))
`, work, work)
}
