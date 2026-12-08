package app

import (
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/tools"
)

func TestRuntimeUsesConfiguredSubagentConcurrency(t *testing.T) {
	cfg := config.Default()
	cfg.SubagentMaxConcurrent = 2
	if err := cfg.Finalize(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	runtime, err := NewRuntime(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	if got := cap(runtime.subagentSem); got != 2 {
		t.Fatalf("subagent semaphore capacity = %d, want 2", got)
	}
}

func TestCollaborationFlagControlsToolExposure(t *testing.T) {
	cfg := config.Default()
	cfg.SubagentCollaborationEnabled = false
	registry := tools.NewRegistry()
	registerSubagentTool(registry, &Runtime{Config: &cfg}, t.TempDir(), &Session{ID: "s"})
	names := registry.List()
	if len(names) != 1 || names[0] != "subagent_run" {
		t.Fatalf("tools with collaboration disabled = %v", names)
	}
	child := tools.NewRegistry()
	registerChildSubagentTools(child, &Runtime{Config: &cfg}, "sub_1")
	if names := child.List(); len(names) != 0 {
		t.Fatalf("child tools with collaboration disabled = %v", names)
	}

	cfg.SubagentCollaborationEnabled = true
	registry = tools.NewRegistry()
	registerSubagentTool(registry, &Runtime{Config: &cfg}, t.TempDir(), &Session{ID: "s"})
	names = registry.List()
	for _, want := range []string{"subagent_run", "subagent_start", "subagent_wait", "subagent_send"} {
		found := false
		for _, name := range names {
			if name == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing %s in %v", want, names)
		}
	}
	child = tools.NewRegistry()
	registerChildSubagentTools(child, &Runtime{Config: &cfg}, "sub_1")
	names = child.List()
	for _, want := range []string{"subagent_report", "subagent_ask"} {
		found := false
		for _, name := range names {
			if name == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing %s in %v", want, names)
		}
	}
}
