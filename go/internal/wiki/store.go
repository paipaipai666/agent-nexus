package wiki

import (
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

type Store struct {
	DB *sql.DB
}

func NewStore(db *sql.DB) *Store {
	return &Store{DB: db}
}

func (s *Store) UpsertPage(page Page) error {
	flags, _ := json.Marshal(page.Flags)
	metadata, _ := json.Marshal(page.Metadata)
	_, err := s.DB.Exec(`INSERT INTO wiki_pages
		(page_id, title, page_type, content, confidence, flags_json, source_namespace,
		 metadata_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(page_id) DO UPDATE SET
			title = excluded.title, page_type = excluded.page_type, content = excluded.content,
			confidence = excluded.confidence, flags_json = excluded.flags_json,
			source_namespace = excluded.source_namespace, metadata_json = excluded.metadata_json,
			updated_at = excluded.updated_at`,
		page.PageID, page.Title, page.PageType, page.Content, page.Confidence,
		string(flags), page.SourceNamespace, string(metadata), page.CreatedAt, page.UpdatedAt)
	return err
}

func (s *Store) UpsertStatement(statement Statement) error {
	sourceIDs, _ := json.Marshal(statement.SourceChunkIDs)
	metadata, _ := json.Marshal(statement.Metadata)
	var canonical any
	if statement.CanonicalTerm != nil {
		canonical = *statement.CanonicalTerm
	}
	var verified any
	if statement.VerifiedSynthesis != nil {
		verified = *statement.VerifiedSynthesis
	}
	_, err := s.DB.Exec(`INSERT INTO wiki_statements
		(statement_id, page_id, text, synthesis_level, source_chunk_ids_json, canonical_term,
		 verified_synthesis_level, metadata_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(statement_id) DO UPDATE SET
			text = excluded.text, synthesis_level = excluded.synthesis_level,
			source_chunk_ids_json = excluded.source_chunk_ids_json,
			canonical_term = excluded.canonical_term,
			verified_synthesis_level = excluded.verified_synthesis_level,
			metadata_json = excluded.metadata_json, updated_at = excluded.updated_at`,
		statement.StatementID, statement.PageID, statement.Text, statement.SynthesisLevel,
		string(sourceIDs), canonical, verified, string(metadata), statement.CreatedAt, statement.UpdatedAt)
	return err
}

func (s *Store) DeleteStatements(pageID string) error {
	_, err := s.DB.Exec("DELETE FROM wiki_statements WHERE page_id = ?", pageID)
	return err
}

func (s *Store) GetPage(pageID string) (*Page, error) {
	row := s.DB.QueryRow(`SELECT page_id, title, page_type, content, confidence, flags_json,
		source_namespace, metadata_json, created_at, updated_at FROM wiki_pages WHERE page_id = ?`, pageID)
	page, err := scanPage(row)
	if err != nil || page == nil {
		return page, err
	}
	statements, err := s.pageStatements(pageID)
	if err != nil {
		return nil, err
	}
	page.Statements = statements
	page.CanonicalDefinitions = s.canonicalDefinitions(pageID)
	return page, nil
}

func scanPage(row interface{ Scan(...any) error }) (*Page, error) {
	var page Page
	var flags, metadata string
	if err := row.Scan(&page.PageID, &page.Title, &page.PageType, &page.Content,
		&page.Confidence, &flags, &page.SourceNamespace, &metadata,
		&page.CreatedAt, &page.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	_ = json.Unmarshal([]byte(flags), &page.Flags)
	if page.Flags == nil {
		page.Flags = []string{}
	}
	_ = json.Unmarshal([]byte(metadata), &page.Metadata)
	if page.Metadata == nil {
		page.Metadata = map[string]any{}
	}
	page.Statements = []Statement{}
	page.CanonicalDefinitions = map[string]CanonicalDefinition{}
	return &page, nil
}

func (s *Store) pageStatements(pageID string) ([]Statement, error) {
	rows, err := s.DB.Query(`SELECT statement_id, page_id, text, synthesis_level, source_chunk_ids_json,
		canonical_term, verified_synthesis_level, metadata_json, created_at, updated_at
		FROM wiki_statements WHERE page_id = ? ORDER BY created_at, statement_id`, pageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Statement{}
	for rows.Next() {
		statement, err := scanStatement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *statement)
	}
	return out, rows.Err()
}

func scanStatement(row interface{ Scan(...any) error }) (*Statement, error) {
	var statement Statement
	var sourceIDs, metadata string
	var canonical, verified sql.NullString
	if err := row.Scan(&statement.StatementID, &statement.PageID, &statement.Text,
		&statement.SynthesisLevel, &sourceIDs, &canonical, &verified, &metadata,
		&statement.CreatedAt, &statement.UpdatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(sourceIDs), &statement.SourceChunkIDs)
	if statement.SourceChunkIDs == nil {
		statement.SourceChunkIDs = []string{}
	}
	_ = json.Unmarshal([]byte(metadata), &statement.Metadata)
	if statement.Metadata == nil {
		statement.Metadata = map[string]any{}
	}
	if canonical.Valid {
		value := canonical.String
		statement.CanonicalTerm = &value
	}
	if verified.Valid {
		value := verified.String
		statement.VerifiedSynthesis = &value
	}
	return &statement, nil
}

func (s *Store) canonicalDefinitions(pageID string) map[string]CanonicalDefinition {
	rows, err := s.DB.Query(`SELECT term, definitions_json, consensus, divergence, last_recalculated
		FROM wiki_canonical_definitions WHERE page_id = ?`, pageID)
	if err != nil {
		return map[string]CanonicalDefinition{}
	}
	defer rows.Close()
	out := map[string]CanonicalDefinition{}
	for rows.Next() {
		var term, definitions string
		var consensus sql.NullString
		var divergence float64
		var last string
		if err := rows.Scan(&term, &definitions, &consensus, &divergence, &last); err != nil {
			continue
		}
		definition := CanonicalDefinition{Divergence: divergence, LastRecalculated: last}
		_ = json.Unmarshal([]byte(definitions), &definition.Definitions)
		if definition.Definitions == nil {
			definition.Definitions = []map[string]any{}
		}
		if consensus.Valid {
			value := consensus.String
			definition.Consensus = &value
		}
		out[term] = definition
	}
	return out
}

func (s *Store) UpsertCanonicalDefinition(pageID, term string, definition CanonicalDefinition) error {
	definitions, _ := json.Marshal(definition.Definitions)
	var consensus any
	if definition.Consensus != nil {
		consensus = *definition.Consensus
	}
	_, err := s.DB.Exec(`INSERT INTO wiki_canonical_definitions
		(page_id, term, definitions_json, consensus, divergence, last_recalculated)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(page_id, term) DO UPDATE SET
			definitions_json = excluded.definitions_json, consensus = excluded.consensus,
			divergence = excluded.divergence, last_recalculated = excluded.last_recalculated`,
		pageID, term, string(definitions), consensus, definition.Divergence, definition.LastRecalculated)
	return err
}

func (s *Store) ListPages(sourceNamespace string, limit int) ([]Page, error) {
	if limit <= 0 {
		limit = 100
	}
	query := `SELECT page_id, title, page_type, content, confidence, flags_json,
		source_namespace, metadata_json, created_at, updated_at FROM wiki_pages`
	args := []any{}
	if sourceNamespace != "" {
		query += " WHERE source_namespace = ?"
		args = append(args, sourceNamespace)
	}
	query += " ORDER BY updated_at DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Page{}
	for rows.Next() {
		page, err := scanPage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *page)
	}
	return out, rows.Err()
}

func (s *Store) FindPageByTitle(namespace, title string) (*Page, error) {
	row := s.DB.QueryRow(`SELECT page_id, title, page_type, content, confidence, flags_json,
		source_namespace, metadata_json, created_at, updated_at FROM wiki_pages
		WHERE source_namespace = ? AND title = ?`, namespace, title)
	return scanPage(row)
}

func (s *Store) DeletePage(pageID string) error {
	_, _ = s.DB.Exec("DELETE FROM wiki_statements WHERE page_id = ?", pageID)
	_, _ = s.DB.Exec("DELETE FROM wiki_canonical_definitions WHERE page_id = ?", pageID)
	_, _ = s.DB.Exec("DELETE FROM wiki_dependency_graph WHERE source_page_id = ? OR dependent_page_id = ?", pageID, pageID)
	_, err := s.DB.Exec("DELETE FROM wiki_pages WHERE page_id = ?", pageID)
	return err
}

func (s *Store) AddDependency(sourcePageID, dependentPageID, relationType string) error {
	if relationType == "" {
		relationType = "references"
	}
	_, err := s.DB.Exec(`INSERT OR IGNORE INTO wiki_dependency_graph
		(source_page_id, dependent_page_id, relation_type, created_at) VALUES (?, ?, ?, ?)`,
		sourcePageID, dependentPageID, relationType, utcNow())
	return err
}

func (s *Store) ListDependents(pageID string) []string {
	rows, err := s.DB.Query("SELECT dependent_page_id FROM wiki_dependency_graph WHERE source_page_id = ?", pageID)
	if err != nil {
		return []string{}
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

func (s *Store) ListDependencies(pageID string) []string {
	rows, err := s.DB.Query("SELECT source_page_id FROM wiki_dependency_graph WHERE dependent_page_id = ?", pageID)
	if err != nil {
		return []string{}
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

func (s *Store) RemoveDependencies(pageID string) {
	_, _ = s.DB.Exec("DELETE FROM wiki_dependency_graph WHERE source_page_id = ? OR dependent_page_id = ?", pageID, pageID)
}

func (s *Store) UpdatePageConfidence(pageID, confidence, flag string) error {
	if flag == "" {
		_, err := s.DB.Exec("UPDATE wiki_pages SET confidence = ?, updated_at = ? WHERE page_id = ?", confidence, utcNow(), pageID)
		return err
	}
	page, err := s.GetPage(pageID)
	if err != nil || page == nil {
		return err
	}
	found := false
	for _, existing := range page.Flags {
		if existing == flag {
			found = true
		}
	}
	if !found {
		page.Flags = append(page.Flags, flag)
	}
	flags, _ := json.Marshal(page.Flags)
	_, err = s.DB.Exec("UPDATE wiki_pages SET confidence = ?, flags_json = ?, updated_at = ? WHERE page_id = ?",
		confidence, string(flags), utcNow(), pageID)
	return err
}

func (s *Store) FindStatementsByChunks(chunkIDs []string) ([]Statement, error) {
	if len(chunkIDs) == 0 {
		return []Statement{}, nil
	}
	wanted := map[string]bool{}
	for _, id := range chunkIDs {
		wanted[id] = true
	}
	rows, err := s.DB.Query(`SELECT statement_id, page_id, text, synthesis_level, source_chunk_ids_json,
		canonical_term, verified_synthesis_level, metadata_json, created_at, updated_at FROM wiki_statements`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Statement{}
	for rows.Next() {
		statement, err := scanStatement(rows)
		if err != nil {
			return nil, err
		}
		for _, id := range statement.SourceChunkIDs {
			if wanted[id] {
				out = append(out, *statement)
				break
			}
		}
	}
	return out, rows.Err()
}

func (s *Store) UpdateStatementSynthesisLevel(statementID, level string) error {
	_, err := s.DB.Exec("UPDATE wiki_statements SET verified_synthesis_level = ?, updated_at = ? WHERE statement_id = ?",
		level, utcNow(), statementID)
	return err
}

func (s *Store) SearchPages(namespace, query string, limit int) ([]Page, error) {
	pages, err := s.ListPages(namespace, 500)
	if err != nil {
		return nil, err
	}
	terms := strings.Fields(strings.ToLower(query))
	type scored struct {
		page  Page
		score int
	}
	scoredPages := []scored{}
	for _, page := range pages {
		statements, _ := s.pageStatements(page.PageID)
		page.Statements = statements
		text := strings.ToLower(page.Title + "\n" + page.Content)
		for _, statement := range statements {
			text += "\n" + strings.ToLower(statement.Text)
		}
		score := 0
		for _, term := range terms {
			score += strings.Count(text, term)
		}
		if score > 0 {
			scoredPages = append(scoredPages, scored{page: page, score: score})
		}
	}
	sort.Slice(scoredPages, func(i, j int) bool { return scoredPages[i].score > scoredPages[j].score })
	if limit <= 0 || limit > len(scoredPages) {
		limit = len(scoredPages)
	}
	out := []Page{}
	for index := 0; index < limit; index++ {
		out = append(out, scoredPages[index].page)
	}
	return out, nil
}

func (s *Store) Stats(namespace string) (map[string]any, error) {
	var pages, statements, review int
	args := []any{}
	filter := ""
	if namespace != "" {
		filter = " WHERE source_namespace = ?"
		args = append(args, namespace)
	}
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM wiki_pages"+filter, args...).Scan(&pages); err != nil {
		return nil, err
	}
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM wiki_statements st JOIN wiki_pages p
		ON p.page_id = st.page_id`+strings.Replace(filter, "source_namespace", "p.source_namespace", 1), args...).Scan(&statements); err != nil {
		return nil, err
	}
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM wiki_review_queue WHERE status = 'pending'").Scan(&review)
	byConfidence := map[string]int{}
	rows, err := s.DB.Query("SELECT confidence, COUNT(*) FROM wiki_pages"+filter+" GROUP BY confidence", args...)
	if err == nil {
		for rows.Next() {
			var confidence string
			var count int
			if err := rows.Scan(&confidence, &count); err == nil {
				byConfidence[confidence] = count
			}
		}
		rows.Close()
	}
	return map[string]any{
		"namespace": namespace, "pages": pages, "statements": statements,
		"pending_reviews": review, "by_confidence": byConfidence,
	}, nil
}

type ReviewItem struct {
	ItemID      string  `json:"item_id"`
	Priority    int     `json:"priority"`
	PageID      string  `json:"page_id"`
	StatementID *string `json:"statement_id"`
	Description string  `json:"description"`
	Status      string  `json:"status"`
	Deadline    string  `json:"deadline"`
	ResolvedAt  *string `json:"resolved_at"`
	CreatedAt   string  `json:"created_at"`
}

func (s *Store) EnqueueReview(pageID, statementID, description string, priority int, deadline time.Time) (string, error) {
	itemID := newID("review")
	var statement any
	if statementID != "" {
		statement = statementID
	}
	_, err := s.DB.Exec(`INSERT INTO wiki_review_queue
		(item_id, priority, page_id, statement_id, description, status, deadline, created_at)
		VALUES (?, ?, ?, ?, ?, 'pending', ?, ?)`, itemID, priority, pageID, statement,
		description, deadline.Format("2006-01-02T15:04:05+00:00"), utcNow())
	return itemID, err
}

func (s *Store) ListReviewItems(status string, limit int) ([]ReviewItem, error) {
	if status == "" {
		status = "pending"
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.DB.Query(`SELECT item_id, priority, page_id, statement_id, description,
		status, deadline, resolved_at, created_at FROM wiki_review_queue
		WHERE status = ? ORDER BY priority, created_at LIMIT ?`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReviewItem{}
	for rows.Next() {
		var item ReviewItem
		var statement, resolved sql.NullString
		if err := rows.Scan(&item.ItemID, &item.Priority, &item.PageID, &statement,
			&item.Description, &item.Status, &item.Deadline, &resolved, &item.CreatedAt); err != nil {
			return nil, err
		}
		if statement.Valid {
			value := statement.String
			item.StatementID = &value
		}
		if resolved.Valid {
			value := resolved.String
			item.ResolvedAt = &value
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ResolveReviewItem(itemID string) error {
	_, err := s.DB.Exec("UPDATE wiki_review_queue SET status = 'resolved', resolved_at = ? WHERE item_id = ?",
		utcNow(), itemID)
	return err
}

func (s *Store) DeletePages(namespace string) (int, error) {
	rows, err := s.DB.Query("SELECT page_id FROM wiki_pages WHERE source_namespace = ?", namespace)
	if err != nil {
		return 0, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.DeletePage(id); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

func (s *Store) SaveCalibration(thresholds, confusion map[string]any, sampleSize int) error {
	thresholdJSON, _ := json.Marshal(thresholds)
	confusionJSON, _ := json.Marshal(confusion)
	_, err := s.DB.Exec(`INSERT INTO wiki_calibration
		(thresholds_json, confusion_matrix_json, sample_size, calibrated_at)
		VALUES (?, ?, ?, ?)`, string(thresholdJSON), string(confusionJSON), sampleSize, utcNow())
	return err
}

func (s *Store) GetLatestCalibration() map[string]any {
	var thresholds, confusion, calibratedAt string
	var sampleSize int
	err := s.DB.QueryRow(`SELECT thresholds_json, confusion_matrix_json, sample_size, calibrated_at
		FROM wiki_calibration ORDER BY calibrated_at DESC LIMIT 1`).
		Scan(&thresholds, &confusion, &sampleSize, &calibratedAt)
	if err != nil {
		return nil
	}
	result := map[string]any{"sample_size": sampleSize, "calibrated_at": calibratedAt}
	var thresholdMap, confusionMap map[string]any
	_ = json.Unmarshal([]byte(thresholds), &thresholdMap)
	_ = json.Unmarshal([]byte(confusion), &confusionMap)
	result["thresholds"] = thresholdMap
	result["confusion_matrix"] = confusionMap
	return result
}
