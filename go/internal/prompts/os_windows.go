//go:build windows

package prompts

import (
	"golang.org/x/sys/windows"
)

func osName() string { return "Windows" }

func osRelease() string {
	info := windows.RtlGetVersion()
	if info == nil {
		return "10"
	}
	if info.MajorVersion >= 10 && info.BuildNumber >= 22000 {
		return "11"
	}
	if info.MajorVersion >= 10 {
		return "10"
	}
	return "10"
}
