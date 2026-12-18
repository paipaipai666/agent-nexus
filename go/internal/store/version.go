package store

import (
	"cmp"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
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
	result, err := memory.DB.Exec(`INSERT INTO conversation_sessions (session_id, workspace_path, profile)
		VALUES (?, ?, ?)
		ON CONFLICT(session_id) DO UPDATE SET
		profile = COALESCE(NULLIF(excluded.profile, ''), conversation_sessions.profile)
		WHERE workspace_path = excluded.workspace_path`, sessionID, normalized, profile)
	if err != nil {
		return nil, err
	}
	if changed, err := result.RowsAffected(); err != nil || changed == 0 {
		return nil, errors.New("session workspace mismatch")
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
	return m.commit(question, answer, messageCount, watermark, nil)
}

type CompletedTurn struct {
	RunID                            string
	Recovery                         map[string]any
	InputTokens, OutputTokens, Steps int
}

func (m *VersionManager) SaveTurn(question, answer string, turn CompletedTurn) error {
	_, err := m.commit(question, answer, 0, 0, &turn)
	return err
}

func (m *VersionManager) commit(question, answer string, messageCount int, watermark int64, turn *CompletedTurn) (string, error) {
	raw := make([]byte, 4)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	checkpointID := hex.EncodeToString(raw)
	tx, err := m.Store.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var parentValue sql.NullString
	var head sql.NullInt64
	err = tx.QueryRow(`SELECT c.id,c.message_count FROM conversation_sessions s LEFT JOIN conversation_checkpoints c ON c.id=s.head_checkpoint_id AND c.session_id=s.session_id WHERE s.session_id=?`, m.SessionID).Scan(&parentValue, &head)
	if err != nil {
		return "", err
	}
	headCount := int(head.Int64)
	if turn != nil {
		if err = m.trimAndAppend(tx, head, question, answer); err != nil {
			return "", err
		}
	} else if head.Valid {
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

	if turn != nil || watermark > 0 {
		if err = tx.QueryRow("SELECT COUNT(*) FROM conversation_messages WHERE session_id=?", m.SessionID).Scan(&messageCount); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(`INSERT INTO conversation_checkpoints
		(id, session_id, parent_id, stm_snapshot, question, answer, message_count)
		VALUES (?, ?, ?, '', ?, ?, ?)`, checkpointID, m.SessionID, parentValue, question, answer, messageCount); err != nil {
		return "", err
	}

	if turn != nil {
		data, err := json.Marshal(turn.Recovery)
		if err != nil {
			return "", err
		}
		if _, err = tx.Exec(`INSERT INTO session_events(session_id,run_id,seq,ts,event_type,payload) VALUES(?,?,-2,?,'run_recovery',?) ON CONFLICT(session_id,run_id,seq) DO UPDATE SET payload=excluded.payload,ts=excluded.ts`, m.SessionID, turn.RunID, float64(time.Now().UnixNano())/1e9, string(data)); err != nil {
			return "", err
		}
		if _, err = tx.Exec(`UPDATE conversation_sessions SET total_input_tokens=?,total_output_tokens=?,step_count=? WHERE session_id=?`, turn.InputTokens, turn.OutputTokens, turn.Steps, m.SessionID); err != nil {
			return "", err
		}
	}
	if err := m.setHead(tx, checkpointID, question, answer); err != nil {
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

func (m *VersionManager) trimAndAppend(tx *sql.Tx, head sql.NullInt64, question, answer string) error {
	if head.Valid {
		if _, err := tx.Exec(`DELETE FROM conversation_messages WHERE session_id=? AND id >= (SELECT id FROM conversation_messages WHERE session_id=? ORDER BY id LIMIT 1 OFFSET ?)`, m.SessionID, m.SessionID, head.Int64); err != nil {
			return err
		}
	}
	add := func(role, content string) error {
		_, err := tx.Exec("INSERT INTO conversation_messages(session_id,role,content,ts) VALUES(?,?,?,?)", m.SessionID, role, content, float64(time.Now().UnixNano())/1e9)
		return err
	}
	if err := add("user", question); err != nil {
		return err
	}
	if answer != "" {
		return add("assistant", answer)
	}
	return nil
}

func (m *VersionManager) AppendMessage(role, content string) error {
	_, err := m.Store.DB.Exec(`INSERT INTO conversation_messages (session_id, role, content, ts)
		VALUES (?, ?, ?, ?)`, m.SessionID, role, content, float64(time.Now().UnixNano())/1e9)
	return err
}

type MessagePage struct {
	Messages []map[string]any
	BeforeID string
}

func (m *VersionManager) GetMessages(limit int) ([]map[string]any, error) {
	page, err := m.HistoryPage(limit, 0)
	return page.Messages, err
}

func (m *VersionManager) VisibleHistory() ([]map[string]any, error) {
	page, err := m.historyPage(100, 0, true)
	return page.Messages, err
}

func (m *VersionManager) HistoryPage(limit int, beforeID int64) (MessagePage, error) {
	return m.historyPage(limit, beforeID, false)
}

func (m *VersionManager) historyPage(limit int, beforeID int64, preview bool) (MessagePage, error) {
	page := MessagePage{Messages: []map[string]any{}}
	tx, err := m.Store.DB.Begin()
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	var count sql.NullInt64
	err = tx.QueryRow(`SELECT c.message_count FROM conversation_sessions s
 JOIN conversation_checkpoints c ON c.session_id=s.session_id AND c.id=s.head_checkpoint_id
 WHERE s.session_id=?`, m.SessionID).Scan(&count)
	if err != nil && err != sql.ErrNoRows {
		return page, err
	}
	if count.Valid {
		var hidden int64
		err = tx.QueryRow(`SELECT id FROM conversation_messages WHERE session_id=? ORDER BY id LIMIT 1 OFFSET ?`, m.SessionID, count.Int64).Scan(&hidden)
		if err != nil && err != sql.ErrNoRows {
			return page, err
		}
		if err == nil && (beforeID == 0 || hidden < beforeID) {
			beforeID = hidden
		}
	}
	query := `SELECT id,role,content,ts FROM conversation_messages WHERE session_id=?`
	if preview {
		query = `SELECT id,role,substr(content,1,2000),ts FROM conversation_messages WHERE session_id=?`
	}
	args := []any{m.SessionID}
	if beforeID > 0 {
		query += " AND id<?"
		args = append(args, beforeID)
	}
	if limit > 0 {
		query += " ORDER BY id DESC LIMIT ?"
		args = append(args, int64(limit)+1)
	} else {
		query += " ORDER BY id"
	}
	rows, err := tx.Query(query, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		if limit > 0 && len(page.Messages) == limit {
			page.BeforeID = page.Messages[limit-1]["id"].(string)
			break
		}
		var id int64
		var role, content string
		var ts float64
		if err := rows.Scan(&id, &role, &content, &ts); err != nil {
			return page, err
		}
		page.Messages = append(page.Messages, map[string]any{"id": strconv.FormatInt(id, 10), "role": role, "content": content, "ts": ts})
	}
	if limit > 0 {
		slices.Reverse(page.Messages)
	}
	return page, rows.Err()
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
	row := m.Store.DB.QueryRow(`SELECT c.id, c.session_id, parent.id, c.stm_snapshot, c.question, c.answer,
		c.created_at, c.message_count FROM conversation_checkpoints c
		LEFT JOIN conversation_checkpoints parent ON parent.id = c.parent_id AND parent.session_id = c.session_id
		WHERE c.id = ? AND c.session_id = ?`, id, m.SessionID)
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
	rows, err := m.Store.DB.Query(`SELECT r.checkpoint_id FROM conversation_redo r
		JOIN conversation_checkpoints c ON c.id = r.checkpoint_id AND c.session_id = r.session_id
		WHERE r.session_id = ? ORDER BY r.position`, m.SessionID)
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

func (m *VersionManager) setHead(tx *sql.Tx, id, question, answer string) error {
	_, err := tx.Exec("UPDATE conversation_sessions SET head_checkpoint_id = ?, preview = ?, updated_at = datetime('now') WHERE session_id = ?",
		id, truncatePreview(cmp.Or(question, answer), 100), m.SessionID)
	return err
}

func (m *VersionManager) moveHead(target map[string]any, ids []string) error {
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
	question, _ := target["question"].(string)
	answer, _ := target["answer"].(string)
	if err := m.setHead(tx, target["id"].(string), question, answer); err != nil {
		return err
	}
	return tx.Commit()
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
	redo, err := m.redoIDs()
	if err != nil {
		return nil, err
	}
	redo = append(redo, current["id"].(string))
	if err := m.moveHead(parent, redo); err != nil {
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
	if err := m.moveHead(checkpoint, redo[:len(redo)-1]); err != nil {
		return nil, err
	}
	return checkpoint, nil
}

func (m *VersionManager) Jump(checkpointID string) (map[string]any, error) {
	target, err := m.getCheckpoint(checkpointID)
	if err != nil || target == nil {
		return nil, err
	}
	current, err := m.currentHead()
	if err != nil {
		return nil, err
	}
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
	redo, err := m.redoIDs()
	if err != nil {
		return nil, err
	}
	if index >= 0 {
		bypassed := []string{}
		for _, checkpoint := range chain[:index] {
			bypassed = append(bypassed, checkpoint["id"].(string))
		}
		redo = append(redo, bypassed...)
	} else {
		if !slices.Contains(redo, checkpointID) {
			return nil, nil
		}
		redo = nil
	}
	if err := m.moveHead(target, redo); err != nil {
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
	if _, err := tx.Exec("UPDATE conversation_sessions SET head_checkpoint_id = NULL, preview = '' WHERE session_id = ?", m.SessionID); err != nil {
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
	snapshot, err := m.VisibleSnapshot(maxMessages)
	return snapshot, err == nil && snapshot != ""
}

func (m *VersionManager) VisibleSnapshot(limit int) (string, error) {
	head, err := m.currentHead()
	if err != nil {
		return "", err
	}
	if stored, ok := head["stm_snapshot"].(string); ok && stored != "" {
		return stored, nil
	}
	messages, err := m.GetMessages(limit)
	if err != nil || len(messages) == 0 {
		return "", err
	}
	raw, err := json.Marshal(map[string]any{"messages": messages, "summary": ""})
	return string(raw), err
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
