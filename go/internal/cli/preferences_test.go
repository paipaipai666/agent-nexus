package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/memory"
)

func TestMemoryAccessTUI(t *testing.T) {
	manager := &memory.Manager{}
	model := bubbleModel{session: &app.Session{Memory: manager}}
	for _, command := range []string{"/memory read off", "/memory write off", "/memory read on"} {
		if output, handled := model.handleSlash(command); !handled || !strings.HasPrefix(output, "memory read=") {
			t.Fatalf("%s: %q, handled=%v", command, output, handled)
		}
	}
	if !manager.CanRead() || manager.CanWrite() {
		t.Fatal("session controls did not apply independently")
	}
}

func TestLineTUICommandsStayLocal(t *testing.T) {
	setHome(t)
	t.Chdir(t.TempDir())
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "unexpected model request", http.StatusBadRequest)
	}))
	defer provider.Close()
	t.Setenv("AGENTNEXUS_LLM_MODEL_ID", "test-model")
	t.Setenv("AGENTNEXUS_LLM_BASE_URL", provider.URL)
	withStdin(t, strings.Join([]string{
		"/memory\tread off", "/memory write off", "/memory reflect", "/memory read on", "/memory write on",
		"/memory reflect", "/memory read invalid", "/memory clear extra", "/memory delete -1", "/memory reflect invalid",
		"/memory unknown", "/memory", "/plan on", "/plan typo", "/plan", "/think high", "/effort", "/audit", "/resume", "/skill", "/exit",
	}, "\n"))
	out, err := runCLI(t, "tui")
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 0 {
		t.Fatalf("commands reached the model %d times: %s", requests.Load(), out)
	}
	for _, want := range []string{
		"memory read=false write=true", "memory read=false write=false", "memory is paused",
		"memory read=true write=false", "memory read=true write=true", "memories_reviewed:0",
		"usage: /memory read|write on|off", "usage: /memory clear", "usage: /memory delete ID",
		"usage: /memory reflect [days]", "no memories", "usage: /plan", "plan mode true", "thinking effort high",
		"no audit records", "usage: /resume ID", "usage: /skill ID",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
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
