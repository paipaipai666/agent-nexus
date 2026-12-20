//go:build !windows

package main

import "os/exec"

func startChild(cmd *exec.Cmd) (func(), error) {
	return func() {}, cmd.Start()
}
