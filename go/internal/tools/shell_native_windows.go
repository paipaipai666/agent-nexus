//go:build windows

package tools

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	windowsDisableMaxPrivilege = 0x00000001
	windowsJobNetRateControl   = 0x00000001
	windowsJobNetMaxBandwidth  = 0x00000002
	sandboxTerminateGrace      = 2 * time.Second
)

type jobObjectNetRateControlInformation struct {
	MaxBandwidth uint64
	ControlFlags uint32
	DscpTag      byte
}

var (
	windowsCreateRestrictedToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")
	windowsNtResumeProcess       = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")
	windowsPreparedWorkspaces    sync.Map
)

func runNative(command, workDir string, timeout int) (string, error) {
	return runNativeWithTerminator(command, workDir, timeout, windows.TerminateJobObject)
}

func runNativeWithTerminator(command, workDir string, timeout int, terminate func(windows.Handle, uint32) error) (string, error) {
	workDir, err := filepath.Abs(workDir)
	if err != nil {
		return "", shellUnavailable{message: "resolve sandbox workspace: " + err.Error()}
	}
	tempDir := filepath.Join(workDir, ".agentnexus-sandbox-tmp")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		return "", shellUnavailable{message: "create sandbox temp: " + err.Error()}
	}
	appData := filepath.Join(tempDir, "appdata")
	localAppData := filepath.Join(tempDir, "localappdata")
	for _, directory := range []string{appData, localAppData} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			return "", shellUnavailable{message: "create sandbox profile: " + err.Error()}
		}
	}
	if err := prepareLowIntegrityWorkspace(workDir); err != nil {
		return "", shellUnavailable{message: err.Error()}
	}
	if err := prepareRestrictedWorkspace(workDir); err != nil {
		return "", shellUnavailable{message: err.Error()}
	}
	token, err := newRestrictedToken()
	if err != nil {
		return "", shellUnavailable{message: "create low-integrity token: " + err.Error()}
	}
	defer token.Close()
	job, err := newSandboxJob()
	if err != nil {
		return "", shellUnavailable{message: "create sandbox job: " + err.Error()}
	}
	defer windows.CloseHandle(job)

	cmd := localShellCommand(context.Background(), command)
	cmd.Dir = workDir
	cmd.Env = sandboxEnvironment(map[string]string{
		"HOME": workDir, "USERPROFILE": workDir,
		"APPDATA": appData, "LOCALAPPDATA": localAppData,
		"TMP": tempDir, "TEMP": tempDir, "AGENTNEXUS_SANDBOX": "windows-restricted-user",
	})
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.SysProcAttr.Token = syscall.Token(token)
	cmd.SysProcAttr.CreationFlags = windows.CREATE_SUSPENDED | windows.CREATE_UNICODE_ENVIRONMENT
	if err := cmd.Start(); err != nil {
		return "", shellUnavailable{message: "start sandbox process: " + err.Error()}
	}
	processHandle, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_SUSPEND_RESUME|windows.SYNCHRONIZE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		return "", shellUnavailable{message: "open sandbox process: " + err.Error()}
	}
	defer windows.CloseHandle(processHandle)
	if err := windows.AssignProcessToJobObject(job, processHandle); err != nil {
		_ = windows.TerminateProcess(processHandle, 1)
		_, _ = cmd.Process.Wait()
		return "", shellUnavailable{message: "assign sandbox job: " + err.Error()}
	}
	if err := resumeWindowsProcess(processHandle); err != nil {
		_ = terminate(job, 1)
		_, _ = cmd.Process.Wait()
		return "", shellUnavailable{message: err.Error()}
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(time.Duration(timeout) * time.Second)
	defer timer.Stop()
	select {
	case err := <-done:
		code := 0
		if err != nil {
			exitError, ok := err.(*exec.ExitError)
			if !ok {
				return "", err
			}
			code = exitError.ExitCode()
		}
		return formatShellOutput(stdout.String(), stderr.String(), code), nil
	case <-timer.C:
		_ = terminate(job, 1)
		select {
		case <-done:
		case <-time.After(sandboxTerminateGrace):
		}
		return fmt.Sprintf("错误: 命令超时 (>%d秒): %s", timeout, truncateRunes(command, 200)), nil
	}
}

func prepareRestrictedWorkspace(workDir string) error {
	key := strings.ToLower(filepath.Clean(workDir)) + "|users"
	if _, ok := windowsPreparedWorkspaces.Load(key); ok {
		return nil
	}
	icacls, err := exec.LookPath("icacls")
	if err != nil {
		return fmt.Errorf("icacls is not available")
	}
	output, err := exec.Command(icacls, workDir, "/grant", "*S-1-5-32-545:(OI)(CI)M", "/T", "/C", "/Q", "/L").CombinedOutput()
	if err != nil {
		return fmt.Errorf("grant sandbox access to workspace: %s", strings.TrimSpace(string(output)))
	}
	windowsPreparedWorkspaces.Store(key, struct{}{})
	return nil
}

func prepareLowIntegrityWorkspace(workDir string) error {
	key := strings.ToLower(filepath.Clean(workDir))
	if _, ok := windowsPreparedWorkspaces.Load(key); ok {
		return nil
	}
	icacls, err := exec.LookPath("icacls")
	if err != nil {
		return fmt.Errorf("icacls is not available")
	}
	output, err := exec.Command(icacls, workDir, "/setintegritylevel", "(OI)(CI)Low", "/T", "/C", "/Q", "/L").CombinedOutput()
	if err != nil {
		return fmt.Errorf("label sandbox workspace low integrity: %s", strings.TrimSpace(string(output)))
	}
	windowsPreparedWorkspaces.Store(key, struct{}{})
	return nil
}

