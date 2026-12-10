package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

func (s *MemoryStore) RecordCollaborationMessage(sessionID, runID, subagentID, role, content string, questionID int) (int64, error) {
	envelope := map[string]any{
		"kind": role, "content": content, "subagent_id": subagentID,
	}
	if questionID > 0 {
		envelope["question_id"] = questionID
	}
	raw, _ := json.Marshal(envelope)
	result, err := s.DB.Exec(`INSERT OR IGNORE INTO collaboration_messages
		(session_id, run_id, request_id, subagent_id, child_run_id, envelope, delivery, ts)
		VALUES (?, ?, ?, ?, ?, ?, 'delivered', ?)`,
		sessionID, runID, "msg_"+newRequestID(), subagentID, runID, string(raw), float64(time.Now().UnixNano())/1e9)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (s *MemoryStore) ListCollaborationMessages(sessionID, subagentID string, after int64, limit int) ([]map[string]any, error) {
	if limit <= 0 {
		limit = 500
	}
	query := `SELECT id, subagent_id, envelope, ts FROM collaboration_messages
		WHERE session_id = ? AND id > ?`
	args := []any{sessionID, after}
	if subagentID != "" {
		query += " AND subagent_id = ?"
		args = append(args, subagentID)
	}
	query += " ORDER BY id LIMIT ?"
	args = append(args, limit)
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var agentID, envelope string
		var ts float64
		if err := rows.Scan(&id, &agentID, &envelope, &ts); err != nil {
			return nil, err
		}
		var payload map[string]any
		_ = json.Unmarshal([]byte(envelope), &payload)
		entry := map[string]any{"id": id, "subagent_id": agentID, "ts": ts}
		for key, value := range payload {
			entry[key] = value
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func canonicalEnvelope(envelope map[string]any) string {
	raw, _ := json.Marshal(envelope)
	return string(raw)
}

func CollaborationMessagePayload(row map[string]any) map[string]any {
	if row == nil {
		return nil
	}
	serialized, _ := row["envelope"].(string)
	payload := map[string]any{}
	if json.Unmarshal([]byte(serialized), &payload) != nil || payload["sender"] == nil {
		return nil
	}
	for key, value := range row {
		if key != "envelope" && key != "request_id" {
			payload[key] = value
		}
	}
	return payload
}

func (s *MemoryStore) FindCollaborationRequest(sessionID, runID, sender, requestID string) (map[string]any, error) {
	key, _ := json.Marshal([]any{sender, requestID})
	row, err := s.collaborationRow(sessionID, runID, string(key))
	return CollaborationMessagePayload(row), err
}

func (s *MemoryStore) ReadSubagentMessages(sessionID, subagentID string, after int64, limit int) ([]map[string]any, error) {
	rows, err := s.DB.Query(`SELECT id, session_id, run_id, request_id, subagent_id, child_run_id,
		envelope, delivery, step_id, question_state, reason, revision, ts FROM collaboration_messages
		WHERE session_id = ? AND subagent_id = ? AND id > ? ORDER BY id LIMIT ?`, sessionID, subagentID, after, limit)
	return readSubagentMessages(rows, err)
}

func (s *MemoryStore) ReadSubagentUpdates(sessionID, subagentID string) ([]map[string]any, error) {
	rows, err := s.DB.Query(`SELECT id, session_id, run_id, request_id, subagent_id, child_run_id,
		envelope, delivery, step_id, question_state, reason, revision, ts FROM collaboration_messages
		WHERE session_id = ? AND subagent_id = ? AND (question_state = 'open' OR id IN (
			SELECT id FROM collaboration_messages WHERE session_id = ? AND subagent_id = ? ORDER BY id DESC LIMIT 16
		)) ORDER BY id`, sessionID, subagentID, sessionID, subagentID)
	return readSubagentMessages(rows, err)
}

func readSubagentMessages(rows *sql.Rows, err error) ([]map[string]any, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := []map[string]any{}
	for rows.Next() {
		row, err := scanCollaboration(rows)
		if err != nil {
			return nil, err
		}
		if message := CollaborationMessagePayload(row); message != nil {
			messages = append(messages, message)
		} else if message := legacyCollaborationPayload(row); message != nil {
			messages = append(messages, message)
		}
	}
	return messages, rows.Err()
}

func legacyCollaborationPayload(row map[string]any) map[string]any {
	serialized, _ := row["envelope"].(string)
	payload := map[string]any{}
	if json.Unmarshal([]byte(serialized), &payload) != nil {
		return nil
	}
	for key, value := range row {
		if key != "envelope" {
			payload[key] = value
		}
	}
	child := row["subagent_id"]
	payload["sender"], payload["recipient"] = child, "parent"
	payload["delivery"], payload["question_state"] = "applied", ""
	switch payload["kind"] {
	case "question":
		payload["question_state"] = "closed"
	case "report":
		payload["kind"] = "progress"
	case "user", "answer":
		payload["sender"], payload["recipient"] = "parent", child
		payload["kind"] = "instruction"
		payload["delivery"] = "queued"
	default:
		return nil
	}
	return payload
}

func (s *MemoryStore) CreateCollaborationMessage(envelope map[string]any) (map[string]any, error) {
	serialized := canonicalEnvelope(envelope)
	requestKey := ""
	sender, _ := envelope["sender"].(string)
	if request, ok := envelope["request_id"]; ok {
		raw, _ := json.Marshal([]any{sender, request})
		requestKey = string(raw)
	} else {
		requestKey = sender + "|" + newRequestID()
	}
	sessionID, _ := envelope["session_id"].(string)
	runID, _ := envelope["run_id"].(string)
	subagentID, _ := envelope["subagent_id"].(string)
	childRunID, _ := envelope["child_run_id"].(string)
	kind, _ := envelope["kind"].(string)
	questionState := ""
	if kind == "question" {
		questionState = "open"
	}
	now := float64(time.Now().UnixNano()) / 1e9
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`INSERT OR IGNORE INTO collaboration_messages
		(session_id, run_id, request_id, subagent_id, child_run_id, envelope, delivery, question_state, ts)
		VALUES (?, ?, ?, ?, ?, ?, 'queued', ?, ?)`,
		sessionID, runID, requestKey, subagentID, childRunID, serialized, questionState, now)
	if err != nil {
		return nil, err
	}
	row, err := scanCollaboration(tx.QueryRow(`SELECT id, session_id, run_id, request_id, subagent_id, child_run_id,
		envelope, delivery, step_id, question_state, reason, revision, ts
		FROM collaboration_messages WHERE session_id = ? AND run_id = ? AND request_id = ?`, sessionID, runID, requestKey))
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, nil
	}
	if stored, _ := row["envelope"].(string); stored != serialized {
		return nil, errors.New("消息 ID 已用于其他内容")
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if kind == "reply" && inserted > 0 {
		questionID, ok := numericID(envelope["question_id"])
		if !ok {
			return nil, errors.New("缺少要答复的问题")
		}
		updated, err := tx.Exec(`UPDATE collaboration_messages SET question_state = 'answered', revision = revision + 1
			WHERE id = ? AND session_id = ? AND run_id = ? AND subagent_id = ? AND child_run_id = ? AND question_state = 'open'`,
			questionID, sessionID, runID, subagentID, childRunID)
		if err != nil {
			return nil, err
		}
		count, err := updated.RowsAffected()
		if err != nil {
			return nil, err
		}
		if count != 1 {
			return nil, errors.New("问题已处理或不属于此子任务")
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return row, nil
}

func numericID(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		return int64(typed), true
	default:
		return 0, false
	}
}

func (s *MemoryStore) collaborationRow(sessionID, runID, requestKey string) (map[string]any, error) {
	row := s.DB.QueryRow(`SELECT id, session_id, run_id, request_id, subagent_id, child_run_id,
		envelope, delivery, step_id, question_state, reason, revision, ts
		FROM collaboration_messages WHERE session_id = ? AND run_id = ? AND request_id = ?`,
		sessionID, runID, requestKey)
	return scanCollaboration(row)
}

func scanCollaboration(row interface{ Scan(...any) error }) (map[string]any, error) {
	var id, stepID, revision int64
	var sessionID, runID, requestID, subagentID, childRunID, envelope, delivery, questionState, reason string
	var ts float64
	if err := row.Scan(&id, &sessionID, &runID, &requestID, &subagentID, &childRunID,
		&envelope, &delivery, &stepID, &questionState, &reason, &revision, &ts); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return map[string]any{
		"id": id, "session_id": sessionID, "run_id": runID, "request_id": requestID,
		"subagent_id": subagentID, "child_run_id": childRunID, "envelope": envelope,
		"delivery": delivery, "step_id": stepID, "question_state": questionState,
		"reason": reason, "revision": revision, "ts": ts,
	}, nil
}

func (s *MemoryStore) ApplyCollaborationMessages(ids []int64, stepID int) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if _, err := tx.Exec(`UPDATE collaboration_messages SET delivery = 'applied', step_id = ?, revision = revision + 1
			WHERE id = ? AND delivery = 'queued'`, stepID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *MemoryStore) CloseCollaboration(sessionID, runID, reason, childRunID string) error {
	filters := []string{}
	args := []any{}
	for column, value := range map[string]string{
		"session_id": sessionID, "run_id": runID, "child_run_id": childRunID,
	} {
		if value != "" {
			filters = append(filters, column+" = ?")
			args = append(args, value)
		}
	}
	where := "1 = 1"
	if len(filters) > 0 {
		where = strings.Join(filters, " AND ")
	}
	deliveryFilter := "delivery = 'queued'"
	if childRunID != "" {
		deliveryFilter += " AND json_extract(envelope, '$.recipient') != 'parent'"
	}
	query := `UPDATE collaboration_messages SET
		delivery = CASE WHEN ` + deliveryFilter + ` THEN 'rejected' ELSE delivery END,
		question_state = CASE WHEN question_state = 'open' THEN 'closed' ELSE question_state END,
		reason = ?, revision = revision + 1
		WHERE (` + where + `) AND ((` + deliveryFilter + `) OR question_state = 'open')`
	args = append([]any{reason}, args...)
	_, err := s.DB.Exec(query, args...)
	return err
}

func (s *MemoryStore) ExpireCollaborationQuestion(messageID int64) error {
	_, err := s.DB.Exec(`UPDATE collaboration_messages SET question_state = 'expired', revision = revision + 1
		WHERE id = ? AND question_state = 'open'`, messageID)
	return err
}

func (s *MemoryStore) RecoverCollaboration() error {
	_, err := s.DB.Exec(`UPDATE collaboration_messages SET
		delivery = CASE WHEN delivery = 'queued' THEN 'rejected' ELSE delivery END,
		question_state = CASE WHEN question_state = 'open' THEN 'closed' ELSE question_state END,
		reason = 'backend_restarted', revision = revision + 1
		WHERE delivery = 'queued' OR question_state = 'open'`)
	return err
}
