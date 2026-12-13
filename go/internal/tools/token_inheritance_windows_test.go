package tools

import (
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestSandboxWithRestrictedParent(t *testing.T) {
	base := windows.GetCurrentProcessToken()
	if len(tokenRestrictions(t, base)) != 0 {
		var handle windows.Token
		if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_ADJUST_DEFAULT, &handle); err != nil {
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				t.Skipf("restricted process cannot open its own token: %v", err)
			}
			t.Fatal(err)
		}
		defer handle.Close()
		verifyRestrictedChild(t, handle)
		return
	}
	var handle windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY, &handle); err != nil {
		t.Fatal(err)
	}
	base = handle
	defer base.Close()
	user, err := base.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	ids := []windows.SIDAndAttributes{{Sid: user.User.Sid}}
	for _, kind := range []windows.WELL_KNOWN_SID_TYPE{windows.WinWorldSid, windows.WinAuthenticatedUserSid, windows.WinBuiltinUsersSid, windows.WinLocalSid} {
		id, err := windows.CreateWellKnownSid(kind)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, windows.SIDAndAttributes{Sid: id})
	}
	var parent windows.Token
	result, _, err := windowsCreateRestrictedToken.Call(uintptr(base), 0, 0, 0, 0, 0,
		uintptr(len(ids)), uintptr(unsafe.Pointer(&ids[0])), uintptr(unsafe.Pointer(&parent)))
	runtime.KeepAlive(ids)
	if result == 0 {
		t.Fatal(err)
	}
	defer parent.Close()
	if len(tokenRestrictions(t, parent)) != len(ids) {
		t.Fatal("incomplete parent fixture")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.v", "-test.run=^TestSandboxWithRestrictedParent$")
	cmd.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(parent), HideWindow: true}
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}

func TestRestrictedTokenPreservesParentRestrictionsAndLowIntegrity(t *testing.T) {
	var base windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_ADJUST_DEFAULT, &base); err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	verifyRestrictedChild(t, base)
}

func tokenInfo(t *testing.T, tok windows.Token, kind uint32) []byte {
	t.Helper()
	var size uint32
	err := windows.GetTokenInformation(tok, kind, nil, 0, &size)
	if err != windows.ERROR_INSUFFICIENT_BUFFER {
		t.Fatal(err)
	}
	raw := make([]byte, size)
	if err := windows.GetTokenInformation(tok, kind, &raw[0], size, &size); err != nil {
		t.Fatal(err)
	}
	return raw
}

func tokenRestrictions(t *testing.T, tok windows.Token) map[string]bool {
	t.Helper()
	raw := tokenInfo(t, tok, windows.TokenRestrictedSids)
	ids := map[string]bool{}
	count := binary.LittleEndian.Uint32(raw)
	if count == 0 {
		return ids
	}
	group := (*windows.Tokengroups)(unsafe.Pointer(&raw[0]))
	for _, a := range unsafe.Slice(&group.Groups[0], count) {
		ids[a.Sid.String()] = true
	}
	runtime.KeepAlive(raw)
	return ids
}

func TestRestrictedSIDListBounds(t *testing.T) {
	if ids, err := restrictedSIDList(make([]byte, 4)); err != nil || len(ids) != 0 {
		t.Fatalf("empty list: %v, %v", ids, err)
	}
	for _, raw := range [][]byte{nil, {1}, {1, 0, 0, 0}, {255, 255, 255, 255, 0, 0, 0, 0}} {
		if _, err := restrictedSIDList(raw); err == nil {
			t.Fatalf("accepted malformed group information of length %d", len(raw))
		}
	}
}

func verifyRestrictedChild(t *testing.T, base windows.Token) {
	t.Helper()
	token, err := restrictedTokenFrom(base)
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	parent, child := tokenRestrictions(t, base), tokenRestrictions(t, token)
	if len(parent) != len(child) {
		t.Fatal("restriction count changed")
	}
	for sid := range parent {
		if !child[sid] {
			t.Fatal("missing restriction")
		}
	}
	raw := tokenInfo(t, token, windows.TokenIntegrityLevel)
	label := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&raw[0]))
	if label.Label.Sid.String() != "S-1-16-4096" {
		t.Fatal("expected low integrity")
	}
	runtime.KeepAlive(raw)
	user, err := token.GetTokenUser()
	if err != nil || user.User.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY == 0 {
		t.Fatal("user is not deny-only", err)
	}
	t.Logf("parent=%d child=%d low_integrity=true deny_only=true", len(parent), len(child))
}
