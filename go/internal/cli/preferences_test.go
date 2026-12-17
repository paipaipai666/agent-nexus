package cli

import (
	"strings"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/memory"
)

func TestMemoryAccessTUI(t *testing.T) {
	manager := &memory.Manager{}
	model := bubbleModel{session: &app.Session{Memory: manager}}
	for _, args := range [][]string{{"read", "off"}, {"write", "off"}, {"read", "on"}} {
		model.memoryCommand(args)
	}
	if !manager.CanRead() || manager.CanWrite() {
		t.Fatal("session controls did not apply independently")
	}
}

func TestManagePreferencesCLI(t *testing.T) {
	setHome(t)
	t.Chdir(t.TempDir())
	run := func(args ...string) string {
		t.Helper()
		out, err := runCLI(t, append([]string{"memory", "preferences"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run("set", "user", "reply.language", "默认中文")
	out := run("list")
	if !strings.Contains(out, "默认中文") {
		t.Fatal(out)
	}
	run("remove", "user", "reply.language", strings.Fields(out)[2])
	if strings.Contains(run("list"), "默认中文") {
		t.Fatal("still active")
	}
}
