package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/config"
)

func portRuntimeConfig(t *testing.T, values map[string]any) *config.Config {
	t.Helper()
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	data := map[string]any{}
	for key, value := range values {
		data[key] = value
	}
	cfg, err := config.FromMap(data, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	return cfg
}

func TestPortRuntimeBuildAssemblesCoreServices(t *testing.T) {
	cfg := portRuntimeConfig(t, map[string]any{
		"llm_model_id": "port-model", "llm_base_url": "https://example.invalid/v1", "llm_api_key": "key",
	})
	runtime, err := NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	t.Cleanup(runtime.Close)

	if runtime.Config != cfg {
		t.Fatal("runtime did not retain the supplied config")
	}
	for name, present := range map[string]bool{
		"memory store": runtime.MemoryStore != nil,
		"catalog":      runtime.Catalog != nil,
		"rag":          runtime.RAG != nil,
		"wiki":         runtime.Wiki != nil,
		"skills":       runtime.Skills != nil,
		"mcp":          runtime.MCP != nil,
		"eval":         runtime.Eval != nil,
	} {
		if !present {
			t.Fatalf("%s service missing", name)
		}
	}
	if runtime.StartTime.IsZero() {
		t.Fatal("start time was not set")
	}

	session, err := runtime.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if !strings.HasPrefix(session.ID, "session_") {
		t.Fatalf("session id = %q", session.ID)
	}
	for name, present := range map[string]bool{
		"agent": session.Agent != nil, "toolkit": session.Toolkit != nil,
		"memory": session.Memory != nil, "version": session.Version != nil,
	} {
		if !present {
			t.Fatalf("session %s missing", name)
		}
	}
	if session.Agent.Client.Model != "port-model" {
		t.Fatalf("agent model = %q", session.Agent.Client.Model)
	}
}

func TestPortRuntimeConfigContracts(t *testing.T) {
	cfg := portRuntimeConfig(t, map[string]any{
		"model_thinking_effort": "high",
		"model_tool_calling":    false,
		"capabilities":          map[string]any{},
	})
	if cfg.ModelThinkingEffort != "high" {
		t.Fatalf("thinking effort = %q", cfg.ModelThinkingEffort)
	}
	if cfg.ModelToolCalling == nil || *cfg.ModelToolCalling {
		t.Fatalf("model_tool_calling = %v", cfg.ModelToolCalling)
	}
	for _, key := range []string{"mcp_servers", "plugins", "skills", "tools", "states"} {
		if _, ok := cfg.Capabilities[key].(map[string]any); !ok {
			t.Fatalf("capabilities[%q] = %#v, want normalized map", key, cfg.Capabilities[key])
		}
	}
}

func TestPortRuntimeBuildFailureClosesStartedResources(t *testing.T) {
	cfg := portRuntimeConfig(t, map[string]any{})
	cfg.MemoryDBPath = filepath.Join(filepath.Dir(cfg.MemoryDBPath), "failure.db")
	cfg.RAGCatalogDBPath = t.TempDir()

	if _, err := NewRuntime(cfg); err == nil {
		t.Fatal("runtime built with an unusable catalog path")
	}
	if err := os.Remove(cfg.MemoryDBPath); err != nil {
		t.Fatalf("memory database was left open after build failure: %v", err)
	}
}

func TestPortRuntimeBuildWritesNothingToStdout(t *testing.T) {
	cfg := portRuntimeConfig(t, map[string]any{})
	oldOut, oldErr := os.Stdout, os.Stderr
	outReader, outWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errReader, errWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outWriter, errWriter
	runtime, buildErr := NewRuntime(cfg)
	os.Stdout, os.Stderr = oldOut, oldErr
	outWriter.Close()
	errWriter.Close()
	stdout, _ := io.ReadAll(outReader)
	stderr, _ := io.ReadAll(errReader)
	outReader.Close()
	errReader.Close()
	if buildErr != nil {
		t.Fatalf("runtime: %v", buildErr)
	}
	t.Cleanup(runtime.Close)
	if string(stdout) != "" {
		t.Fatalf("stdout = %q", stdout)
	}
	if string(stderr) != "" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestPortCreateSessionContract(t *testing.T) {
	runtime := portAppRuntime(t, "https://example.invalid", "port-session")
	workspace := t.TempDir()

	first, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("first session: %v", err)
	}
	second, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("second session: %v", err)
	}
	if !strings.HasPrefix(first.ID, "session_") || !strings.HasPrefix(second.ID, "session_") {
		t.Fatalf("session ids = %q %q", first.ID, second.ID)
	}
	if first.ID == second.ID {
		t.Fatal("session ids are not unique")
	}

	profiled, err := runtime.CreateSession("", "expert", workspace)
	if err != nil {
		t.Fatalf("profiled session: %v", err)
	}
	if profiled.Profile != "expert" {
		t.Fatalf("profile = %q", profiled.Profile)
	}

	if _, err := runtime.CreateSession("missing/skill", "", workspace); err == nil || !strings.Contains(err.Error(), "Skill not found") {
		t.Fatalf("unknown skill error = %v", err)
	}
	if _, err := runtime.CreateSession("", "", filepath.Join(workspace, "missing-dir")); err == nil || !strings.Contains(err.Error(), "workspace not found") {
		t.Fatalf("missing workspace error = %v", err)
	}
	if _, ok := runtime.GetSession(first.ID); !ok {
		t.Fatal("created session not found")
	}
	if _, ok := runtime.GetSession("nonexistent"); ok {
		t.Fatal("unknown session reported found")
	}
	if snapshot := runtime.SessionsSnapshot(); len(snapshot) != 3 {
		t.Fatalf("sessions snapshot = %v", snapshot)
	}
}

