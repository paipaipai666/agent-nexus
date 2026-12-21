package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"
)

var skippedEventTypes = map[string]struct{}{"stream_token": {}, "stream_reasoning": {}}

type TimelineEvent struct {
	ID        int64          `json:"id"`
	RunID     string         `json:"run_id"`
	Seq       int64          `json:"seq"`
	TS        float64        `json:"ts"`
	EventType string         `json:"event_type"`
	StepID    int            `json:"step_id"`
	Payload   map[string]any `json:"payload"`
}

func SubmissionRunID(sessionID, clientMessageID string) string {
	raw, _ := json.Marshal([]string{sessionID, clientMessageID})
	sum := sha256.Sum256(raw)
	return "run_" + hex.EncodeToString(sum[:])[:24]
}

func (s *MemoryStore) RecordEvent(sessionID, runID string, seq int64, eventType string, payload map[string]any, stepID int) error {
	if sessionID == "" {
		return nil
	}
	if _, skip := skippedEventTypes[eventType]; skip {
		return nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`INSERT OR IGNORE INTO session_events
		(session_id, run_id, seq, ts, event_type, step_id, payload) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		sessionID, runID, seq, float64(time.Now().UnixNano())/1e9, eventType, stepID, string(raw))
	return err
}

func (s *MemoryStore) RecordSnapshot(sessionID, runID string, stepID int, messages []map[string]any) error {
	charCount := 0
	for _, message := range messages {
		if chars, ok := message["private_chars"].(int); ok {
			charCount += chars
			continue
		}
		if content, ok := message["content"].(string); ok {
			charCount += len([]rune(content))
		}
	}
	raw, err := json.Marshal(messages)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`INSERT OR REPLACE INTO context_snapshots
		(session_id, run_id, step_id, ts, message_count, char_count, messages) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		sessionID, runID, stepID, float64(time.Now().UnixNano())/1e9, len(messages), charCount, string(raw))
	return err
}

func (s *MemoryStore) ListEvents(sessionID string, afterID int64, limit int) ([]TimelineEvent, error) {
	return s.listEvents(sessionID, "", afterID, limit)
}

func (s *MemoryStore) ListRunEvents(sessionID, runID string, afterID int64, limit int) ([]TimelineEvent, error) {
	return s.listEvents(sessionID, runID, afterID, limit)
}

func (s *MemoryStore) listEvents(sessionID, runID string, afterID int64, limit int) ([]TimelineEvent, error) {
	query := `SELECT id, run_id, seq, ts, event_type, step_id, payload
		FROM session_events WHERE session_id = ? AND id > ?
		AND event_type NOT IN ('submission_received', 'run_recovery', 'model_metrics')`
	args := []any{sessionID, afterID}
	if runID != "" {
		query += " AND run_id = ?"
		args = append(args, runID)
	}
	if runID == "" {
		query += " AND run_id NOT GLOB 'child_*'"
	}
	return s.readEvents(query+" ORDER BY id LIMIT ?", append(args, limit)...)
}
func (s *MemoryStore) ResumeEvents(sessionID, runID string, after int64, limit int) ([]TimelineEvent, error) {
	return s.readEvents(`SELECT id,run_id,seq,ts,event_type,step_id,payload FROM session_events
 WHERE session_id=? AND run_id=? AND seq>? AND event_type NOT IN ('submission_received','run_recovery','model_metrics') ORDER BY seq LIMIT ?`, sessionID, runID, after, limit)
}

