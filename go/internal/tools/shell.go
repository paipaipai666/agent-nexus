package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"agentnexus/internal/config"
)

var commonBlacklist = []string{
	`shutdown\s+(-s|-h|-r\s+now)`,
	`reboot`,
	`logoff`,
	`rm\s+-rf\s+/`,
	`(?:powershell(?:\.exe)?|pwsh)\s+.*(?:-|/)(?:e|enc|encodedcommand)\b`,
}

var windowsBlacklist = []string{
	`format\s+[A-Za-z]:`,
	`del\s+/[fqs]\s+[A-Za-z]:`,
	`rmdir\s+/s\s+[A-Za-z]:`,
	`diskpart`,
	`bcdedit`,
	`reg\s+(add|delete)\s+/f`,
	`icacls\s+[A-Za-z]:\\`,
	`takeown\s+/f\s+[A-Za-z]:\\`,
	`wmic\s+path\s+Win32_Product\s+where.*call\s+uninstall`,
}

var unixBlacklist = []string{
	`rm\s+-rf\s+/`,
	`mkfs`,
	`dd\s+if=`,
	`>>\s*/dev/sd`,
	`>\s*/dev/sd`,
	`chmod\s+777\s+/`,
	`:\s*\(\s*\)\s*\{\s*:\s*\|:`,
	`curl.*\|.*sh`,
	`wget.*\|.*sh`,
	`ssh\s+.*root@`,
}

var compiledBlacklist []*regexp.Regexp
var builtinPatterns []string

func init() {
	builtinPatterns = append([]string{}, commonBlacklist...)
	if runtime.GOOS == "windows" {
		builtinPatterns = append(builtinPatterns, windowsBlacklist...)
	} else {
		builtinPatterns = append(builtinPatterns, unixBlacklist...)
	}
	for _, pattern := range builtinPatterns {
		compiledBlacklist = append(compiledBlacklist, regexp.MustCompile(pattern))
	}
}

type shellUnavailable struct {
	message string
}

func (e shellUnavailable) Error() string { return e.message }

func (t *Toolkit) checkBlacklist(command string) string {
	normalized := strings.ToLower(norm.NFKC.String(command))
	for index, compiled := range compiledBlacklist {
		if compiled.MatchString(normalized) {
			return fmt.Sprintf("[blocked] 命令已被安全策略拦截: 匹配危险模式 '%s'", builtinPatterns[index])
		}
	}
	for _, pattern := range t.Config.ShellBlacklist {
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			continue
		}
		if compiled.MatchString(normalized) {
			return fmt.Sprintf("[blocked] 命令已被安全策略拦截: 匹配危险模式 '%s'", pattern)
		}
	}
	return ""
}

func (t *Toolkit) CheckBlacklist(command string) string {
	return t.checkBlacklist(command)
}

func (t *Toolkit) ShellExec(params map[string]any) (any, error) {
	command, _ := params["command"].(string)
	cwd, _ := params["cwd"].(string)
	timeout := intParam(params, "timeout", 30)
	if !t.Config.ShellEnabled {
		return "错误: Shell 执行功能已在配置中禁用 (shell_enabled=false)", nil
	}
	if blocked := t.checkBlacklist(command); blocked != "" {
		return blocked, nil
	}
	workDir := t.Workspace
	if cwd != "" {
		resolved, err := t.ResolvePath(cwd)
		if err != nil {
			return nil, err
		}
		workDir = resolved
	} else {
		resolved, err := t.ResolvePath(".")
		if err != nil {
			return nil, err
		}
		workDir = resolved
	}
	timeoutSec := timeout
	if timeoutSec <= 0 {
		timeoutSec = t.Config.ShellTimeout
	}
	backend := t.Config.ShellExecutionBackend
	result := ""
	switch backend {
	case "disabled":
		result = "[blocked] Shell execution is disabled by shell_execution_backend=disabled."
	case "local_unsafe":
		result = runLocally(command, workDir, timeoutSec)
	case "docker":
		value, err := runDocker(command, workDir, timeoutSec, t.Config)
		if err != nil {
			result = shellUnavailableMessage([]string{"docker: " + err.Error()})
		} else {
			result = value
		}
	case "native":
		value, err := runNative(command, workDir, timeoutSec)
		if err != nil {
			result = shellUnavailableMessage([]string{"native: " + err.Error()})
		} else {
			result = value
		}
	case "auto", "":
		value, err := runNative(command, workDir, timeoutSec)
		if err == nil {
			result = value
			break
		}
		failures := []string{"native: " + err.Error()}
		value, dockerErr := runDocker(command, workDir, timeoutSec, t.Config)
		if dockerErr == nil {
			result = value
			break
		}
		failures = append(failures, "docker: "+dockerErr.Error())
		result = runLocallyWithWarning(command, workDir, timeoutSec, failures)
	default:
		result = shellUnavailableMessage([]string{backend + ": unsupported backend"})
	}
	return result, nil
}

