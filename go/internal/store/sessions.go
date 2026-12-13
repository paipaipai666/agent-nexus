package store

import (
	"context"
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
	return s.FindRecentSessionsContext(context.Background(), workspace, limit, query, offset)
}

func (s *MemoryStore) FindRecentSessionsContext(ctx context.Context, workspace string, limit int, query string, offset int) ([]Session, error) {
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
		foldASCII := strings.ContainsAny(needle, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz")
		match := func(field string) string {
			if foldASCII {
				return "instr(CAST(lower(" + field + ") AS BLOB), CAST(lower(?) AS BLOB)) > 0"
			}
			return "instr(CAST(" + field + " AS BLOB), CAST(? AS BLOB)) > 0"
		}
		conditions = append(conditions, "("+match("s.preview")+" OR "+match("s.workspace_path")+
			" OR EXISTS (SELECT 1 FROM conversation_messages m WHERE m.session_id=s.session_id AND "+match("m.content")+")"+
			" OR EXISTS (SELECT 1 FROM conversation_checkpoints c WHERE c.session_id=s.session_id AND ("+match("c.question")+" OR "+match("c.answer")+")))")
		for i := 0; i < 5; i++ {
			args = append(args, needle)
		}
	}
	args = append(args, limit, offset)
	reader := s.search
	if reader == nil {
		reader = s.DB
	}
	rows, err := reader.QueryContext(ctx, `WITH page AS (
 SELECT s.rowid AS rid,s.session_id,s.created_at,s.updated_at,s.profile,s.preview,s.workspace_path
 FROM conversation_sessions s WHERE `+strings.Join(conditions, " AND ")+`
 ORDER BY s.updated_at DESC,s.created_at DESC,s.rowid DESC LIMIT ? OFFSET ?)
 SELECT p.session_id,p.created_at,p.updated_at,p.profile,p.workspace_path,
 COALESCE(NULLIF(p.preview,''),NULLIF(cp.question,''),NULLIF(cp.answer,''),
 (SELECT substr(m.content,1,100) FROM conversation_messages m WHERE m.session_id=p.session_id AND m.role='user' ORDER BY m.id DESC LIMIT 1),''),
 CASE WHEN COALESCE(NULLIF(cp.question,''),NULLIF(cp.answer,'')) IS NOT NULL THEN COALESCE(cp.created_at,p.updated_at) ELSE p.updated_at END
 FROM page p LEFT JOIN conversation_checkpoints cp ON cp.rowid=(
 SELECT c.rowid FROM conversation_checkpoints c WHERE COALESCE(p.preview,'')='' AND c.session_id=p.session_id ORDER BY c.created_at DESC,c.rowid DESC LIMIT 1)
 ORDER BY p.updated_at DESC,p.created_at DESC,p.rid DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := []Session{}
	for rows.Next() {
		var item Session
		if err := rows.Scan(&item.SessionID, &item.CreatedAt, &item.UpdatedAt, &item.Profile, &item.WorkspacePath, &item.Preview, &item.LastMessageAt); err != nil {
			return nil, err
		}
		item.Preview = truncatePreview(item.Preview, 100)
		sessions = append(sessions, item)
	}
	return sessions, rows.Err()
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