func (s *MemoryStore) readEvents(query string, args ...any) ([]TimelineEvent, error) {
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []TimelineEvent{}
	for rows.Next() {
		var event TimelineEvent
		var payload string
		if err := rows.Scan(&event.ID, &event.RunID, &event.Seq, &event.TS, &event.EventType, &event.StepID, &payload); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(payload), &event.Payload); err != nil {
			event.Payload = map[string]any{}
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *MemoryStore) GetSnapshot(sessionID, runID string, stepID int) (map[string]any, error) {
	var ts float64
	var messageCount, charCount int
	var messages string
	err := s.DB.QueryRow(`SELECT ts, message_count, char_count, messages FROM context_snapshots
		WHERE session_id = ? AND run_id = ? AND step_id = ?`, sessionID, runID, stepID).
		Scan(&ts, &messageCount, &charCount, &messages)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var decoded []any
	if err := json.Unmarshal([]byte(messages), &decoded); err != nil {
		decoded = []any{}
	}
	return map[string]any{
		"ts": ts, "message_count": messageCount, "char_count": charCount, "messages": decoded,
	}, nil
}

func (s *MemoryStore) LatestRunID(sessionID string) (string, error) {
	var runID string
	err := s.DB.QueryRow("SELECT run_id FROM session_events WHERE session_id = ? AND run_id NOT GLOB 'child_*' ORDER BY id DESC LIMIT 1", sessionID).Scan(&runID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return runID, err
}

func (s *MemoryStore) MatchSubmission(sid, key, question string, attachments []map[string]any) (string, error) {
	stored, err := s.GetSubmission(sid, key)
	if err != nil || stored == nil {
		return "", err
	}
	if attachments == nil {
		attachments = []map[string]any{}
	}
	if stored["question"] != question || !equalJSON(stored["attachments"], attachments) {
		return "", ErrSubmissionConflict
	}
	return SubmissionRunID(sid, key), nil
}

func (s *MemoryStore) SessionRunRecovery(sid, id string) (map[string]any, error) {
	var data []byte
	err := s.DB.QueryRow("SELECT payload FROM session_events WHERE session_id=? AND run_id=? AND seq=-2 AND event_type='run_recovery'", sid, id).Scan(&data)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var recovery map[string]any
	err = json.Unmarshal(data, &recovery)
	return recovery, err
}

func (s *MemoryStore) ClaimSubmission(sessionID, clientMessageID, content string, attachments []any) (string, bool, error) {
	runID := SubmissionRunID(sessionID, clientMessageID)
	payload := map[string]any{
		"client_message_id": clientMessageID,
		"question":          content,
		"attachments":       attachments,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", false, err
	}
	result, err := s.DB.Exec(`INSERT OR IGNORE INTO session_events
		(session_id, run_id, seq, ts, event_type, payload) VALUES (?, ?, -1, ?, 'submission_received', ?)`,
		sessionID, runID, float64(time.Now().UnixNano())/1e9, string(raw))
	if err != nil {
		return "", false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return "", false, err
	}
	if affected == 1 {
		return runID, true, nil
	}
	var stored string
	if err := s.DB.QueryRow(`SELECT payload FROM session_events WHERE session_id = ? AND run_id = ? AND seq = -1`,
		sessionID, runID).Scan(&stored); err != nil {
		return "", false, err
	}
	var storedPayload map[string]any
	if err := json.Unmarshal([]byte(stored), &storedPayload); err != nil || !equalJSON(storedPayload, payload) {
		return "", false, ErrSubmissionConflict
	}
	return runID, false, nil
}

var ErrSubmissionConflict = submissionConflictError{}

type submissionConflictError struct{}

func (submissionConflictError) Error() string {
	return "提交 ID 已被其他内容使用，请恢复原提交或新建任务"
}

func equalJSON(a, b any) bool {
	left, errA := json.Marshal(a)
	right, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(left) == string(right)
}

func (s *MemoryStore) ListSnapshotSteps(sessionID, runID string) ([]int, error) {
	rows, err := s.DB.Query(`SELECT step_id FROM context_snapshots
		WHERE session_id = ? AND run_id = ? ORDER BY step_id`, sessionID, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	steps := []int{}
	for rows.Next() {
		var step int
		if err := rows.Scan(&step); err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return steps, rows.Err()
}

func (s *MemoryStore) GetSubmission(sessionID, clientMessageID string) (map[string]any, error) {
	runID := SubmissionRunID(sessionID, clientMessageID)
	var payload string
	err := s.DB.QueryRow(`SELECT payload FROM session_events
		WHERE session_id = ? AND run_id = ? AND seq = -1`, sessionID, runID).Scan(&payload)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stored map[string]any
	if err := json.Unmarshal([]byte(payload), &stored); err != nil {
		return nil, err
	}
	stored["run_id"] = runID
	stored["session_id"] = sessionID
	stored["client_message_id"] = clientMessageID
	return stored, nil
}

func (s *MemoryStore) GetRunRecovery(runID string) map[string]any {
	var payload string
	err := s.DB.QueryRow(`WITH RECURSIVE sessions(sid) AS (
  SELECT MIN(session_id) FROM session_events
  UNION ALL
  SELECT (SELECT MIN(session_id) FROM session_events WHERE session_id>sessions.sid) FROM sessions WHERE sid IS NOT NULL
 )
 SELECT e.payload FROM sessions CROSS JOIN session_events e
 WHERE e.session_id=sessions.sid AND e.run_id=? AND e.seq=-2 AND e.event_type='run_recovery'
 ORDER BY e.id DESC LIMIT 1`, runID).Scan(&payload)
	if err != nil {
		return nil
	}
	var recovery map[string]any
	if json.Unmarshal([]byte(payload), &recovery) != nil {
		return nil
	}
	return recovery
}

func (s *MemoryStore) LatestRunRecovery(sessionID string) map[string]any {
	var runID string
	err := s.DB.QueryRow(`SELECT run_id FROM session_events WHERE session_id = ? AND run_id NOT GLOB 'child_*'
		ORDER BY id DESC LIMIT 1`, sessionID).Scan(&runID)
	if err != nil || runID == "" {
		return nil
	}
	recovery, _ := s.SessionRunRecovery(sessionID, runID)
	return recovery
}

func (s *MemoryStore) LatestSnapshot(sessionID string) (map[string]any, error) {
	var runID string
	var stepID int
	err := s.DB.QueryRow(`SELECT run_id, step_id FROM context_snapshots
		WHERE session_id = ? AND run_id NOT GLOB 'child_*' ORDER BY ts DESC, step_id DESC LIMIT 1`, sessionID).Scan(&runID, &stepID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	snapshot, err := s.GetSnapshot(sessionID, runID, stepID)
	if snapshot != nil {
		snapshot["run_id"] = runID
		snapshot["step_id"] = stepID
	}
	return snapshot, err
}
