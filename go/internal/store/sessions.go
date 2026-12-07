package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"path/filepath"
	"strings"
)

type Session struct {
	SessionID     string  `json:"session_id"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
	LastMessageAt string  `json:"last_message_at"`
	Preview       string  `json:"preview"`
	Profile       *string `json:"profile"`
	WorkspacePath string  `json:"workspace_path"`
}

func NormalizeWorkspace(path string) (string, error) {
	if path == "" {
		var err error
		path, err = filepath.Abs(".")
		if err != nil {
			return "", err
		}
	}
	resolved, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if evaluated, evalErr := filepath.EvalSymlinks(resolved); evalErr == nil {
		resolved = evaluated
	}
	if filepath.VolumeName(resolved) != "" {
		resolved = strings.ToLower(resolved)
	}
	return resolved, nil
}

func (s *MemoryStore) FindRecentSessions(workspace string, limit int, query string, offset int) ([]Session, error) {
	normalized, err := NormalizeWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	conditions := []string{`(EXISTS (SELECT 1 FROM conversation_checkpoints c WHERE c.session_id = s.session_id)
		OR EXISTS (SELECT 1 FROM conversation_messages m WHERE m.session_id = s.session_id)
		OR (s.preview IS NOT NULL AND s.preview != ''))`}
	args := []any{}
	if workspace != "*" {
		conditions = append(conditions, "s.workspace_path = ?")
		args = append(args, normalized)
	}
	needle := strings.TrimSpace(query)
	if needle != "" {
		conditions = append(conditions, `(instr(lower(COALESCE(s.preview, '')), lower(?)) > 0
			OR instr(lower(s.workspace_path), lower(?)) > 0
			OR EXISTS (SELECT 1 FROM conversation_messages m WHERE m.session_id = s.session_id AND instr(lower(m.content), lower(?)) > 0)
			OR EXISTS (SELECT 1 FROM conversation_checkpoints c WHERE c.session_id = s.session_id AND (instr(lower(c.question), lower(?)) > 0 OR instr(lower(c.answer), lower(?)) > 0)))`)
		for i := 0; i < 5; i++ {
			args = append(args, needle)
		}
	}
	args = append(args, limit, offset)
	rows, err := s.DB.Query(`SELECT s.session_id, s.created_at, s.updated_at, s.profile, s.preview, s.workspace_path
		FROM conversation_sessions s WHERE `+strings.Join(conditions, " AND ")+`
		ORDER BY s.updated_at DESC, s.created_at DESC, s.rowid DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := []Session{}
	type pendingPreview struct {
		preview, sessionID string
	}
	pending := []pendingPreview{}
	needsPreview := []int{}
	for rows.Next() {
		var session Session
		var profile sql.NullString
		var preview sql.NullString
		if err := rows.Scan(&session.SessionID, &session.CreatedAt, &session.UpdatedAt, &profile, &preview, &session.WorkspacePath); err != nil {
			return nil, err
		}
		if profile.Valid {
			session.Profile = &profile.String
		}
		session.Preview = preview.String
		session.LastMessageAt = session.UpdatedAt
		if session.Preview == "" {
			needsPreview = append(needsPreview, len(sessions))
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, index := range needsPreview {
		session := &sessions[index]
		var question, answer, createdAt sql.NullString
		checkpointErr := s.DB.QueryRow(`SELECT question, answer, created_at FROM conversation_checkpoints
			WHERE session_id = ? ORDER BY created_at DESC LIMIT 1`, session.SessionID).
			Scan(&question, &answer, &createdAt)
		if checkpointErr == nil {
			candidate := question.String
			if candidate == "" {
				candidate = answer.String
			}
			if candidate != "" {
				session.Preview = truncatePreview(candidate, 100)
				if createdAt.Valid {
					session.LastMessageAt = createdAt.String
				}
			}
		}
		if session.Preview == "" {
			var content string
			if err := s.DB.QueryRow(`SELECT content FROM conversation_messages
				WHERE session_id = ? AND role = 'user' ORDER BY id DESC LIMIT 1`, session.SessionID).Scan(&content); err == nil {
				if len([]rune(content)) > 100 {
					content = string([]rune(content)[:100])
				}
				session.Preview = content
			}
		}
		if session.Preview != "" {
			pending = append(pending, pendingPreview{preview: session.Preview, sessionID: session.SessionID})
		}
	}
	for _, item := range pending {
		_, _ = s.DB.Exec("UPDATE conversation_sessions SET preview = ? WHERE session_id = ?", item.preview, item.sessionID)
	}
	return sessions, nil
}

func truncatePreview(text string, limit int) string {
	if len([]rune(text)) > limit {
		return string([]rune(text)[:limit]) + "..."
	}
	return text
}

func (s *MemoryStore) FindLatestSession(workspace string) (string, error) {
	normalized, err := NormalizeWorkspace(workspace)
	if err != nil {
		return "", err
	}
	var sessionID string
	err = s.DB.QueryRow(`SELECT session_id FROM conversation_sessions
		WHERE workspace_path = ? ORDER BY updated_at DESC LIMIT 1`, normalized).Scan(&sessionID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return sessionID, err
}

func (s *MemoryStore) SessionBelongsToWorkspace(sessionID, workspace string) (bool, error) {
	normalized, err := NormalizeWorkspace(workspace)
	if err != nil {
		return false, err
	}
	var exists int
	err = s.DB.QueryRow("SELECT 1 FROM conversation_sessions WHERE session_id = ? AND workspace_path = ?",
		sessionID, normalized).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *MemoryStore) SessionExists(sessionID string) (bool, error) {
	var exists int
	err := s.DB.QueryRow("SELECT 1 FROM conversation_sessions WHERE session_id = ?", sessionID).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *MemoryStore) GetSessionWorkspace(sessionID string) (string, error) {
	var workspace string
	err := s.DB.QueryRow("SELECT workspace_path FROM conversation_sessions WHERE session_id = ?", sessionID).Scan(&workspace)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return workspace, err
}

func (s *MemoryStore) UpdateSessionPreview(sessionID, preview string) error {
	truncated := preview
	if len([]rune(truncated)) > 100 {
		truncated = string([]rune(truncated)[:100]) + "..."
	}
	_, err := s.DB.Exec("UPDATE conversation_sessions SET preview = ?, updated_at = datetime('now') WHERE session_id = ?",
		truncated, sessionID)
	return err
}

func (s *MemoryStore) InsertSession(sessionID, workspace, profile string) error {
	normalized, err := NormalizeWorkspace(workspace)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`INSERT OR IGNORE INTO conversation_sessions (session_id, workspace_path, profile)
		VALUES (?, ?, ?)`, sessionID, normalized, profile)
	return err
}

func (s *MemoryStore) GetSessionProfile(sessionID string) (string, error) {
	var profile sql.NullString
	err := s.DB.QueryRow("SELECT profile FROM conversation_sessions WHERE session_id = ?", sessionID).Scan(&profile)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if profile.Valid {
		return profile.String, nil
	}
	return "", nil
}

func (s *MemoryStore) FindLatestSessionAny() (string, error) {
	var sessionID string
	err := s.DB.QueryRow(`SELECT session_id FROM conversation_sessions ORDER BY updated_at DESC LIMIT 1`).Scan(&sessionID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return sessionID, err
}

func newRequestID() string {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

func (s *MemoryStore) GetSessionStats(sessionID string) (map[string]int, error) {
	var input, output, steps int
	err := s.DB.QueryRow(`SELECT COALESCE(total_input_tokens, 0), COALESCE(total_output_tokens, 0),
		COALESCE(step_count, 0) FROM conversation_sessions WHERE session_id = ?`, sessionID).
		Scan(&input, &output, &steps)
	stats := map[string]int{"total_input_tokens": input, "total_output_tokens": output, "step_count": steps}
	if err == sql.ErrNoRows {
		return stats, nil
	}
	return stats, err
}
