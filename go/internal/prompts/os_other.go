//go:build !windows

package prompts

import "runtime"

func osName() string {
	switch runtime.GOOS {
	case "darwin":
		return "Darwin"
	case "linux":
		return "Linux"
	default:
		return runtime.GOOS
	}
}

func osRelease() string {
	return runtime.GOARCH
}
