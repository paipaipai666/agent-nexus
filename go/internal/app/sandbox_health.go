package app

import (
	"os/exec"
	"runtime"

	"agentnexus/internal/config"
)

func shellSandboxHealth(cfg *config.Config) map[string]any {
	backend := cfg.ShellExecutionBackend
	switch backend {
	case "disabled":
		return map[string]any{"status": "ok", "backend": "disabled"}
	case "local_unsafe":
		return map[string]any{"status": "degraded", "backend": "local_unsafe", "detail": "shell runs without a sandbox"}
	case "docker":
		return dockerSandboxHealth()
	}
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("bwrap"); err == nil {
			return map[string]any{"status": "ok", "backend": "bubblewrap"}
		}
		if _, err := exec.LookPath("bubblewrap"); err == nil {
			return map[string]any{"status": "ok", "backend": "bubblewrap"}
		}
		return map[string]any{"status": "degraded", "backend": "bubblewrap", "detail": "bubblewrap is not installed"}
	}
	if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath("sandbox-exec"); err == nil {
			return map[string]any{"status": "ok", "backend": "seatbelt"}
		}
		return map[string]any{"status": "degraded", "backend": "seatbelt", "detail": "sandbox-exec is not available"}
	}
	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("icacls"); err == nil {
			return map[string]any{"status": "ok", "backend": "restricted-token", "detail": "write and privilege isolation; network throttled; no read isolation"}
		}
		return map[string]any{"status": "degraded", "backend": "restricted-token", "detail": "icacls is not available"}
	}
	return map[string]any{"status": "degraded", "backend": "unsupported", "detail": runtime.GOOS}
}

func dockerSandboxHealth() map[string]any {
	if _, err := exec.LookPath("docker"); err != nil {
		return map[string]any{"status": "degraded", "backend": "docker", "detail": "docker CLI is not installed"}
	}
	return map[string]any{"status": "ok", "backend": "docker", "detail": "network disabled with --network none"}
}
