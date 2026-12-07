package memory

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

type Embedder interface {
	Encode(text string, normalize bool) ([]float32, error)
}

type LongTerm struct {
	DB          *sql.DB
	MaxMemories int
	TTLDays     int
	Embedder    Embedder
	mu          sync.Mutex
	writeCount  int64
}

var categoryTTL = map[string]int{
	"note": 90, "task_progress": 90, "error_pattern": 90, "conversation": 90,
}

var categoryHalfLife = map[string]int{
	"note": 48, "task_progress": 48, "error_pattern": 48, "conversation": 48,
}

func NewLongTerm(db *sql.DB, maxMemories, ttlDays int, embedder Embedder) (*LongTerm, error) {
	if maxMemories <= 0 {
		maxMemories = 1000
	}
	if ttlDays <= 0 {
		ttlDays = 90
	}
	instance := &LongTerm{DB: db, MaxMemories: maxMemories, TTLDays: ttlDays, Embedder: embedder}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS memory_embeddings (
		memory_id INTEGER PRIMARY KEY,
		vector BLOB NOT NULL
	)`); err != nil {
		return nil, err
	}
	return instance, nil
}

func (l *LongTerm) WriteCounter() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.writeCount
}

func (l *LongTerm) SaveText(sessionID, content, category string, importance float64, metadata map[string]any) (int64, error) {
	var vector []float32
	if l.Embedder != nil {
		encoded, err := l.Embedder.Encode(embeddingText(content, metadata), true)
		if err == nil {
			vector = encoded
		}
	}
	return l.Save(sessionID, content, category, importance, metadata, vector)
}

func embeddingText(content string, metadata map[string]any) string {
	if metadata != nil {
		if context, ok := metadata["context"].(string); ok && context != "" {
			return content + "\n" + context
		}
	}
	return content
}

func (l *LongTerm) Save(sessionID, content, category string, importance float64, metadata map[string]any, vector []float32) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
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
	var existingChroma sql.NullString
	err := l.DB.QueryRow("SELECT id, importance, chroma_id FROM long_term_memories WHERE content = ? AND category = ?",
		content, category).Scan(&existingID, &existingImportance, &existingChroma)
	metadataJSON, _ := json.Marshal(metadataOrEmpty(metadata))
	if err == nil {
		boosted := math.Min(existingImportance+0.05, 1)
		newImportance := math.Max(boosted, importance)
		if _, err := l.DB.Exec("UPDATE long_term_memories SET importance = ?, last_accessed_at = datetime('now') WHERE id = ?",
			newImportance, existingID); err != nil {
			return 0, err
		}
		if vector != nil {
			l.storeVectorLocked(existingID, vector)
		}
		return existingID, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	chromaID := randomID()
	result, err := l.DB.Exec(`INSERT INTO long_term_memories
		(session_id, category, content, importance, metadata_json, chroma_id)
		VALUES (?, ?, ?, ?, ?, ?)`, sessionID, category, content, importance, string(metadataJSON), chromaID)
	if err != nil {
		return 0, err
	}
	rowID, _ := result.LastInsertId()
	if vector != nil {
		l.storeVectorLocked(rowID, vector)
	}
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

func (l *LongTerm) storeVectorLocked(id int64, vector []float32) {
	raw := make([]byte, len(vector)*4)
	for index, value := range vector {
		binary.LittleEndian.PutUint32(raw[index*4:], math.Float32bits(value))
	}
	_, _ = l.DB.Exec("INSERT OR REPLACE INTO memory_embeddings (memory_id, vector) VALUES (?, ?)", id, raw)
}

func decodeVector(raw []byte) []float32 {
	out := make([]float32, len(raw)/4)
	for index := range out {
		out[index] = math.Float32frombits(binary.LittleEndian.Uint32(raw[index*4:]))
	}
	return out
}

func randomID() string {
	const alphabet = "0123456789abcdef"
	raw := make([]byte, 16)
	now := time.Now().UnixNano()
	for index := range raw {
		raw[index] = alphabet[(int(now>>uint(index*3))^index*7)&15]
	}
	return string(raw)
}

func (l *LongTerm) SearchText(query, category string, limit int, minSimilarity float64) ([]map[string]any, error) {
	if l.Embedder != nil {
		vector, err := l.Embedder.Encode(query, true)
		if err == nil {
			return l.Search(vector, category, limit, minSimilarity)
		}
	}
	return l.searchLexical(query, category, limit, minSimilarity)
}

func (l *LongTerm) Search(queryVector []float32, category string, limit int, minSimilarity float64) ([]map[string]any, error) {
	if limit <= 0 {
		limit = 5
	}
	if len(queryVector) == 0 {
		sqlText := "SELECT * FROM long_term_memories WHERE superseded_by IS NULL"
		args := []any{}
		if category != "" {
			sqlText += " AND category = ?"
			args = append(args, category)
		}
		sqlText += " ORDER BY created_at DESC LIMIT ?"
		args = append(args, limit)
		rows, err := l.DB.Query(sqlText, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		results, err := scanRows(rows)
		if err != nil {
			return nil, err
		}
		l.touch(results)
		return results, nil
	}

	sqlText := `SELECT m.*, e.vector FROM long_term_memories m
		JOIN memory_embeddings e ON e.memory_id = m.id
		WHERE m.superseded_by IS NULL`
	args := []any{}
	if category != "" {
		sqlText += " AND m.category = ?"
		args = append(args, category)
	}
	rows, err := l.DB.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scored := []scoredMemory{}
	normQuery := norm(queryVector)
	if normQuery == 0 {
		return []map[string]any{}, nil
	}
	for rows.Next() {
		row, vector, err := scanRowWithVector(rows)
		if err != nil {
			return nil, err
		}
		sim := cosine(queryVector, vector, normQuery)
		if sim < minSimilarity {
			continue
		}
		score := sim*0.55 + effectiveImportance(row)*0.25 + decay(row)*0.20
		row["_score"] = math.Round(score*1000) / 1000
		scored = append(scored, scoredMemory{score: score, row: row})
	}
	sortScored(scored)
	results := []map[string]any{}
	for index, item := range scored {
		if index >= limit {
			break
		}
		results = append(results, item.row)
	}
	l.touch(results)
	return results, nil
}

func (l *LongTerm) searchLexical(query, category string, limit int, minSimilarity float64) ([]map[string]any, error) {
	if limit <= 0 {
		limit = 5
	}
	sqlText := "SELECT * FROM long_term_memories WHERE superseded_by IS NULL"
	args := []any{}
	if category != "" {
		sqlText += " AND category = ?"
		args = append(args, category)
	}
	rows, err := l.DB.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scored := []scoredMemory{}
	for rows.Next() {
		row, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		content, _ := row["content"].(string)
		sim := lexicalSimilarity(query, content)
		if sim < minSimilarity && !strings.Contains(content, query) {
			continue
		}
		if strings.Contains(content, query) && sim < minSimilarity {
			sim = minSimilarity
		}
		score := sim*0.55 + effectiveImportance(row)*0.25 + decay(row)*0.20
		row["_score"] = math.Round(score*1000) / 1000
		scored = append(scored, scoredMemory{score: score, row: row})
	}
	sortScored(scored)
	results := []map[string]any{}
	for index, item := range scored {
		if index >= limit {
			break
		}
		results = append(results, item.row)
	}
	l.touch(results)
	return results, nil
}

type scoredMemory struct {
	score float64
	row   map[string]any
}

func sortScored(items []scoredMemory) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].score > items[j-1].score; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func lexicalSimilarity(query, content string) float64 {
	queryTokens := charBigrams(query)
	if len(queryTokens) == 0 {
		return 0
	}
	contentTokens := charBigrams(content)
	matched := 0
	for token := range queryTokens {
		if _, ok := contentTokens[token]; ok {
			matched++
		}
	}
	return float64(matched) / float64(len(queryTokens))
}

func charBigrams(text string) map[string]struct{} {
	runes := []rune(strings.ToLower(text))
	out := map[string]struct{}{}
	for index := 0; index+1 < len(runes); index++ {
		if runes[index] == ' ' || runes[index+1] == ' ' {
			continue
		}
		out[string(runes[index:index+2])] = struct{}{}
	}
	return out
}

func norm(vector []float32) float64 {
	sum := 0.0
	for _, value := range vector {
		sum += float64(value * value)
	}
	return math.Sqrt(sum)
}

func cosine(a, b []float32, normA float64) float64 {
	if len(a) != len(b) {
		return 0
	}
	dot := 0.0
	for index := range a {
		dot += float64(a[index] * b[index])
	}
	normB := norm(b)
	if normB == 0 {
		return 0
	}
	return dot / (normA * normB)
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

func scanRowWithVector(rows *sql.Rows) (map[string]any, []float32, error) {
	columns, _ := rows.Columns()
	values := make([]any, len(columns))
	pointers := make([]any, len(columns))
	for index := range values {
		pointers[index] = &values[index]
	}
	if err := rows.Scan(pointers...); err != nil {
		return nil, nil, err
	}
	row := map[string]any{}
	var vector []float32
	for index, column := range columns {
		if column == "vector" {
			if raw, ok := values[index].([]byte); ok {
				vector = decodeVector(raw)
			}
			continue
		}
		row[column] = normalizeSQLValue(values[index])
	}
	return row, vector, nil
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

func decay(row map[string]any) float64 {
	halfLife, ok := categoryHalfLife[stringValue(row["category"])]
	if !ok {
		return 1
	}
	reference := stringValue(row["last_accessed_at"])
	if reference == "" {
		reference = stringValue(row["created_at"])
	}
	parsed, err := parseDBTime(reference)
	if err != nil {
		return 1
	}
	hours := time.Since(parsed).Hours()
	return math.Pow(2, -hours/float64(halfLife))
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

func (l *LongTerm) touch(results []map[string]any) {
	ids := []any{}
	for _, row := range results {
		if id, ok := row["id"].(int64); ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := append([]any{}, ids...)
	_, _ = l.DB.Exec("UPDATE long_term_memories SET last_accessed_at = datetime('now'), access_count = COALESCE(access_count, 0) + 1 WHERE id IN ("+placeholders+")", args...)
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
		_, _ = l.DB.Exec("DELETE FROM memory_embeddings WHERE memory_id IN ("+placeholders+")", args...)
	}
	l.cleanupExpiredLocked()
}

func (l *LongTerm) compactLowScoreLocked() {
	rows, err := l.DB.Query(`SELECT category, COUNT(*) FROM long_term_memories
		WHERE importance BETWEEN 0.3 AND 0.6 GROUP BY category HAVING COUNT(*) > 5`)
	if err != nil {
		return
	}
	categories := []string{}
	for rows.Next() {
		var category string
		var count int
		if err := rows.Scan(&category, &count); err == nil {
			categories = append(categories, category)
		}
	}
	rows.Close()
	for _, category := range categories {
		entryRows, err := l.DB.Query(`SELECT id, content, importance FROM long_term_memories
			WHERE category = ? AND importance BETWEEN 0.3 AND 0.6 ORDER BY created_at ASC`, category)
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
			_, _ = l.DB.Exec("DELETE FROM memory_embeddings WHERE memory_id = ?", entry.id)
		}
		_, _ = l.DB.Exec(`INSERT INTO long_term_memories
			(session_id, category, content, importance, metadata_json, chroma_id)
			VALUES ('system', ?, ?, ?, '{}', ?)`,
			category, "[合并记忆] "+merged, math.Min(total/float64(len(merge)), 0.6), randomID())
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
	_, _ = l.DB.Exec("DELETE FROM memory_embeddings WHERE memory_id IN ("+placeholders+")", args...)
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
	_, _ = l.DB.Exec("DELETE FROM memory_embeddings WHERE memory_id = ?", memoryID)
	_, err := l.DB.Exec("DELETE FROM long_term_memories WHERE id = ?", memoryID)
	return err
}

func (l *LongTerm) ClearAll() error {
	_, _ = l.DB.Exec("DELETE FROM memory_embeddings")
	_, err := l.DB.Exec("DELETE FROM long_term_memories")
	return err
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

func (l *LongTerm) ListPending(status string, limit int) ([]map[string]any, error) {
	if status == "" {
		status = "pending"
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := l.DB.Query(`SELECT id, scope, workspace_path, kind, category, content, context,
		importance, source, source_ids, status, created_at FROM pending_memories
		WHERE status = ? ORDER BY id DESC LIMIT ?`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, importance float64
		var scope, workspace, kind, category, content, context, source, sourceIDs, statusValue, createdAt string
		if err := rows.Scan(&id, &scope, &workspace, &kind, &category, &content, &context,
			&importance, &source, &sourceIDs, &statusValue, &createdAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id": int64(id), "scope": scope, "workspace_path": workspace, "kind": kind,
			"category": category, "content": content, "context": context,
			"importance": importance, "source": source, "source_ids": sourceIDs,
			"status": statusValue, "created_at": createdAt,
		})
	}
	return out, rows.Err()
}

func (l *LongTerm) GetPending(pendingID int64) (map[string]any, error) {
	var id, importance float64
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
		"id": int64(id), "scope": scope, "workspace_path": workspace, "kind": kind,
		"category": category, "content": content, "context": context,
		"importance": importance, "source": source, "source_ids": sourceIDs,
		"status": statusValue, "created_at": createdAt,
	}, nil
}

func (l *LongTerm) SetPendingStatus(pendingID int64, status string) error {
	_, err := l.DB.Exec("UPDATE pending_memories SET status = ? WHERE id = ?", status, pendingID)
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
	if row["scope"] == "project" {
		workspace, _ := row["workspace_path"].(string)
		if workspace == "" {
			return map[string]any{"status": "error", "error": "project-scope pending row has no workspace_path"}, nil
		}
		project, err := NewProjectMemory(workspace)
		if err != nil {
			return map[string]any{"status": "error", "error": fmt.Sprintf("project write failed: %v", err)}, nil
		}
		kind, _ := row["kind"].(string)
		if kind == "" {
			kind = "memo"
		}
		if _, err := project.AddEntry(kind, stringValue(row["content"]), ""); err != nil {
			return map[string]any{"status": "error", "error": fmt.Sprintf("project write failed: %v", err)}, nil
		}
		_ = l.SetPendingStatus(pendingID, "approved")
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
	memoryID, err := l.Save("curator", content, category, importance, metadata, nil)
	if err != nil {
		return map[string]any{"status": "error", "error": err.Error()}, nil
	}
	if raw, ok := row["source_ids"].(string); ok && raw != "" {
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

func (l *LongTerm) RecentNoteMemories(days, limit int) ([]map[string]any, error) {
	if days <= 0 {
		days = 7
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := l.DB.Query(`SELECT id, session_id, category, content, importance, access_count, created_at
		FROM long_term_memories
		WHERE category IN ('note', 'task_progress', 'error_pattern', 'conversation')
		AND superseded_by IS NULL
		AND datetime(created_at) > datetime('now', ?)
		ORDER BY created_at ASC LIMIT ?`, "-"+itoaInt(days)+" days", limit)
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

func (l *LongTerm) AddPending(content, scope, workspace, kind, category string, importance float64, source string, sourceIDs []int64) (int64, error) {
	var duplicate int64
	_ = l.DB.QueryRow("SELECT id FROM pending_memories WHERE content = ? AND status = 'pending'", content).Scan(&duplicate)
	if duplicate != 0 {
		return 0, nil
	}
	rawIDs, _ := json.Marshal(sourceIDs)
	result, err := l.DB.Exec(`INSERT INTO pending_memories
		(scope, workspace_path, kind, category, content, context, importance, source, source_ids, status)
		VALUES (?, ?, ?, ?, ?, '', ?, ?, ?, 'pending')`,
		scope, workspace, kind, category, content, importance, source, string(rawIDs))
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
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
