package app

import (
	"errors"
	"strings"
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
	copy["execution_active"] = s.running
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

func (s *Session) RetrySave() (map[string]any, error) {
	s.mu.Lock()
	recovery := map[string]any{}
	for key, value := range s.lastRecovery {
		recovery[key] = value
	}
	s.mu.Unlock()
	if len(recovery) == 0 {
		return nil, errors.New("run_not_found")
	}
	if persisted, _ := recovery["persisted"].(bool); persisted {
		return recovery, nil
	}
	question, _ := recovery["question"].(string)
	answer, _ := recovery["answer"].(string)
	messages, _ := s.Version.AllMessages()
	if _, err := s.Version.Commit(question, answer, len(messages)); err != nil {
		recovery["persisted"] = false
		recovery["save_error"] = err.Error()
	} else {
		recovery["persisted"] = true
		recovery["save_error"] = ""
	}
	s.mu.Lock()
	s.lastRecovery = recovery
	s.mu.Unlock()
	return recovery, nil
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
