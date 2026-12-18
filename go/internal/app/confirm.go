package app

import (
	"sync"
	"time"

	"agentnexus/internal/tools"
)

type pendingConfirmation struct {
	ID        string
	RunID     string
	Summary   string
	ExpiresAt time.Time
	Channel   chan bool
}

var confirmationSequence struct {
	sync.Mutex
	value int
}

func nextConfirmationID() string {
	confirmationSequence.Lock()
	defer confirmationSequence.Unlock()
	confirmationSequence.value++
	return "confirm_" + time.Now().UTC().Format("20060102150405") + "_" + itoa(confirmationSequence.value)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func (r *Runtime) requestConfirmation(session *Session, summary string) tools.ApprovalDecision {
	session.mu.Lock()
	runID := session.lastRunID
	hasEmitter := session.emit != nil
	done := session.runDone
	session.mu.Unlock()
	if runID == "" || !hasEmitter {
		return tools.ApprovalMissing
	}
	const timeout = 120 * time.Second
	confirmation := &pendingConfirmation{
		ID: nextConfirmationID(), RunID: runID, Summary: summary, ExpiresAt: time.Now().Add(timeout), Channel: make(chan bool, 1),
	}
	r.confirmMu.Lock()
	r.confirmations[confirmation.ID] = confirmation
	r.confirmMu.Unlock()
	defer func() {
		r.confirmMu.Lock()
		delete(r.confirmations, confirmation.ID)
		r.confirmMu.Unlock()
	}()
	session.EmitEvent("confirm_request", map[string]any{
		"confirmation_id": confirmation.ID, "run_id": runID, "summary": summary,
		"timeout_sec": int(timeout / time.Second), "expires_at": confirmation.ExpiresAt.UnixMilli(),
	})
	select {
	case <-done:
		return tools.ApprovalCancelled
	case approved := <-confirmation.Channel:
		session.EmitEvent("confirm_result", map[string]any{
			"confirmation_id": confirmation.ID, "run_id": runID, "approved": approved,
			"status": map[bool]string{true: "accepted", false: "rejected"}[approved],
		})
		if approved {
			return tools.ApprovalAllowed
		}
		return tools.ApprovalDenied
	case <-time.After(time.Until(confirmation.ExpiresAt)):
		session.EmitEvent("confirm_timeout", map[string]any{
			"confirmation_id": confirmation.ID, "run_id": runID,
			"status": "timeout",
		})
		return tools.ApprovalTimedOut
	}
}

func (r *Runtime) ResolveConfirmation(confirmationID, runID string, approved bool) bool {
	r.confirmMu.Lock()
	defer r.confirmMu.Unlock()
	for id, confirmation := range r.confirmations {
		if confirmationID != "" && id != confirmationID {
			continue
		}
		if runID != "" && confirmation.RunID != runID {
			continue
		}
		if !time.Now().Before(confirmation.ExpiresAt) {
			continue
		}
		select {
		case confirmation.Channel <- approved:
			return true
		default:
			return false
		}
	}
	return false
}
