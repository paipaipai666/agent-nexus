package tools

import (
	"slices"
	"sync"
	"time"
)

const auditCapacity = 256

const hiddenAuditText = "[REDACTED]"

type auditHistory struct {
	mu           sync.Mutex
	metadataOnly bool
	entries      []AuditEntry
	next         int
}

func (h *auditHistory) record(entry AuditEntry, start time.Time, value any, err error) {
	entry.DurationMS = float64(time.Since(start).Microseconds()) / 1000
	entry.Timestamp = float64(time.Now().UnixNano()) / 1e9
	if err == nil {
		if h.metadataOnly {
			entry.ResultSummary = hiddenAuditText
		} else {
			entry.ResultSummary = summarizeResult(value)
		}
	} else if entry.Status != "blocked" {
		entry.Status = "error"
		text := hiddenAuditText
		if !h.metadataOnly {
			text = truncateRunes(err.Error(), 300)
		}
		entry.Error = &text
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.entries) < auditCapacity {
		h.entries = append(h.entries, entry)
	} else {
		h.entries[h.next] = entry
	}
	h.next = (h.next + 1) % auditCapacity
}

func (r *Registry) AuditLog() []AuditEntry {
	return r.RecentAudit("", auditCapacity)
}

func (r *Registry) RecentAudit(tool string, limit int) []AuditEntry {
	h := r.audit
	h.mu.Lock()
	defer h.mu.Unlock()
	limit = max(0, min(limit, len(h.entries)))
	entries := make([]AuditEntry, 0, limit)
	for i := 1; i <= len(h.entries) && len(entries) < limit; i++ {
		entry := h.entries[(h.next+auditCapacity-i)%auditCapacity]
		if tool != "" && entry.ToolName != tool {
			continue
		}
		if entry.Error != nil {
			text := *entry.Error
			entry.Error = &text
		}
		entries = append(entries, entry)
	}
	slices.Reverse(entries)
	return entries
}
