package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func HomeDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("AGENTNEXUS_HOME")); override != "" {
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".agentnexus"), nil
}

func ConfigDir() (string, error) {
	dir, err := HomeDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func ConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yaml"), nil
}

func DefaultPaths(dir string) map[string]string {
	return map[string]string{
		"memory_db_path": filepath.Join(dir, "memory.db"),
		"traces_dir":     filepath.Join(dir, "traces"),
	}
}

func restrictiveMode() os.FileMode {
	if runtime.GOOS == "windows" {
		return 0o400
	}
	return 0o600
}
