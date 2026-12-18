package tools

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestSessionAuditConcurrentChildrenShareOnlyHistory(t *testing.T) {
	parent := NewSessionRegistry()
	var group sync.WaitGroup
	for i := range 4 {
		child := parent.NewChildRegistry()
		name := fmt.Sprintf("child-%d", i)
		if err := child.Register(gateMeta(name), func(map[string]any) (any, error) { return "private-result", nil }); err != nil {
			t.Fatal(err)
		}
		if parent.Has(name) {
			t.Fatal("child registered a tool in the parent")
		}
		group.Go(func() {
			for n := range 60 {
				if _, err := child.Invoke(name, map[string]any{"path": "private-path"}, fmt.Sprint(n)); err != nil {
					t.Error(err)
				}
				last := parent.RecentAudit(name, 1)
				if len(last) != 1 || last[0].Caller != fmt.Sprint(n) || last[0].Params != "[REDACTED]" || last[0].ResultSummary != "[REDACTED]" {
					t.Errorf("wrong snapshot: %+v", last)
					return
				}
			}
		})
	}
	group.Wait()
	if len(parent.AuditLog()) != 240 {
		t.Fatal("missing child audit records")
	}
}

func TestRegistryAuditRetainsRecentCallsInOrder(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(gateMeta("probe"), func(map[string]any) (any, error) {
		return nil, fmt.Errorf("%s", strings.Repeat("界", 4096))
	}); err != nil {
		t.Fatal(err)
	}
	for i := range 521 {
		_, _ = r.Invoke("probe", map[string]any{"path": "x"}, fmt.Sprint(i))
	}
	entries := r.AuditLog()
	if len(entries) != 256 {
		t.Fatalf("retained %d entries, want 256", len(entries))
	}
	for i, entry := range entries {
		if entry.Caller != fmt.Sprint(265+i) || entry.Error == nil || len([]rune(*entry.Error)) > 300 {
			t.Fatalf("incorrect audit record %d: %s", i, entry.Caller)
		}
	}
	*entries[0].Error = "mutated"
	if *r.AuditLog()[0].Error == "mutated" {
		t.Fatal("snapshot exposed an internal pointer")
	}
}
