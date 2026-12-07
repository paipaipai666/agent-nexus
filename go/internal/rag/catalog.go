package rag

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Catalog struct {
	DB *sql.DB
}

func NewCatalog(db *sql.DB) (*Catalog, error) {
	catalog := &Catalog{DB: db}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS go_vectors (
		collection TEXT NOT NULL,
		id TEXT NOT NULL,
		embedding BLOB NOT NULL,
		document TEXT NOT NULL DEFAULT '',
		metadata_json TEXT NOT NULL DEFAULT '{}',
		PRIMARY KEY (collection, id)
	)`); err != nil {
		return nil, err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_go_vectors_collection ON go_vectors(collection)`); err != nil {
		return nil, err
	}
	return catalog, nil
}

var collectionSanitizer = regexp.MustCompile(`[^0-9A-Za-z_.-]+`)

func CollectionName(prefix, defaultNamespace, namespace string) string {
	normalized := strings.Trim(collectionSanitizer.ReplaceAllString(strings.TrimSpace(namespace), "_"), "_.-")
	if normalized == "" {
		normalized = defaultNamespace
	}
	return prefix + normalized
}

func (c *Catalog) EnsureKnowledgeBase(namespace, prefix, defaultNamespace string) (KnowledgeBase, error) {
	existing, err := c.GetKnowledgeBase(namespace)
	if err != nil {
		return KnowledgeBase{}, err
	}
	if existing != nil {
		return *existing, nil
	}
	collection := CollectionName(prefix, defaultNamespace, namespace)
	now := time.Now().UTC().Format("2006-01-02T15:04:05+00:00")
	record := KnowledgeBase{
		KBID: collection, Namespace: namespace, DisplayName: namespace,
		CollectionName: collection, Description: "", Metadata: map[string]any{},
		CreatedAt: now, UpdatedAt: now,
	}
	_, err = c.DB.Exec(`INSERT INTO knowledge_bases
		(kb_id, namespace, display_name, collection_name, description, metadata_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, '{}', ?, ?)
		ON CONFLICT(kb_id) DO NOTHING`,
		record.KBID, record.Namespace, record.DisplayName, record.CollectionName, record.Description, now, now)
	return record, err
}

func (c *Catalog) GetKnowledgeBase(namespace string) (*KnowledgeBase, error) {
	row := c.DB.QueryRow(`SELECT kb_id, namespace, display_name, collection_name, description,
		metadata_json, created_at, updated_at FROM knowledge_bases WHERE namespace = ?`, namespace)
	return scanKB(row)
}

