package memory

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

type LongTerm struct {
	DB          *sql.DB
	MaxMemories int
	TTLDays     int
	mu          sync.Mutex
	writeCount  int64
}

var categoryTTL = map[string]int{
	"note": 90, "task_progress": 90, "error_pattern": 90, "conversation": 90,
}

func NewLongTerm(db *sql.DB, maxMemories, ttlDays int) (*LongTerm, error) {
	if maxMemories <= 0 {
		maxMemories = 1000
	}
	if ttlDays <= 0 {
		ttlDays = 90
	}
	return &LongTerm{DB: db, MaxMemories: maxMemories, TTLDays: ttlDays}, nil
}

func (l *LongTerm) WriteCounter() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.writeCount
}

func (l *LongTerm) SaveText(sessionID, content, category string, importance float64, metadata map[string]any) (int64, error) {
	return l.Save(sessionID, content, category, importance, metadata)
}

func (l *LongTerm) Save(sessionID, content, category string, importance float64, metadata map[string]any) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	content = MaskText(content)
	if category == "" {
		category = "general"
	}
	var count int
	_ = l.DB.QueryRow("SELECT COUNT(*) FROM long_term_memories").Scan(&count)
	if count >= int(float64(l.MaxMemories)*1.1) {
		l.evictLocked()
	}
	var existingID int64
	var existingImportance float64
	err := l.DB.QueryRow("SELECT id, importance FROM long_term_memories WHERE content = ? AND category = ? AND session_id = ? AND superseded_by IS NULL",
		content, category, sessionID).Scan(&existingID, &existingImportance)
	metadataJSON, _ := json.Marshal(metadataOrEmpty(metadata))
	if err == nil {
		boosted := math.Min(existingImportance+0.05, 1)
		newImportance := math.Max(boosted, importance)
		if _, err := l.DB.Exec("UPDATE long_term_memories SET importance = ?, last_accessed_at = datetime('now') WHERE id = ?",
			newImportance, existingID); err != nil {
			return 0, err
		}
		return existingID, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	result, err := l.DB.Exec(`INSERT INTO long_term_memories
		(session_id, category, content, importance, metadata_json)
		VALUES (?, ?, ?, ?, ?)`, sessionID, category, content, importance, string(metadataJSON))
	if err != nil {
		return 0, err
	}
	rowID, _ := result.LastInsertId()
	l.writeCount++
	_ = l.DB.QueryRow("SELECT COUNT(*) FROM long_term_memories").Scan(&count)
	if count > l.MaxMemories {
		l.evictLocked()
	}
	return rowID, nil
}

func metadataOrEmpty(metadata map[string]any) map[string]any {
	if metadata == nil {
		return map[string]any{}
	}
	return metadata
}

