package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"
)

type VersionManager struct {
	Store     *MemoryStore
	SessionID string
	Workspace string
	Profile   string
}

func NewVersionManager(memory *MemoryStore, sessionID, workspace, profile string) (*VersionManager, error) {
	normalized, err := NormalizeWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	manager := &VersionManager{Store: memory, SessionID: sessionID, Workspace: normalized, Profile: profile}
	_, err = memory.DB.Exec(`INSERT INTO conversation_sessions (session_id, workspace_path, profile)
		VALUES (?, ?, ?)
		ON CONFLICT(session_id) DO UPDATE SET
		workspace_path = excluded.workspace_path,
		profile = COALESCE(NULLIF(excluded.profile, ''), conversation_sessions.profile)`,
		sessionID, normalized, profile)
	if err != nil {
		return nil, err
	}
	return manager, nil
}

func NewSessionID() (string, error) {
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "session_" + hex.EncodeToString(raw), nil
}

func (m *VersionManager) head() (string, error) {
	var head sql.NullString
	err := m.Store.DB.QueryRow("SELECT head_checkpoint_id FROM conversation_sessions WHERE session_id = ?",
		m.SessionID).Scan(&head)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return head.String, nil
}

func (m *VersionManager) Commit(question, answer string, messageCount int) (string, error) {
	return m.CommitWithWatermark(question, answer, messageCount, 0)
}

