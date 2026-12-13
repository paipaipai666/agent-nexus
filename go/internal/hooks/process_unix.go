//go:build !windows

package hooks

import (
	"os/exec"
	"syscall"
)

func startHookProcess(command *exec.Cmd) (func(), func(), error) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		return nil, nil, err
	}
	stop := func() {
		if err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL); err != nil {
			_ = command.Process.Kill()
		}
	}
	return stop, func() {}, nil
}