func scanRows(rows *sql.Rows) ([]map[string]any, error) {
	columns, _ := rows.Columns()
	out := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for index := range values {
			pointers[index] = &values[index]
		}
		if err := rows.Scan(pointers...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for index, column := range columns {
			row[column] = normalizeSQLValue(values[index])
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func scanRow(rows *sql.Rows) (map[string]any, error) {
	columns, _ := rows.Columns()
	values := make([]any, len(columns))
	pointers := make([]any, len(columns))
	for index := range values {
		pointers[index] = &values[index]
	}
	if err := rows.Scan(pointers...); err != nil {
		return nil, err
	}
	row := map[string]any{}
	for index, column := range columns {
		row[column] = normalizeSQLValue(values[index])
	}
	return row, nil
}

func normalizeSQLValue(value any) any {
	if raw, ok := value.([]byte); ok {
		return string(raw)
	}
	return value
}

func effectiveImportance(row map[string]any) float64 {
	base := floatValue(row["importance"], 0.5)
	access := floatValue(row["access_count"], 0)
	return math.Min(1, base+0.1*math.Min(2, math.Log(1+access)))
}

func parseDBTime(value string) (time.Time, error) {
	layouts := []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05"}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("bad time %q", value)
}

func floatValue(value any, fallback float64) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	default:
		return fallback
	}
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func (l *LongTerm) evictLocked() {
	l.compactLowScoreLocked()
	var count int
	_ = l.DB.QueryRow("SELECT COUNT(*) FROM long_term_memories").Scan(&count)
	if count <= l.MaxMemories {
		return
	}
	excess := count - l.MaxMemories
	rows, err := l.DB.Query(`SELECT id FROM long_term_memories
		WHERE id NOT IN (SELECT source_id FROM active_preferences WHERE source_id IS NOT NULL)
		ORDER BY (importance + 0.1 * MIN(2.0, LOG(1 + COALESCE(access_count, 0)))) * 0.6
		+ POWER(0.5, (julianday('now') - julianday(COALESCE(last_accessed_at, created_at))) * 24.0 / 48.0) * 0.4 ASC
		LIMIT ?`, excess)
	if err != nil {
		return
	}
	ids := []any{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		args := append([]any{}, ids...)
		_, _ = l.DB.Exec("DELETE FROM long_term_memories WHERE id IN ("+placeholders+")", args...)
	}
	l.cleanupExpiredLocked()
}

func (l *LongTerm) compactLowScoreLocked() {
	rows, err := l.DB.Query(`SELECT session_id,category FROM long_term_memories
		WHERE importance BETWEEN 0.3 AND 0.6 AND category!='preference' AND superseded_by IS NULL AND session_id IN (SELECT session_id FROM conversation_sessions) GROUP BY session_id,category HAVING COUNT(*) > 5`)
	if err != nil {
		return
	}
	type bucket struct{ session, category string }
	var buckets []bucket
	for rows.Next() {
		var b bucket
		if rows.Scan(&b.session, &b.category) == nil {
			buckets = append(buckets, b)
		}
	}
	rows.Close()
	for _, b := range buckets {
		entryRows, err := l.DB.Query(`SELECT id, content, importance FROM long_term_memories
			WHERE session_id=? AND category = ? AND superseded_by IS NULL AND importance BETWEEN 0.3 AND 0.6 ORDER BY created_at ASC,id`, b.session, b.category)
		if err != nil {
			continue
		}
		type item struct {
			id         int64
			content    string
			importance float64
		}
		items := []item{}
		for entryRows.Next() {
			var current item
			if err := entryRows.Scan(&current.id, &current.content, &current.importance); err == nil {
				items = append(items, current)
			}
		}
		entryRows.Close()
		if len(items) <= 5 {
			continue
		}
		merge := items[:len(items)-3]
		parts := []string{}
		total := 0.0
		for _, entry := range merge {
			parts = append(parts, entry.content)
			total += entry.importance
		}
		merged := strings.Join(parts, "; ")
		if len([]rune(merged)) > 1000 {
			merged = string([]rune(merged)[:1000])
		}
		for _, entry := range merge {
			_, _ = l.DB.Exec("DELETE FROM long_term_memories WHERE id = ?", entry.id)
		}
		_, _ = l.DB.Exec(`INSERT INTO long_term_memories
			(session_id, category, content, importance, metadata_json)
			VALUES (?, ?, ?, ?, '{}')`,
			b.session, b.category, "[合并记忆] "+merged, math.Min(total/float64(len(merge)), 0.6))
		l.writeCount++
	}
}

func (l *LongTerm) cleanupExpiredLocked() {
	rows, err := l.DB.Query(`SELECT id, category, COALESCE(last_accessed_at, created_at) FROM long_term_memories`)
	if err != nil {
		return
	}
	ids := []any{}
	now := time.Now()
	for rows.Next() {
		var id int64
		var category, reference string
		if err := rows.Scan(&id, &category, &reference); err != nil {
			continue
		}
		ttl, ok := categoryTTL[category]
		if !ok {
			continue
		}
		parsed, err := parseDBTime(reference)
		if err != nil {
			continue
		}
		if now.Sub(parsed).Hours()/24 > float64(ttl) {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := append([]any{}, ids...)
	_, _ = l.DB.Exec("DELETE FROM long_term_memories WHERE id IN ("+placeholders+")", args...)
}

func (l *LongTerm) ListRecent(limit int) ([]map[string]any, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := l.DB.Query(`SELECT id, category, content, importance, access_count, created_at, last_accessed_at
		FROM long_term_memories ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var category, content, createdAt string
		var importance float64
		var accessCount sql.NullInt64
		var lastAccessed sql.NullString
		if err := rows.Scan(&id, &category, &content, &importance, &accessCount, &createdAt, &lastAccessed); err != nil {
			return nil, err
		}
		row := map[string]any{
			"id": id, "category": category, "content": content, "importance": importance,
			"access_count": accessCount.Int64, "created_at": createdAt,
			"last_accessed_at": nil,
		}
		if lastAccessed.Valid {
			row["last_accessed_at"] = lastAccessed.String
		}
		row["effective_importance"] = math.Round(effectiveImportance(row)*1000) / 1000
		out = append(out, row)
	}
	return out, rows.Err()
}

func (l *LongTerm) MarkSuperseded(oldID, newID int64) error {
	_, err := l.DB.Exec("UPDATE long_term_memories SET superseded_by = ? WHERE id = ? AND superseded_by IS NULL", newID, oldID)
	return err
}

func (l *LongTerm) Delete(memoryID int64) error {
	_, err := l.DB.Exec("DELETE FROM long_term_memories WHERE id = ?", memoryID)
	return err
}

func (l *LongTerm) ClearAll() error {
	tx, err := l.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{"DELETE FROM active_preferences", "DELETE FROM pending_memories", "DELETE FROM long_term_memories"} {
		if _, err = tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (l *LongTerm) Stats() map[string]any {
	var total, neverAccessed, pending int
	_ = l.DB.QueryRow("SELECT COUNT(*) FROM long_term_memories").Scan(&total)
	_ = l.DB.QueryRow("SELECT COUNT(*) FROM long_term_memories WHERE last_accessed_at IS NULL").Scan(&neverAccessed)
	_ = l.DB.QueryRow("SELECT COUNT(*) FROM pending_memories WHERE status = 'pending'").Scan(&pending)
	return map[string]any{
		"total": total, "never_accessed": neverAccessed, "pending": pending,
	}
}

func (l *LongTerm) ListPending(status string, limit int, workspace ...string) ([]map[string]any, error) {
	if status == "" {
		status = "pending"
	}
	if limit <= 0 {
		limit = 50
	}
	filter := ""
	args := []any{status}
	if len(workspace) > 0 {
		filter = " AND workspace_path=?"
		args = append(args, workspace[0])
	}
	args = append(args, limit)
	rows, err := l.DB.Query(`SELECT id, scope, workspace_path, kind, category, content, context,
		importance, source, source_ids, status, created_at FROM pending_memories
		WHERE status = ?`+filter+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var importance float64
		var scope, workspace, kind, category, content, context, source, sourceIDs, statusValue, createdAt string
		if err := rows.Scan(&id, &scope, &workspace, &kind, &category, &content, &context,
			&importance, &source, &sourceIDs, &statusValue, &createdAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id": id, "scope": scope, "workspace_path": workspace, "kind": kind,
			"category": category, "content": content, "context": context,
			"importance": importance, "source": source, "source_ids": sourceIDs,
			"status": statusValue, "created_at": createdAt,
		})
	}
	return out, rows.Err()
}

func (l *LongTerm) GetPending(pendingID int64) (map[string]any, error) {
	var id int64
	var importance float64
	var scope, workspace, kind, category, content, context, source, sourceIDs, statusValue, createdAt string
	err := l.DB.QueryRow(`SELECT id, scope, workspace_path, kind, category, content, context,
		importance, source, source_ids, status, created_at FROM pending_memories WHERE id = ?`, pendingID).
		Scan(&id, &scope, &workspace, &kind, &category, &content, &context,
			&importance, &source, &sourceIDs, &statusValue, &createdAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": id, "scope": scope, "workspace_path": workspace, "kind": kind,
		"category": category, "content": content, "context": context,
		"importance": importance, "source": source, "source_ids": sourceIDs,
		"status": statusValue, "created_at": createdAt,
	}, nil
}

func (l *LongTerm) SetPendingStatus(pendingID int64, status string) error {
	result, err := l.DB.Exec("UPDATE pending_memories SET status = ? WHERE id = ? AND status='pending'", status, pendingID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrPreferenceChanged
	}
	return err
}

func (l *LongTerm) ApprovePending(pendingID int64) (map[string]any, error) {
	row, err := l.GetPending(pendingID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return map[string]any{"status": "error", "error": fmt.Sprintf("pending id %d not found", pendingID)}, nil
	}
	if row["status"] != "pending" {
		return map[string]any{"status": "error", "error": fmt.Sprintf("already %s", row["status"])}, nil
	}
	if row["source"] == "preference" {
		return map[string]any{"status": "error", "error": "confirm this preference from its workspace"}, nil
	}
	if row["scope"] == "project" {
		workspace, _ := row["workspace_path"].(string)
		if workspace == "" {
			return map[string]any{"status": "error", "error": "project-scope pending row has no workspace_path"}, nil
		}
		if row["source"] == "reflection" {
			var ids []int64
			if json.Unmarshal([]byte(stringValue(row["source_ids"])), &ids) != nil || len(ids) == 0 {
				return nil, ErrPreferenceChanged
			}
			var n int
			if err := l.DB.QueryRow(`SELECT COUNT(*) FROM long_term_memories m JOIN conversation_sessions s ON m.session_id=s.session_id WHERE s.workspace_path=? AND m.superseded_by IS NULL AND m.id IN (SELECT value FROM json_each(?))`, workspace, row["source_ids"]).Scan(&n); err != nil {
				return nil, err
			}
			if n != len(ids) {
				return nil, ErrPreferenceChanged
			}
		}
		project, err := NewProjectMemory(workspace)
		if err != nil {
			return map[string]any{"status": "error", "error": fmt.Sprintf("project write failed: %v", err)}, nil
		}
		kind, _ := row["kind"].(string)
		if kind == "" {
			kind = "memo"
		}
		if err := l.SetPendingStatus(pendingID, "approved"); err != nil {
			return nil, err
		}
		if _, err := project.AddEntry(kind, stringValue(row["content"]), stringValue(row["context"])); err != nil {
			_, _ = l.DB.Exec("UPDATE pending_memories SET status='pending' WHERE id=? AND status='approved'", pendingID)
			return map[string]any{"status": "error", "error": fmt.Sprintf("project write failed: %v", err)}, nil
		}
		return map[string]any{"status": "approved", "scope": "project", "target": project.Root}, nil
	}
	content := stringValue(row["content"])
	category := stringValue(row["category"])
	if category == "" {
		category = "fact"
	}
	metadata := map[string]any{}
	if context := stringValue(row["context"]); context != "" {
		metadata["context"] = context
	}
	importance := floatValue(row["importance"], 0.8)
	memoryID, err := l.Save("curator", content, category, importance, metadata)
	if err != nil {
		return map[string]any{"status": "error", "error": err.Error()}, nil
	}
	if raw, ok := row["source_ids"].(string); ok && raw != "" && row["source"] == "curator" {
		var ids []int64
		if json.Unmarshal([]byte(raw), &ids) == nil {
			for _, id := range ids {
				_ = l.MarkSuperseded(id, memoryID)
			}
		}
	}
	_ = l.SetPendingStatus(pendingID, "approved")
	return map[string]any{"status": "approved", "scope": "user", "memory_id": memoryID}, nil
}

func (l *LongTerm) StatsDetailed() (map[string]any, error) {
	var total, neverAccessed, superseded, pending int
	if err := l.DB.QueryRow("SELECT COUNT(*) FROM long_term_memories WHERE superseded_by IS NULL").Scan(&total); err != nil {
		return nil, err
	}
	byCategory := map[string]int{}
	rows, err := l.DB.Query(`SELECT category, COUNT(*) FROM long_term_memories
		WHERE superseded_by IS NULL GROUP BY category`)
	if err == nil {
		for rows.Next() {
			var category string
			var count int
			if err := rows.Scan(&category, &count); err == nil {
				byCategory[category] = count
			}
		}
		rows.Close()
	}
	_ = l.DB.QueryRow(`SELECT COUNT(*) FROM long_term_memories
		WHERE superseded_by IS NULL AND COALESCE(access_count, 0) = 0`).Scan(&neverAccessed)
	_ = l.DB.QueryRow("SELECT COUNT(*) FROM long_term_memories WHERE superseded_by IS NOT NULL").Scan(&superseded)
	_ = l.DB.QueryRow("SELECT COUNT(*) FROM pending_memories WHERE status = 'pending'").Scan(&pending)
	rate := 0.0
	if total > 0 {
		rate = math.Round(float64(neverAccessed)/float64(total)*1000) / 1000
	}
	return map[string]any{
		"total": total, "by_category": byCategory, "never_accessed": neverAccessed,
		"never_accessed_rate": rate, "superseded": superseded, "pending": pending,
	}, nil
}

func (l *LongTerm) RecentNoteMemories(days, limit int, workspace ...string) ([]map[string]any, error) {
	if days <= 0 {
		days = 7
	}
	if limit <= 0 {
		limit = 50
	}
	filter := ""
	args := []any{"-" + itoaInt(days) + " days"}
	if len(workspace) > 0 {
		filter = ` AND session_id IN (SELECT session_id FROM conversation_sessions WHERE workspace_path=?)`
		args = append(args, workspace[0])
	}
	args = append(args, limit)
	rows, err := l.DB.Query(`SELECT id, session_id, category, content, importance, access_count, created_at
		FROM long_term_memories
		WHERE category IN ('note', 'task_progress', 'error_pattern', 'conversation')
		AND superseded_by IS NULL
		AND datetime(created_at) > datetime('now', ?)`+filter+`
		ORDER BY created_at DESC,id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var sessionID, category, content, createdAt string
		var importance float64
		var accessCount int
		if err := rows.Scan(&id, &sessionID, &category, &content, &importance, &accessCount, &createdAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id": id, "session_id": sessionID, "category": category, "content": content,
			"importance": importance, "access_count": accessCount, "created_at": createdAt,
		})
	}
	return out, rows.Err()
}

func (l *LongTerm) ProposeProject(content, workspace, kind, tags, sessionID string) (int64, error) {
	if workspace == "" {
		return 0, fmt.Errorf("workspace unavailable")
	}
	return l.addPending(content, "project", workspace, kind, "fact", 0.85, "session:"+sessionID, nil, MaskText(tags))
}

func (l *LongTerm) AddPending(content, scope, workspace, kind, category string, importance float64, source string, sourceIDs []int64) (int64, error) {
	return l.addPending(content, scope, workspace, kind, category, importance, source, sourceIDs, "")
}

func (l *LongTerm) addPending(content, scope, workspace, kind, category string, importance float64, source string, sourceIDs []int64, detail string) (int64, error) {
	if sourceIDs == nil {
		sourceIDs = []int64{}
	}
	rawIDs, _ := json.Marshal(sourceIDs)
	var id int64
	err := l.DB.QueryRow(`INSERT INTO pending_memories(scope, workspace_path, kind, category, content, context, importance, source, source_ids)
 SELECT ?,?,?,?,?,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM pending_memories WHERE content=? AND scope=? AND workspace_path=? AND kind=? AND status='pending') RETURNING id`, scope, workspace, kind, category, content, detail, importance, source, string(rawIDs), content, scope, workspace, kind).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return id, err
}

func itoaInt(value int) string {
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