func runDocker(command, workDir string, timeout int, cfg *config.Config) (string, error) {
	docker, err := exec.LookPath("docker")
	if err != nil {
		return "", shellUnavailable{message: "Docker CLI is not installed or not on PATH"}
	}
	checkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	check := exec.CommandContext(checkCtx, docker, "info")
	if output, err := check.CombinedOutput(); err != nil {
		return "", shellUnavailable{message: fmt.Sprintf("docker daemon unavailable: %s", strings.TrimSpace(string(output)))}
	}
	image := cfg.ShellExecutionDockerImage
	if image == "" {
		image = "python:3.11-slim"
	}
	memory := cfg.ShellExecutionMemoryMB
	if memory <= 0 {
		memory = 256
	}
	args := []string{
		"run", "--rm", "--network", "none", "--cpus", "1", "--memory", fmt.Sprintf("%dm", memory),
		"--pids-limit", "64", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
	}
	if runtime.GOOS != "windows" {
		args = append(args, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
	}
	args = append(args, "-v", workDir+":/workspace", "-w", "/workspace", image, "sh", "-lc", command)
	return runCommand(docker, args, workDir, timeout)
}

func runLocally(command, workDir string, timeout int) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	result, err := runPreparedCommand(ctx, localShellCommand(ctx, command), workDir)
	if err != nil {
		if _, isTimeout := err.(timeoutError); isTimeout {
			return fmt.Sprintf("错误: 命令超时 (>%d秒): %s", timeout, truncateRunes(command, 200))
		}
		if _, isMissing := err.(missingInterpreter); isMissing {
			return fmt.Sprintf("错误: 命令解释器未找到。当前系统: %s。请检查命令是否正确。", runtime.GOOS)
		}
		return fmt.Sprintf("错误: 命令执行失败: %v", err)
	}
	return result
}

func runLocallyWithWarning(command, workDir string, timeout int, failures []string) string {
	lines := make([]string, 0, len(failures))
	for _, item := range failures {
		lines = append(lines, "- "+item)
	}
	warning := "[warning] Safe shell execution sandboxes are unavailable; falling back to unsafe local shell execution.\n" +
		strings.Join(lines, "\n") + "\nOnly run commands you trust in this mode."
	result := runLocally(command, workDir, timeout)
	if result != "" {
		return warning + "\n" + result
	}
	return warning
}

type timeoutError struct{}
type missingInterpreter struct{}

func (timeoutError) Error() string       { return "timeout" }
func (missingInterpreter) Error() string { return "missing interpreter" }

func runCommand(name string, args []string, workDir string, timeout int) (string, error) {
	return runCommandEnv(name, args, workDir, timeout, nil)
}

func runCommandEnv(name string, args []string, workDir string, timeout int, environment []string) (string, error) {
	if _, err := exec.LookPath(name); err != nil {
		return "", missingInterpreter{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if environment != nil {
		cmd.Env = environment
	}
	return runPreparedCommand(ctx, cmd, workDir)
}

func runPreparedCommand(ctx context.Context, cmd *exec.Cmd, workDir string) (string, error) {
	cmd.Dir = workDir
	configureProcess(cmd)
	cmd.Cancel = func() error { return terminateProcessTree(cmd) }
	cmd.WaitDelay = 2 * time.Second
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if _, err := exec.LookPath(cmd.Path); err != nil {
		return "", missingInterpreter{}
	}
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return "", timeoutError{}
	}
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		return "", err
	}
	return formatShellOutput(stdout.String(), stderr.String(), code), nil
}

func formatShellOutput(stdout, stderr string, code int) string {
	parts := []string{}
	if text := trimRightSpace(stdout); text != "" {
		parts = append(parts, "[stdout]\n"+text)
	}
	if text := trimRightSpace(stderr); text != "" {
		parts = append(parts, "[stderr]\n"+text)
	}
	if len(parts) == 0 {
		parts = append(parts, "[执行完成，无输出]")
	}
	parts = append(parts, fmt.Sprintf("exit_code: %d", code))
	return strings.Join(parts, "\n")
}

func shellUnavailableMessage(failures []string) string {
	lines := make([]string, 0, len(failures))
	for _, item := range failures {
		lines = append(lines, "- "+item)
	}
	return "[blocked] No safe shell execution sandbox is available.\n" + strings.Join(lines, "\n") +
		"\nUse shell_execution_backend=auto for warned local fallback, or install an OS sandbox/Docker."
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if limit <= 0 || len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func ShellOSInfo() string {
	return runtime.GOOS + " (" + runtime.GOARCH + ")"
}

var _ = filepath.Separator
