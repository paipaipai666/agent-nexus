//go:build !linux && !darwin && !windows

package tools

func runNative(command, workDir string, timeout int) (string, error) {
	return "", shellUnavailable{message: "native shell sandbox is not available on this platform"}
}
