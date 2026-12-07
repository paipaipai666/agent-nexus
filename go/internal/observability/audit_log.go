package observability

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type ThreadSafeAuditLog struct {
	mu         sync.RWMutex
	entries    []map[string]any
	persistDir string
}

func NewAuditLog(persistDir string) *ThreadSafeAuditLog {
	if persistDir != "" {
		_ = os.MkdirAll(persistDir, 0o755)
	}
	return &ThreadSafeAuditLog{persistDir: persistDir}
}

func (l *ThreadSafeAuditLog) Append(entry map[string]any) {
	if entry == nil {
		return
	}
	l.mu.Lock()
	l.entries = append(l.entries, entry)
	directory := l.persistDir
	l.mu.Unlock()
	if directory == "" {
		return
	}
	path := filepath.Join(directory, "audit_"+time.Now().Format("2006-01-02")+".jsonl")
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(raw, '\n'))
}

func (l *ThreadSafeAuditLog) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
}

func (l *ThreadSafeAuditLog) Copy() []map[string]any {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]map[string]any(nil), l.entries...)
}

func (l *ThreadSafeAuditLog) Len() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.entries)
}

func (l *ThreadSafeAuditLog) Entry(index int) map[string]any {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if index < 0 || index >= len(l.entries) {
		return nil
	}
	return l.entries[index]
}

var globalAuditLog = NewAuditLog("")

func GetAuditLog() []map[string]any { return globalAuditLog.Copy() }

func AppendAudit(entry map[string]any) { globalAuditLog.Append(entry) }