func scanKB(row interface{ Scan(...any) error }) (*KnowledgeBase, error) {
	var kb KnowledgeBase
	var metadata string
	if err := row.Scan(&kb.KBID, &kb.Namespace, &kb.DisplayName, &kb.CollectionName,
		&kb.Description, &metadata, &kb.CreatedAt, &kb.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	kb.Metadata = decodeMetadata(metadata)
	return &kb, nil
}

func (c *Catalog) ListKnowledgeBases() ([]KnowledgeBase, error) {
	rows, err := c.DB.Query(`SELECT kb_id, namespace, display_name, collection_name, description,
		metadata_json, created_at, updated_at FROM knowledge_bases ORDER BY namespace`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KnowledgeBase{}
	for rows.Next() {
		kb, err := scanKB(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *kb)
	}
	return out, rows.Err()
}

func (c *Catalog) UpsertDocument(document Document) error {
	metadata, _ := json.Marshal(document.Metadata)
	sections, _ := json.Marshal(document.Sections)
	now := time.Now().UTC().Format("2006-01-02T15:04:05+00:00")
	_, err := c.DB.Exec(`INSERT INTO source_documents
		(document_id, kb_id, source_id, source_uri, document_version, content, raw_text,
		 indexed_text, sparse_text, sections_json, metadata_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(document_id) DO UPDATE SET
			source_uri = excluded.source_uri, content = excluded.content,
			raw_text = excluded.raw_text, indexed_text = excluded.indexed_text,
			sparse_text = excluded.sparse_text, sections_json = excluded.sections_json,
			metadata_json = excluded.metadata_json, updated_at = excluded.updated_at`,
		document.DocumentID, document.KBID, document.SourceID, document.SourceURI,
		document.DocumentVersion, document.Content, document.RawText, document.IndexedText,
		document.SparseText, string(sections), string(metadata), now, now)
	return err
}

func (c *Catalog) UpsertChunks(chunks []Chunk) error {
	if len(chunks) == 0 {
		return nil
	}
	tx, err := c.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format("2006-01-02T15:04:05+00:00")
	for _, chunk := range chunks {
		metadata, _ := json.Marshal(chunk.Metadata)
		if _, err := tx.Exec(`INSERT INTO document_chunks
			(chunk_id, kb_id, document_id, document_version, chunk_index, text, raw_text,
			 indexed_text, sparse_text, section_index, page_number, metadata_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(chunk_id) DO UPDATE SET text = excluded.text,
				raw_text = excluded.raw_text, indexed_text = excluded.indexed_text,
				sparse_text = excluded.sparse_text, section_index = excluded.section_index,
				page_number = excluded.page_number, metadata_json = excluded.metadata_json,
				updated_at = excluded.updated_at`,
			chunk.ChunkID, chunk.KBID, chunk.DocumentID, chunk.DocumentVersion, chunk.ChunkIndex,
			chunk.Text, chunk.RawText, chunk.IndexedText, chunk.SparseText,
			nullableInt(chunk.SectionIndex), nullableInt(chunk.PageNumber), string(metadata), now, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (c *Catalog) ListChunks(kbID string) ([]Chunk, error) {
	rows, err := c.DB.Query(`SELECT chunk_id, kb_id, document_id, document_version, chunk_index,
		text, raw_text, indexed_text, sparse_text, section_index, page_number, metadata_json,
		created_at, updated_at FROM document_chunks WHERE kb_id = ? ORDER BY document_id, chunk_index`, kbID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Chunk{}
	for rows.Next() {
		var chunk Chunk
		var metadata string
		var section, page sql.NullInt64
		if err := rows.Scan(&chunk.ChunkID, &chunk.KBID, &chunk.DocumentID, &chunk.DocumentVersion,
			&chunk.ChunkIndex, &chunk.Text, &chunk.RawText, &chunk.IndexedText, &chunk.SparseText,
			&section, &page, &metadata, &chunk.CreatedAt, &chunk.UpdatedAt); err != nil {
			return nil, err
		}
		if section.Valid {
			value := int(section.Int64)
			chunk.SectionIndex = &value
		}
		if page.Valid {
			value := int(page.Int64)
			chunk.PageNumber = &value
		}
		chunk.Metadata = decodeMetadata(metadata)
		out = append(out, chunk)
	}
	return out, rows.Err()
}

func (c *Catalog) ListDocuments(kbID string) ([]Document, error) {
	query := `SELECT document_id, kb_id, source_id, source_uri, document_version, content,
		raw_text, indexed_text, sparse_text, sections_json, metadata_json, created_at, updated_at
		FROM source_documents`
	args := []any{}
	if kbID != "" {
		query += " WHERE kb_id = ?"
		args = append(args, kbID)
	}
	query += " ORDER BY source_uri, created_at"
	rows, err := c.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Document{}
	for rows.Next() {
		var document Document
		var sections, metadata string
		if err := rows.Scan(&document.DocumentID, &document.KBID, &document.SourceID,
			&document.SourceURI, &document.DocumentVersion, &document.Content, &document.RawText,
			&document.IndexedText, &document.SparseText, &sections, &metadata,
			&document.CreatedAt, &document.UpdatedAt); err != nil {
			return nil, err
		}
		document.Metadata = decodeMetadata(metadata)
		_ = json.Unmarshal([]byte(sections), &document.Sections)
		if document.Sections == nil {
			document.Sections = []any{}
		}
		out = append(out, document)
	}
	return out, rows.Err()
}

func (c *Catalog) DeleteDocument(documentID string) error {
	rows, err := c.DB.Query("SELECT chunk_id FROM document_chunks WHERE document_id = ?", documentID)
	if err != nil {
		return err
	}
	chunkIDs := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			chunkIDs = append(chunkIDs, id)
		}
	}
	rows.Close()
	if _, err := c.DB.Exec("DELETE FROM document_chunks WHERE document_id = ?", documentID); err != nil {
		return err
	}
	if _, err := c.DB.Exec("DELETE FROM source_documents WHERE document_id = ?", documentID); err != nil {
		return err
	}
	for _, id := range chunkIDs {
		_, _ = c.DB.Exec("DELETE FROM go_vectors WHERE id = ?", id)
	}
	return nil
}

func (c *Catalog) ChunksByIDs(chunkIDs []string) (map[string]Chunk, error) {
	out := map[string]Chunk{}
	if len(chunkIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(chunkIDs))
	args := make([]any, len(chunkIDs))
	for index, id := range chunkIDs {
		placeholders[index] = "?"
		args[index] = id
	}
	rows, err := c.DB.Query(`SELECT chunk_id, kb_id, document_id, document_version, chunk_index,
		text, raw_text, indexed_text, sparse_text, section_index, page_number, metadata_json,
		created_at, updated_at FROM document_chunks WHERE chunk_id IN (`+strings.Join(placeholders, ",")+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var chunk Chunk
		var metadata string
		var section, page sql.NullInt64
		if err := rows.Scan(&chunk.ChunkID, &chunk.KBID, &chunk.DocumentID, &chunk.DocumentVersion,
			&chunk.ChunkIndex, &chunk.Text, &chunk.RawText, &chunk.IndexedText, &chunk.SparseText,
			&section, &page, &metadata, &chunk.CreatedAt, &chunk.UpdatedAt); err != nil {
			return nil, err
		}
		if section.Valid {
			value := int(section.Int64)
			chunk.SectionIndex = &value
		}
		if page.Valid {
			value := int(page.Int64)
			chunk.PageNumber = &value
		}
		chunk.Metadata = decodeMetadata(metadata)
		out[chunk.ChunkID] = chunk
	}
	return out, rows.Err()
}

func (c *Catalog) ChunkCount(kbID string) (int, error) {
	var count int
	err := c.DB.QueryRow("SELECT COUNT(*) FROM document_chunks WHERE kb_id = ?", kbID).Scan(&count)
	return count, err
}

func (c *Catalog) UpsertVector(collection, id string, vector []float32, document string, metadata map[string]any) error {
	raw := make([]byte, len(vector)*4)
	for index, value := range vector {
		binary.LittleEndian.PutUint32(raw[index*4:], math.Float32bits(value))
	}
	metadataJSON, _ := json.Marshal(metadata)
	_, err := c.DB.Exec(`INSERT OR REPLACE INTO go_vectors (collection, id, embedding, document, metadata_json)
		VALUES (?, ?, ?, ?, ?)`, collection, id, raw, document, string(metadataJSON))
	return err
}

func (c *Catalog) DeleteVectors(collection string, ids []string) error {
	for _, id := range ids {
		if _, err := c.DB.Exec("DELETE FROM go_vectors WHERE collection = ? AND id = ?", collection, id); err != nil {
			return err
		}
	}
	return nil
}

func (c *Catalog) QueryVectors(collection string, query []float32, limit int) ([]struct {
	ID    string
	Score float64
}, error) {
	rows, err := c.DB.Query("SELECT id, embedding FROM go_vectors WHERE collection = ?", collection)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	normQuery := vectorNorm(query)
	type scored struct {
		ID    string
		Score float64
	}
	results := []scored{}
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		vector := decodeVector(raw)
		score := cosineSimilarity(query, vector, normQuery)
		results = append(results, scored{ID: id, Score: score})
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	if limit <= 0 || limit > len(results) {
		limit = len(results)
	}
	out := make([]struct {
		ID    string
		Score float64
	}, limit)
	for index := 0; index < limit; index++ {
		out[index] = struct {
			ID    string
			Score float64
		}{ID: results[index].ID, Score: results[index].Score}
	}
	return out, rows.Err()
}

func (c *Catalog) VectorCount(collection string) (int, error) {
	var count int
	err := c.DB.QueryRow("SELECT COUNT(*) FROM go_vectors WHERE collection = ?", collection).Scan(&count)
	return count, err
}

func decodeVector(raw []byte) []float32 {
	out := make([]float32, len(raw)/4)
	for index := range out {
		out[index] = math.Float32frombits(binary.LittleEndian.Uint32(raw[index*4:]))
	}
	return out
}

func vectorNorm(vector []float32) float64 {
	sum := 0.0
	for _, value := range vector {
		sum += float64(value * value)
	}
	return math.Sqrt(sum)
}

func cosineSimilarity(a, b []float32, normA float64) float64 {
	if len(a) != len(b) || normA == 0 {
		return 0
	}
	dot := 0.0
	for index := range a {
		dot += float64(a[index] * b[index])
	}
	normB := vectorNorm(b)
	if normB == 0 {
		return 0
	}
	return dot / (normA * normB)
}

func decodeMetadata(raw string) map[string]any {
	if raw == "" {
		return map[string]any{}
	}
	var metadata map[string]any
	if err := json.Unmarshal([]byte(raw), &metadata); err != nil || metadata == nil {
		return map[string]any{}
	}
	return metadata
}

func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

var _ = fmt.Sprintf

func (c *Catalog) ListVectorIDs(collection string) ([]string, error) {
	rows, err := c.DB.Query("SELECT id FROM go_vectors WHERE collection = ?", collection)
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

type IngestionRun struct {
	RunID         string         `json:"run_id"`
	KBID          string         `json:"kb_id"`
	SourceURI     string         `json:"source_uri"`
	Status        string         `json:"status"`
	ErrorMessage  string         `json:"error_message"`
	DocumentsSeen int            `json:"documents_seen"`
	ChunksWritten int            `json:"chunks_written"`
	Metadata      map[string]any `json:"metadata"`
	StartedAt     string         `json:"started_at"`
	FinishedAt    *string        `json:"finished_at"`
	UpdatedAt     string         `json:"updated_at"`
}

func (c *Catalog) StartIngestionRun(namespace, sourceURI string) (IngestionRun, error) {
	kb, err := c.EnsureKnowledgeBase(namespace, "kb_", "default")
	if err != nil {
		return IngestionRun{}, err
	}
	run := IngestionRun{
		RunID: "ingest_" + digest24(namespace+sourceURI+time.Now().String()), KBID: kb.KBID,
		SourceURI: sourceURI, Status: "processing", Metadata: map[string]any{},
		StartedAt: time.Now().UTC().Format("2006-01-02T15:04:05+00:00"),
	}
	run.UpdatedAt = run.StartedAt
	metadata, _ := json.Marshal(run.Metadata)
	_, err = c.DB.Exec(`INSERT INTO ingestion_runs
		(run_id, kb_id, source_uri, status, error_message, documents_seen, chunks_written,
		 metadata_json, started_at, finished_at, updated_at)
		VALUES (?, ?, ?, ?, '', 0, 0, ?, ?, NULL, ?)`,
		run.RunID, run.KBID, run.SourceURI, run.Status, string(metadata), run.StartedAt, run.UpdatedAt)
	return run, err
}

func (c *Catalog) FinishIngestionRun(runID, status, errorMessage string, documentsSeen, chunksWritten int, metadata map[string]any) error {
	merged := map[string]any{}
	if existing, _ := c.GetIngestionRun(runID); existing != nil {
		for key, value := range existing.Metadata {
			merged[key] = value
		}
	}
	for key, value := range metadataOrEmptyMap(metadata) {
		merged[key] = value
	}
	raw, _ := json.Marshal(merged)
	now := time.Now().UTC().Format("2006-01-02T15:04:05+00:00")
	_, err := c.DB.Exec(`UPDATE ingestion_runs SET status = ?, error_message = ?,
		documents_seen = ?, chunks_written = ?, metadata_json = ?, finished_at = ?, updated_at = ?
		WHERE run_id = ?`, status, errorMessage, documentsSeen, chunksWritten, string(raw), now, now, runID)
	return err
}

func metadataOrEmptyMap(metadata map[string]any) map[string]any {
	if metadata == nil {
		return map[string]any{}
	}
	return metadata
}

func (c *Catalog) GetIngestionRun(runID string) (*IngestionRun, error) {
	row := c.DB.QueryRow(`SELECT run_id, kb_id, source_uri, status, error_message,
		documents_seen, chunks_written, metadata_json, started_at, finished_at, updated_at
		FROM ingestion_runs WHERE run_id = ?`, runID)
	return scanIngestionRun(row)
}

func scanIngestionRun(row interface{ Scan(...any) error }) (*IngestionRun, error) {
	var run IngestionRun
	var metadata string
	var finished sql.NullString
	if err := row.Scan(&run.RunID, &run.KBID, &run.SourceURI, &run.Status, &run.ErrorMessage,
		&run.DocumentsSeen, &run.ChunksWritten, &metadata, &run.StartedAt, &finished, &run.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if finished.Valid {
		run.FinishedAt = &finished.String
	}
	run.Metadata = decodeMetadata(metadata)
	return &run, nil
}

func (c *Catalog) ListIngestionRuns(kbID string, limit int) ([]IngestionRun, error) {
	if limit <= 0 {
		limit = 50
	}
	query := `SELECT run_id, kb_id, source_uri, status, error_message, documents_seen,
		chunks_written, metadata_json, started_at, finished_at, updated_at FROM ingestion_runs`
	args := []any{}
	if kbID != "" {
		query += " WHERE kb_id = ?"
		args = append(args, kbID)
	}
	query += " ORDER BY started_at DESC LIMIT ?"
	args = append(args, limit)
	rows, err := c.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IngestionRun{}
	for rows.Next() {
		run, err := scanIngestionRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *run)
	}
	return out, rows.Err()
}

func (c *Catalog) DocumentChunkCounts(kbID string) (map[string]int, error) {
	rows, err := c.DB.Query(`SELECT document_id, COUNT(*) FROM document_chunks
		WHERE kb_id = ? GROUP BY document_id`, kbID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var documentID string
		var count int
		if err := rows.Scan(&documentID, &count); err != nil {
			return nil, err
		}
		out[documentID] = count
	}
	return out, rows.Err()
}

func (c *Catalog) ChunksForSource(sourceURI string) ([]Chunk, error) {
	rows, err := c.DB.Query(`SELECT c.chunk_id, c.kb_id, c.document_id, c.document_version,
		c.chunk_index, c.text, c.raw_text, c.indexed_text, c.sparse_text, c.section_index,
		c.page_number, c.metadata_json, c.created_at, c.updated_at
		FROM document_chunks c JOIN source_documents d ON d.document_id = c.document_id
		WHERE d.source_uri = ? ORDER BY c.document_id, c.chunk_index`, sourceURI)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Chunk{}
	for rows.Next() {
		var chunk Chunk
		var metadata string
		var section, page sql.NullInt64
		if err := rows.Scan(&chunk.ChunkID, &chunk.KBID, &chunk.DocumentID, &chunk.DocumentVersion,
			&chunk.ChunkIndex, &chunk.Text, &chunk.RawText, &chunk.IndexedText, &chunk.SparseText,
			&section, &page, &metadata, &chunk.CreatedAt, &chunk.UpdatedAt); err != nil {
			return nil, err
		}
		if section.Valid {
			value := int(section.Int64)
			chunk.SectionIndex = &value
		}
		if page.Valid {
			value := int(page.Int64)
			chunk.PageNumber = &value
		}
		chunk.Metadata = decodeMetadata(metadata)
		out = append(out, chunk)
	}
	return out, rows.Err()
}

func (c *Catalog) MarkStaleIngestionRuns() (int, error) {
	now := time.Now().UTC().Format("2006-01-02T15:04:05+00:00")
	result, err := c.DB.Exec(`UPDATE ingestion_runs SET status = 'failed',
		error_message = 'Interrupted by server restart', finished_at = ?, updated_at = ?
		WHERE status = 'running'`, now, now)
	if err != nil {
		return 0, err
	}
	count, _ := result.RowsAffected()
	return int(count), nil
}

func (c *Catalog) ChunkIDsForDocument(documentID string) ([]string, error) {
	rows, err := c.DB.Query("SELECT chunk_id FROM document_chunks WHERE document_id = ?", documentID)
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

func (c *Catalog) LogDeletion(namespace, documentID string, chunkIDs []string, status, errorMessage string) (int64, error) {
	raw, _ := json.Marshal(chunkIDs)
	now := time.Now().UTC().Format("2006-01-02T15:04:05+00:00")
	result, err := c.DB.Exec(`INSERT INTO kb_deletion_log
		(namespace, document_id, chunk_ids_json, status, error_message, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, namespace, documentID, string(raw), status, errorMessage, now, now)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (c *Catalog) ListDeletionLogs(status string) ([]map[string]any, error) {
	query := `SELECT id, namespace, document_id, chunk_ids_json, status, error_message, created_at, updated_at FROM kb_deletion_log`
	args := []any{}
	if status != "" {
		query += " WHERE status = ?"
		args = append(args, status)
	}
	query += " ORDER BY id DESC LIMIT 100"
	rows, err := c.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var namespace, documentID, chunkIDs, statusValue, errorMessage, createdAt, updatedAt string
		if err := rows.Scan(&id, &namespace, &documentID, &chunkIDs, &statusValue, &errorMessage, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"log_id": id, "namespace": namespace, "document_id": documentID,
			"chunk_ids": chunkIDs, "status": statusValue, "error_message": errorMessage,
			"created_at": createdAt, "updated_at": updatedAt,
		})
	}
	return out, rows.Err()
}

func (c *Catalog) UpdateDeletionStatus(logID int64, status, errorMessage string) error {
	now := time.Now().UTC().Format("2006-01-02T15:04:05+00:00")
	_, err := c.DB.Exec("UPDATE kb_deletion_log SET status = ?, error_message = ?, updated_at = ? WHERE id = ?",
		status, errorMessage, now, logID)
	return err
}

func (c *Catalog) GetDeletionLog(logID int64) (map[string]any, error) {
	var id int64
	var namespace, documentID, chunkIDs, statusValue, errorMessage, createdAt, updatedAt string
	err := c.DB.QueryRow(`SELECT id, namespace, document_id, chunk_ids_json, status, error_message, created_at, updated_at
		FROM kb_deletion_log WHERE id = ?`, logID).
		Scan(&id, &namespace, &documentID, &chunkIDs, &statusValue, &errorMessage, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"log_id": id, "namespace": namespace, "document_id": documentID,
		"chunk_ids": chunkIDs, "status": statusValue, "error_message": errorMessage,
		"created_at": createdAt, "updated_at": updatedAt,
	}, nil
}