func newRestrictedToken() (windows.Token, error) {
	var base windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_ADJUST_DEFAULT, &base); err != nil {
		return 0, fmt.Errorf("open process token: %w", err)
	}
	defer base.Close()
	return restrictedTokenFrom(base)
}

func restrictedTokenFrom(base windows.Token) (windows.Token, error) {
	user, err := base.GetTokenUser()
	if err != nil {
		return 0, fmt.Errorf("get token user: %w", err)
	}
	admins, _ := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	disabled := []windows.SIDAndAttributes{{Sid: user.User.Sid}}
	if admins != nil {
		disabled = append(disabled, windows.SIDAndAttributes{Sid: admins})
	}
	restrictions, err := inheritedRestrictions(base)
	if err != nil {
		return 0, fmt.Errorf("read restricted SIDs: %w", err)
	}
	var restricted windows.Token
	result, _, callErr := windowsCreateRestrictedToken.Call(
		uintptr(base),
		windowsDisableMaxPrivilege,
		uintptr(len(disabled)),
		uintptr(unsafe.Pointer(&disabled[0])),
		0, 0,
		uintptr(len(restrictions)), uintptr(unsafe.Pointer(unsafe.SliceData(restrictions))),
		uintptr(unsafe.Pointer(&restricted)),
	)
	runtime.KeepAlive(restrictions)
	runtime.KeepAlive(disabled)
	if result == 0 {
		if callErr == nil {
			return 0, fmt.Errorf("CreateRestrictedToken failed")
		}
		return 0, fmt.Errorf("CreateRestrictedToken: %w", callErr)
	}
	lowSID, err := windows.StringToSid("S-1-16-4096")
	if err != nil {
		restricted.Close()
		return 0, err
	}
	label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: lowSID, Attributes: windows.SE_GROUP_INTEGRITY}}
	if err := windows.SetTokenInformation(restricted, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size()); err != nil {
		restricted.Close()
		return 0, fmt.Errorf("set low integrity: %w", err)
	}
	return restricted, nil
}

func newSandboxJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE |
		windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION |
		windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	info.BasicLimitInformation.ActiveProcessLimit = 64
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	ui := windows.JOBOBJECT_BASIC_UI_RESTRICTIONS{UIRestrictionsClass: windows.JOB_OBJECT_UILIMIT_DESKTOP |
		windows.JOB_OBJECT_UILIMIT_DISPLAYSETTINGS |
		windows.JOB_OBJECT_UILIMIT_EXITWINDOWS |
		windows.JOB_OBJECT_UILIMIT_GLOBALATOMS |
		windows.JOB_OBJECT_UILIMIT_HANDLES |
		windows.JOB_OBJECT_UILIMIT_READCLIPBOARD |
		windows.JOB_OBJECT_UILIMIT_SYSTEMPARAMETERS |
		windows.JOB_OBJECT_UILIMIT_WRITECLIPBOARD}
	_, _ = windows.SetInformationJobObject(job, windows.JobObjectBasicUIRestrictions, uintptr(unsafe.Pointer(&ui)), uint32(unsafe.Sizeof(ui)))
	network := jobObjectNetRateControlInformation{MaxBandwidth: 1, ControlFlags: windowsJobNetRateControl | windowsJobNetMaxBandwidth}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectNetRateControlInformation, uintptr(unsafe.Pointer(&network)), uint32(unsafe.Sizeof(network))); err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func resumeWindowsProcess(handle windows.Handle) error {
	status, _, _ := windowsNtResumeProcess.Call(uintptr(handle))
	if status != 0 {
		return fmt.Errorf("resume sandbox process failed: 0x%x", status)
	}
	return nil
}

func inheritedRestrictions(token windows.Token) ([]windows.SIDAndAttributes, error) {
	var size uint32
	err := windows.GetTokenInformation(token, windows.TokenRestrictedSids, nil, 0, &size)
	if err == nil || size == 0 {
		return nil, fmt.Errorf("missing restricted SID information: %v", err)
	}
	if err != windows.ERROR_INSUFFICIENT_BUFFER {
		return nil, err
	}
	raw := make([]byte, size)
	if err := windows.GetTokenInformation(token, windows.TokenRestrictedSids, &raw[0], size, &size); err != nil {
		return nil, err
	}
	return restrictedSIDList(raw[:size])
}

func restrictedSIDList(raw []byte) ([]windows.SIDAndAttributes, error) {
	if len(raw) < 4 {
		return nil, fmt.Errorf("missing restricted SID count")
	}
	count := binary.LittleEndian.Uint32(raw)
	if count == 0 {
		return nil, nil
	}
	const start = int(unsafe.Offsetof(windows.Tokengroups{}.Groups))
	const itemSize = int(unsafe.Sizeof(windows.SIDAndAttributes{}))
	if len(raw) < start || count > uint32((len(raw)-start)/itemSize) {
		return nil, fmt.Errorf("truncated restricted SID list")
	}
	groups := unsafe.Slice((*windows.SIDAndAttributes)(unsafe.Pointer(&raw[start])), count)
	for i := range groups {
		groups[i].Attributes = 0
	}
	return groups, nil
}
