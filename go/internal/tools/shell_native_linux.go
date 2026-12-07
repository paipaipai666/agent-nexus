//go:build linux

package tools

import (
	"os/exec"
	"path/filepath"
)

func runNative(command, workDir string, timeout int) (string, error) {
	workDir, err := filepath.Abs(workDir)
	if err != nil {
		return "", err
	}
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		bwrap, err = exec.LookPath("bubblewrap")
	}
	if err != nil {
		return "", shellUnavailable{message: "bubblewrap is not installed"}
	}
	result, err := runCommandEnv(bwrap, bubblewrapArgs(workDir, command), workDir, timeout, sandboxEnvironment(map[string]string{"HOME": "/workspace", "TMP": "/tmp", "TEMP": "/tmp", "TMPDIR": "/tmp", "AGENTNEXUS_SANDBOX": "bubblewrap"}))
	if err != nil {
		return "", err
	}
	return result, nil
}

func bubblewrapArgs(workDir, command string) []string {
	args := []string{
		"--unshare-all",
		"--die-with-parent",
		"--new-session",
	}
	for _, directory := range []string{"/usr", "/bin", "/sbin", "/lib", "/lib64", "/lib32", "/libx32", "/etc"} {
		args = append(args, "--ro-bind-try", directory, directory)
	}
	args = append(args,
		"--proc", "/proc",
		"--dev", "/dev",
		"--tmpfs", "/tmp",
		"--bind", workDir, "/workspace",
		"--chdir", "/workspace",
		"--setenv", "HOME", "/workspace",
		"--setenv", "TMPDIR", "/tmp",
		"--setenv", "TMP", "/tmp",
		"--setenv", "TEMP", "/tmp",
		"--setenv", "AGENTNEXUS_SANDBOX", "bubblewrap",
		"/bin/sh", "-lc", command,
	)
	return args
}
