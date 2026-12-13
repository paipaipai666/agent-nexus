package app

import (
	"context"
	"errors"
	"time"

	"agentnexus/internal/store"
)

type turnAdmission struct {
	id       string
	images   []map[string]any
	paths    []string
	note     string
	previous map[string]any
}

type RunCompletion struct {
	ready    chan struct{}
	recovery map[string]any
}

func (s *Session) ActiveCompletion(id string) *RunCompletion {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" || id != s.lastRunID {
		return nil
	}
	return s.completion
}

func (c *RunCompletion) Wait(ctx context.Context) map[string]any {
	select {
	case <-ctx.Done():
		return nil
	case <-c.ready:
		return cloneMap(c.recovery)
	}
}

func (s *Session) admitTurn(ctx context.Context, cancel context.CancelFunc, question, key, id string, attachments []map[string]any, emit EventEmitter) (turnAdmission, error) {
	a := turnAdmission{id: id}
	if s.runtime != nil {
		s.runtime.lifecycle.RLock()
		defer s.runtime.lifecycle.RUnlock()
		if s.runtime.closed {
			return a, errors.New("runtime is closed")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.removed {
		return a, errors.New("session is no longer active")
	}
	if err := ctx.Err(); err != nil {
		return a, err
	}
	if key != "" {
		prior, err := s.Version.Store.MatchSubmission(s.ID, key, question, attachments)
		if err != nil {
			return a, err
		}
		if prior != "" {
			return s.priorTurn(prior, key, question)
		}
	}
	if s.running {
		return a, errBusy
	}
	vision := s.Agent != nil && s.Agent.Client != nil && s.Agent.Client.Caps.SupportsVision
	var err error
	a.images, a.paths, a.note, err = prepareAttachments(attachments, vision)
	if err != nil {
		return a, err
	}
	if key != "" {
		claimed, created, err := s.ClaimSubmission(key, question, attachments)
		if err != nil {
			return a, err
		}
		if !created {
			return s.priorTurn(claimed, key, question)
		}
		a.id = claimed
	}
	if a.id == "" {
		a.id = "run_" + randomRunID()
	}
	s.lastRecovery = map[string]any{
		"session_id": s.ID, "run_id": a.id, "question": question, "answer": "", "status": "running",
		"execution_active": true, "persisted": false, "started": true,
	}
	if key != "" {
		s.submissions = map[string]map[string]any{key: {
			"run_id": a.id, "session_id": s.ID, "client_message_id": key, "question": question,
			"status": "running", "received_at": time.Now().UTC().Format(time.RFC3339),
			"recovery": s.lastRecovery,
		}}
	}
	s.running, s.lastRunID, s.cancel, s.emit, s.runDone = true, a.id, cancel, emit, ctx.Done()
	s.completion = &RunCompletion{ready: make(chan struct{})}
	return a, nil
}

func (s *Session) priorTurn(id, key, question string) (turnAdmission, error) {
	a := turnAdmission{id: id}
	if receipt := s.submissions[key]; receipt != nil {
		if current, ok := receipt["recovery"].(map[string]any); ok {
			a.previous = cloneMap(current)
			return a, nil
		}
	}
	prior, err := s.Version.Store.SessionRunRecovery(s.ID, id)
	if err != nil {
		return a, err
	}
	if prior == nil {
		prior = UnfinishedSubmission(s.ID, id, question)
	}
	a.previous = prior
	return a, nil
}

func UnfinishedSubmission(sid, id, question string) map[string]any {
	return map[string]any{"run_id": id, "session_id": sid, "question": question, "status": "interrupted", "answer": "", "reason": "server_restarted", "detail": "", "journal": []string{}, "persisted": false, "save_error": "", "started": false, "execution_active": false, "failure_code": "", "next_action": "请确认上次操作的结果后再发起新任务。"}
}

var errBusy = errors.New("此会话仍在执行任务，请先停止任务或等待完成")

func rejection(err error) TurnResult {
	result := TurnResult{Status: "failed", Code: "submission_failed", Error: err.Error()}
	if errors.Is(err, errBusy) {
		result.Status = "busy"
		result.Code = "busy"
	}
	if errors.Is(err, store.ErrSubmissionConflict) {
		result.Code = "submission_conflict"
	}
	return result
}