func (m *VersionManager) CommitWithWatermark(question, answer string, messageCount int, watermark int64) (string, error) {
	raw := make([]byte, 4)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	checkpointID := hex.EncodeToString(raw)
	parent, err := m.head()
	if err != nil {
		return "", err
	}
	headCount, hasHeadCount := m.headMessageCount()
	var parentValue any = nil
	if parent != "" {
		parentValue = parent
	}
	tx, err := m.Store.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if hasHeadCount {
		if watermark > 0 {
			if _, err := tx.Exec(`DELETE FROM conversation_messages WHERE session_id = ?
				AND id NOT IN (SELECT id FROM conversation_messages WHERE session_id = ? ORDER BY id LIMIT ?)
				AND id <= ?`, m.SessionID, m.SessionID, headCount, watermark); err != nil {
				return "", err
			}
		} else {
			newCount := messageCount - headCount
			if newCount < 0 {
				newCount = 0
			}
			if _, err := tx.Exec(`DELETE FROM conversation_messages WHERE session_id = ?
				AND id NOT IN (SELECT id FROM conversation_messages WHERE session_id = ? ORDER BY id LIMIT ?)
				AND id NOT IN (SELECT id FROM conversation_messages WHERE session_id = ? ORDER BY id DESC LIMIT ?)`,
				m.SessionID, m.SessionID, headCount, m.SessionID, newCount); err != nil {
				return "", err
			}
		}
	}
	if _, err := tx.Exec(`INSERT INTO conversation_checkpoints
		(id, session_id, parent_id, stm_snapshot, question, answer, message_count)
		VALUES (?, ?, ?, '', ?, ?, ?)`, checkpointID, m.SessionID, parentValue, question, answer, messageCount); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO conversation_sessions (session_id, workspace_path, profile)
		VALUES (?, ?, ?)`, m.SessionID, m.Workspace, m.Profile); err != nil {
		return "", err
	}
	if _, err := tx.Exec("UPDATE conversation_sessions SET head_checkpoint_id = ?, updated_at = datetime('now') WHERE session_id = ?",
		checkpointID, m.SessionID); err != nil {
		return "", err
	}
	if _, err := tx.Exec("DELETE FROM conversation_redo WHERE session_id = ?", m.SessionID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return checkpointID, nil
}

func (m *VersionManager) AppendMessage(role, content string) error {
	_, err := m.Store.DB.Exec(`INSERT INTO conversation_messages (session_id, role, content, ts)
		VALUES (?, ?, ?, ?)`, m.SessionID, role, content, float64(time.Now().UnixNano())/1e9)
	return err
}

func (m *VersionManager) GetMessages(limit int) ([]map[string]any, error) {
	headCount, hasHeadCount := m.headMessageCount()
	effective := limit
	if hasHeadCount {
		if effective <= 0 || effective > headCount {
			effective = headCount
		}
	}
	query := `SELECT role, content, ts FROM conversation_messages WHERE session_id = ? ORDER BY id`
	args := []any{m.SessionID}
	if hasHeadCount {
		query = `SELECT role, content, ts FROM (
			SELECT id, role, content, ts FROM conversation_messages
			WHERE session_id = ? ORDER BY id LIMIT ?
		) ORDER BY id DESC LIMIT ?`
		args = []any{m.SessionID, headCount, effective}
	} else if effective > 0 {
		query = `SELECT role, content, ts FROM conversation_messages WHERE session_id = ? ORDER BY id DESC LIMIT ?`
		args = append(args, effective)
	}
	rows, err := m.Store.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := []map[string]any{}
	for rows.Next() {
		var role, content string
		var ts float64
		if err := rows.Scan(&role, &content, &ts); err != nil {
			return nil, err
		}
		messages = append(messages, map[string]any{"role": role, "content": content, "ts": ts})
	}
	if effective > 0 {
		for left, right := 0, len(messages)-1; left < right; left, right = left+1, right-1 {
			messages[left], messages[right] = messages[right], messages[left]
		}
	}
	return messages, rows.Err()
}

func (m *VersionManager) headMessageCount() (int, bool) {
	head, err := m.head()
	if err != nil || head == "" {
		return 0, false
	}
	var count sql.NullInt64
	if err := m.Store.DB.QueryRow(`SELECT message_count FROM conversation_checkpoints WHERE id = ?`, head).Scan(&count); err != nil {
		return 0, false
	}
	if !count.Valid {
		return 0, false
	}
	return int(count.Int64), true
}

func (m *VersionManager) AllMessages() ([]map[string]any, error) {
	rows, err := m.Store.DB.Query(`SELECT role, content, ts FROM conversation_messages WHERE session_id = ? ORDER BY id`, m.SessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := []map[string]any{}
	for rows.Next() {
		var role, content string
		var ts float64
		if err := rows.Scan(&role, &content, &ts); err != nil {
			return nil, err
		}
		messages = append(messages, map[string]any{"role": role, "content": content, "ts": ts})
	}
	return messages, rows.Err()
}

func (m *VersionManager) UpdateStats(inputTokens, outputTokens, stepCount int) error {
	_, err := m.Store.DB.Exec(`UPDATE conversation_sessions SET
		total_input_tokens = ?, total_output_tokens = ?, step_count = ?, updated_at = datetime('now')
		WHERE session_id = ?`, inputTokens, outputTokens, stepCount, m.SessionID)
	return err
}

func (m *VersionManager) currentHead() (map[string]any, error) {
	head, err := m.head()
	if err != nil || head == "" {
		return nil, err
	}
	return m.getCheckpoint(head)
}

func (m *VersionManager) getCheckpoint(id string) (map[string]any, error) {
	row := m.Store.DB.QueryRow(`SELECT id, session_id, parent_id, stm_snapshot, question, answer,
		created_at, message_count FROM conversation_checkpoints WHERE id = ?`, id)
	return scanCheckpoint(row)
}

func scanCheckpoint(row interface{ Scan(...any) error }) (map[string]any, error) {
	var id, sessionID, stmSnapshot string
	var parentID, question, answer, createdAt sql.NullString
	var messageCount sql.NullInt64
	if err := row.Scan(&id, &sessionID, &parentID, &stmSnapshot, &question, &answer, &createdAt, &messageCount); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	result := map[string]any{
		"id": id, "session_id": sessionID, "stm_snapshot": stmSnapshot,
		"parent_id": nil, "question": nil, "answer": nil, "created_at": nil, "message_count": nil,
	}
	if parentID.Valid {
		result["parent_id"] = parentID.String
	}
	if question.Valid {
		result["question"] = question.String
	}
	if answer.Valid {
		result["answer"] = answer.String
	}
	if createdAt.Valid {
		result["created_at"] = createdAt.String
	}
	if messageCount.Valid {
		result["message_count"] = messageCount.Int64
	}
	return result, nil
}

func (m *VersionManager) Status() map[string]any {
	head, _ := m.currentHead()
	canUndo := false
	if head != nil && head["parent_id"] != nil {
		canUndo = true
	}
	redoIDs, _ := m.redoIDs()
	return map[string]any{
		"session_id": m.SessionID, "head": head, "can_undo": canUndo,
		"can_redo": len(redoIDs) > 0,
	}
}

func (m *VersionManager) ListCheckpoints(limit int) ([]map[string]any, error) {
	headID, err := m.head()
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	seen := map[string]struct{}{}
	current := headID
	for current != "" {
		if _, exists := seen[current]; exists {
			break
		}
		seen[current] = struct{}{}
		checkpoint, err := m.getCheckpoint(current)
		if err != nil || checkpoint == nil {
			break
		}
		checkpoint["is_head"] = current == headID
		rows = append(rows, checkpoint)
		if len(rows) >= limit {
			break
		}
		parent, _ := checkpoint["parent_id"].(string)
		current = parent
	}
	return rows, nil
}

func (m *VersionManager) redoIDs() ([]string, error) {
	rows, err := m.Store.DB.Query(`SELECT checkpoint_id FROM conversation_redo
		WHERE session_id = ? ORDER BY position`, m.SessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (m *VersionManager) replaceRedo(ids []string) error {
	tx, err := m.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM conversation_redo WHERE session_id = ?", m.SessionID); err != nil {
		return err
	}
	for position, id := range ids {
		if _, err := tx.Exec("INSERT INTO conversation_redo (session_id, position, checkpoint_id) VALUES (?, ?, ?)",
			m.SessionID, position, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (m *VersionManager) setHead(id *string) error {
	_, err := m.Store.DB.Exec("UPDATE conversation_sessions SET head_checkpoint_id = ?, updated_at = datetime('now') WHERE session_id = ?",
		id, m.SessionID)
	return err
}

func (m *VersionManager) Undo() (map[string]any, error) {
	current, err := m.currentHead()
	if err != nil || current == nil {
		return nil, err
	}
	parentID, _ := current["parent_id"].(string)
	if parentID == "" {
		return nil, nil
	}
	parent, err := m.getCheckpoint(parentID)
	if err != nil || parent == nil {
		return nil, err
	}
	redo, _ := m.redoIDs()
	redo = append(redo, current["id"].(string))
	if err := m.replaceRedo(redo); err != nil {
		return nil, err
	}
	if err := m.setHead(&parentID); err != nil {
		return nil, err
	}
	return parent, nil
}

func (m *VersionManager) Redo() (map[string]any, error) {
	redo, err := m.redoIDs()
	if err != nil || len(redo) == 0 {
		return nil, err
	}
	checkpointID := redo[len(redo)-1]
	checkpoint, err := m.getCheckpoint(checkpointID)
	if err != nil || checkpoint == nil {
		return nil, err
	}
	if err := m.replaceRedo(redo[:len(redo)-1]); err != nil {
		return nil, err
	}
	if err := m.setHead(&checkpointID); err != nil {
		return nil, err
	}
	return checkpoint, nil
}

func (m *VersionManager) Jump(checkpointID string) (map[string]any, error) {
	target, err := m.getCheckpoint(checkpointID)
	if err != nil || target == nil || target["session_id"] != m.SessionID {
		return nil, err
	}
	current, _ := m.currentHead()
	if current != nil && current["id"] == checkpointID {
		return target, nil
	}
	chain, err := m.ListCheckpoints(1 << 30)
	if err != nil {
		return nil, err
	}
	index := -1
	for position, checkpoint := range chain {
		if checkpoint["id"] == checkpointID {
			index = position
			break
		}
	}
	redo, _ := m.redoIDs()
	if index >= 0 {
		bypassed := []string{}
		for _, checkpoint := range chain[:index] {
			bypassed = append(bypassed, checkpoint["id"].(string))
		}
		if err := m.replaceRedo(append(redo, bypassed...)); err != nil {
			return nil, err
		}
	} else {
		reachable := false
		for _, id := range redo {
			if id == checkpointID {
				reachable = true
				break
			}
		}
		if !reachable {
			return nil, nil
		}
		if err := m.replaceRedo(nil); err != nil {
			return nil, err
		}
	}
	if err := m.setHead(&checkpointID); err != nil {
		return nil, err
	}
	return target, nil
}

func (m *VersionManager) Reset() error {
	tx, err := m.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM conversation_checkpoints WHERE session_id = ?", m.SessionID); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM conversation_messages WHERE session_id = ?", m.SessionID); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM conversation_redo WHERE session_id = ?", m.SessionID); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE conversation_sessions SET head_checkpoint_id = NULL WHERE session_id = ?", m.SessionID); err != nil {
		return err
	}
	return tx.Commit()
}

func (m *VersionManager) HeadMessageCount() (int, bool) {
	head, err := m.currentHead()
	if err != nil || head == nil {
		return 0, false
	}
	if count, ok := head["message_count"].(int64); ok && count > 0 {
		return int(count), true
	}
	return 0, false
}

func (m *VersionManager) RestoreSnapshot(maxMessages int) (string, bool) {
	head, err := m.currentHead()
	if err != nil || head == nil {
		return "", false
	}
	if snapshot, ok := head["stm_snapshot"].(string); ok && snapshot != "" {
		return snapshot, true
	}
	messageCount := 0
	switch value := head["message_count"].(type) {
	case int64:
		messageCount = int(value)
	case int:
		messageCount = value
	}
	if messageCount <= 0 {
		return "", false
	}
	limit := messageCount
	if maxMessages > 0 && maxMessages < limit {
		limit = maxMessages
	}
	rows, err := m.Store.DB.Query(`SELECT role, content, ts FROM conversation_messages
		WHERE session_id = ? ORDER BY id LIMIT ?`, m.SessionID, limit)
	if err != nil {
		return "", false
	}
	defer rows.Close()
	messages := []map[string]any{}
	for rows.Next() {
		var role, content string
		var ts float64
		if err := rows.Scan(&role, &content, &ts); err != nil {
			return "", false
		}
		messages = append(messages, map[string]any{"role": role, "content": content, "ts": ts})
	}
	raw, err := json.Marshal(map[string]any{"messages": messages, "summary": ""})
	if err != nil {
		return "", false
	}
	return string(raw), true
}

func (m *VersionManager) MaxMessageID() (int64, error) {
	var value sql.NullInt64
	err := m.Store.DB.QueryRow("SELECT MAX(id) FROM conversation_messages WHERE session_id = ?", m.SessionID).Scan(&value)
	if err != nil {
		return 0, err
	}
	if value.Valid {
		return value.Int64, nil
	}
	return 0, nil
}
