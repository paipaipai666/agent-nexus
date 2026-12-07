package app

import (
	"agentnexus/internal/observability"
	"fmt"
	"sync"
	"testing"

	"agentnexus/internal/tools"
)

// Ports tests/unit/test_observability_audit_log.py. The Python
// ThreadSafeAuditLog container is replaced by Runtime.Audit with
// RecordAudit/AuditSnapshot.

func TestRecordAuditAppendsPort(t *testing.T) {
	runtime := &Runtime{}
	if len(runtime.AuditSnapshot()) != 0 {
		t.Fatalf("expected empty audit log")
	}
	runtime.RecordAudit([]tools.AuditEntry{{ToolName: "test"}})
	if len(runtime.AuditSnapshot()) != 1 {
		t.Fatalf("expected one entry, got %+v", runtime.AuditSnapshot())
	}
	runtime.RecordAudit([]tools.AuditEntry{{ToolName: "test2"}})
	if len(runtime.AuditSnapshot()) != 2 {
		t.Fatalf("expected two entries, got %+v", runtime.AuditSnapshot())
	}
}

func TestAuditSnapshotReturnsCopyPort(t *testing.T) {
	runtime := &Runtime{}
	runtime.RecordAudit([]tools.AuditEntry{{ToolName: "a"}, {ToolName: "b"}})
	snapshot := runtime.AuditSnapshot()
	if len(snapshot) != 2 {
		t.Fatalf("snapshot %+v", snapshot)
	}
	runtime.RecordAudit([]tools.AuditEntry{{ToolName: "c"}})
	if len(snapshot) != 2 {
		t.Fatalf("snapshot mutated by later append: %+v", snapshot)
	}
	snapshot[0] = tools.AuditEntry{ToolName: "mutated"}
	if got := runtime.AuditSnapshot()[0].ToolName; got != "a" {
		t.Fatalf("snapshot shares backing array: %q", got)
	}
}

func TestRecordAuditConcurrentAppendsPort(t *testing.T) {
	runtime := &Runtime{}
	const threads = 8
	const perThread = 100
	var wait sync.WaitGroup
	for tid := range threads {
		wait.Add(1)
		go func(id int) {
			defer wait.Done()
			for index := range perThread {
				runtime.RecordAudit([]tools.AuditEntry{{ToolName: fmt.Sprintf("%d-%d", id, index)}})
			}
		}(tid)
	}
	wait.Wait()
	if got := len(runtime.AuditSnapshot()); got != threads*perThread {
		t.Fatalf("expected %d entries, got %d", threads*perThread, got)
	}
}

func TestRecordAuditTrimsToMaxPort(t *testing.T) {
	runtime := &Runtime{}
	for index := range 10001 {
		runtime.RecordAudit([]tools.AuditEntry{{ToolName: fmt.Sprintf("tool-%d", index)}})
	}
	snapshot := runtime.AuditSnapshot()
	if len(snapshot) != 10000 {
		t.Fatalf("expected trimmed history, got %d", len(snapshot))
	}
	if snapshot[0].ToolName != "tool-1" || snapshot[len(snapshot)-1].ToolName != "tool-10000" {
		t.Fatalf("trim window %q..%q", snapshot[0].ToolName, snapshot[len(snapshot)-1].ToolName)
	}
}

func TestThreadSafeAuditLogContainerPort(t *testing.T) {
	log := observability.NewAuditLog("")
	log.Append(map[string]any{"tool": "a"})
	log.Append(map[string]any{"tool": "b"})
	if log.Len() != 2 || log.Entry(1)["tool"] != "b" {
		t.Fatalf("len=%d entry=%v", log.Len(), log.Entry(1))
	}
	copy := log.Copy()
	copy = append(copy, map[string]any{"tool": "c"})
	if log.Len() != 2 || len(copy) != 3 {
		t.Fatal("copy not isolated")
	}
	log.Clear()
	if log.Len() != 0 {
		t.Fatal("clear failed")
	}
	observability.AppendAudit(map[string]any{"tool": "global"})
	found := false
	for _, entry := range observability.GetAuditLog() {
		if entry["tool"] == "global" {
			found = true
		}
	}
	if !found {
		t.Fatal("global audit log missing entry")
	}
}

func TestAuditGlobalLogPort(t *testing.T) {
	observability.AppendAudit(map[string]any{"tool": "global-test"})
	found := false
	for _, entry := range observability.GetAuditLog() {
		if entry["tool"] == "global-test" {
			found = true
		}
	}
	if !found {
		t.Fatal("global audit entry missing")
	}
}
