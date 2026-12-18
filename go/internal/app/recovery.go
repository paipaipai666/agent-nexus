package app

import (
	"errors"
	"strings"

	"agentnexus/internal/store"
)

func failureAdvice(detail string) (string, string) {
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "401") || strings.Contains(lower, "unauthorized") || strings.Contains(lower, "authentication"):
		return "provider_auth", "检查 LLM API Key 是否正确，然后重试。"
	case strings.Contains(lower, "404") || strings.Contains(lower, "model not found"):
		return "provider_model", "检查模型 ID 是否可用，然后重试。"
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline"):
		return "provider_timeout", "稍后重试，或降低单次任务规模。"
	case strings.Contains(lower, "rate limit") || strings.Contains(lower, "429"):
		return "provider_rate_limit", "等待额度恢复后重试。"
	default:
		return "", ""
	}
}

func ReplayFrame(sid string, event store.TimelineEvent) map[string]any {
	frame := cloneMap(event.Payload)
	kind := event.EventType
	if kind == "tool_start" || kind == "tool_done" {
		if kind == "tool_start" {
			kind = "tool_call"
		} else {
			kind = "tool_result"
		}
		if frame["tool_name"] == nil {
			frame["tool_name"] = frame["name"]
		}
		if frame["tool_call_id"] == nil {
			frame["tool_call_id"] = frame["id"]
		}
	}
	frame["type"], frame["run_id"], frame["session_id"], frame["seq"], frame["ts"] = kind, event.RunID, sid, event.Seq, event.TS
	return frame
}

func (s *Session) Recovery() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastRecovery == nil {
		return nil
	}
	copy := map[string]any{}
	for key, value := range s.lastRecovery {
		copy[key] = value
	}
	copy["execution_active"] = s.running && copy["status"] == "running"
	return copy
}

func (s *Session) SubmissionReceipt(clientMessageID string) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	receipt := s.submissions[clientMessageID]
	if receipt == nil {
		return nil
	}
	copy := map[string]any{}
	for key, value := range receipt {
		copy[key] = value
	}
	return copy
}

func recoveryCount(value any) int {
	switch n := value.(type) {
	case int:
		return n
	case float64:
		return int(n)
	default:
		return 0
	}
}

func (s *Session) saveTurn(rec map[string]any) {
	id, _ := rec["run_id"].(string)
	question, _ := rec["question"].(string)
	answer, _ := rec["answer"].(string)
	rec["persisted"], rec["save_error"] = true, ""
	err := s.Version.SaveTurn(question, answer, store.CompletedTurn{
		RunID: id, Recovery: rec, Steps: recoveryCount(rec["steps"]),
		InputTokens: recoveryCount(rec["input_tokens"]), OutputTokens: recoveryCount(rec["output_tokens"]),
	})
	if err != nil {
		rec["persisted"], rec["save_error"] = false, err.Error()
		if journalErr := s.Version.Store.RecordEvent(s.ID, id, -2, "run_recovery", rec, 0); journalErr != nil {
			rec["save_error"] = errors.Join(err, journalErr).Error()
		}
	}
}

func (s *Session) RetrySave() (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil, errBusy
	}
	if len(s.lastRecovery) == 0 {
		return nil, errors.New("run_not_found")
	}
	rec := cloneMap(s.lastRecovery)
	if rec["persisted"] != true {
		s.saveTurn(rec)
		s.lastRecovery = rec
		for _, receipt := range s.submissions {
			if receipt["run_id"] == rec["run_id"] {
				receipt["recovery"] = rec
			}
		}
	}
	return cloneMap(rec), nil
}

func (s *Session) restoreVisibleContext() error {
	data, err := s.Version.VisibleSnapshot(50)
	if err != nil {
		return err
	}
	if data == "" {
		s.Memory.ShortTerm.Clear()
		return nil
	}
	if !s.Memory.RestoreSnapshot(data) {
		return errors.New("invalid session snapshot")
	}
	return nil
}

func (s *Session) moveHead(move func() (map[string]any, error)) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil, ErrSessionRunning
	}
	cp, err := move()
	if err != nil || cp == nil {
		return cp, err
	}
	return cp, s.restoreVisibleContext()
}

func (s *Session) Undo() (map[string]any, error) { return s.moveHead(s.Version.Undo) }
func (s *Session) Redo() (map[string]any, error) { return s.moveHead(s.Version.Redo) }
func (s *Session) Jump(id string) (map[string]any, error) {
	return s.moveHead(func() (map[string]any, error) { return s.Version.Jump(id) })
}

func (s *Session) ResetHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return ErrSessionRunning
	}
	if err := s.Version.Reset(); err != nil {
		return err
	}
	s.Memory.ShortTerm.Clear()
	return nil
}

func (s *Session) TokenSnapshot() map[string]any {
	return map[string]any{"content": "", "cursor": 0}
}

func (r *Runtime) RunRecovery(runID string) map[string]any {
	r.mu.RLock()
	sessions := make([]*Session, 0, len(r.Sessions))
	for _, session := range r.Sessions {
		sessions = append(sessions, session)
	}
	r.mu.RUnlock()
	for _, session := range sessions {
		recovery := session.Recovery()
		if id, _ := recovery["run_id"].(string); id == runID {
			return recovery
		}
	}
	return r.MemoryStore.GetRunRecovery(runID)
}

func (r *Runtime) SessionByRunID(runID string) *Session {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, session := range r.Sessions {
		if session.CurrentRunID() == runID {
			return session
		}
	}
	return nil
}