func TestPortAppRuntimeMCPSessionContextProvider(t *testing.T) {
	cfg := portRuntimeConfig(t, map[string]any{
		"llm_model_id": "port-model", "llm_base_url": "https://example.invalid/v1", "llm_api_key": "key",
	})
	runtime, err := NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	session := portSession(t, runtime, t.TempDir())
	if session.Agent.MCPContextProvider == nil {
		t.Fatal("session agent has no live MCP context provider")
	}
	if got, want := session.Agent.MCPContextProvider(), runtime.MCP.AutoContext(); got != want {
		t.Fatalf("provider = %q want %q", got, want)
	}
}

func TestPortRuntimeRestoreSessionRoundTrip(t *testing.T) {
	cfg := portRuntimeConfig(t, map[string]any{
		"llm_model_id": "port-model", "llm_base_url": "https://example.invalid/v1", "llm_api_key": "key",
	})
	workspace := t.TempDir()
	first, err := NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	session, err := first.CreateSession("", "", workspace)
	if err != nil {
		first.Close()
		t.Fatalf("create session: %v", err)
	}
	sessionID, normalized := session.ID, session.Workspace
	first.Close()

	second, err := NewRuntime(cfg)
	if err != nil {
		t.Fatalf("second runtime: %v", err)
	}
	t.Cleanup(second.Close)
	restored, err := second.RestoreSession(sessionID, workspace)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.ID != sessionID || restored.Workspace != normalized {
		t.Fatalf("restored session = %q %q", restored.ID, restored.Workspace)
	}
	if restored.Agent == nil || restored.Version == nil || restored.Memory == nil {
		t.Fatal("restored session is missing services")
	}
}

func TestSubagentRecordsFilterBySession(t *testing.T) {
	runtime := &Runtime{subagents: map[string]map[string]any{
		"a": {"id": "a", "session_id": "s1", "status": "completed", "inbox": make(chan string)},
		"b": {"id": "b", "session_id": "s2", "status": "failed"},
	}}
	first := runtime.Subagents("s1")
	if len(first) != 1 || first[0]["id"] != "a" {
		t.Fatalf("s1 subagents = %v", first)
	}
	if _, leaked := first[0]["inbox"]; leaked {
		t.Fatal("internal inbox leaked")
	}
	if all := runtime.Subagents(""); len(all) != 2 {
		t.Fatalf("all subagents = %v", all)
	}
	if missing := runtime.Subagents("missing"); len(missing) != 0 {
		t.Fatalf("missing = %v", missing)
	}
}
