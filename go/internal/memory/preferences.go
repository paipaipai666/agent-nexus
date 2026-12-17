package memory

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"agentnexus/internal/pii"
)

const MaxPreferences = 6

var prefKey = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,39}$`)
var ErrPreferenceChanged = errors.New("preference changed or no longer exists, refresh and retry")

type Preference struct {
	Scope       string `json:"scope"`
	Key         string `json:"key"`
	Body        string `json:"body"`
	Revision    string `json:"revision"`
	SourceID    int64  `json:"source_id,omitempty"`
	ConfirmedAt string `json:"confirmed_at,omitempty"`
}

type Preferences struct {
	db, reader *sql.DB
	workspace  string
}

func NewPreferences(db, reader *sql.DB, workspace string) *Preferences {
	return &Preferences{db: db, reader: reader, workspace: workspace}
}

func MaskText(text string) string {
	if !pii.Contains(text) {
		return text
	}
	return pii.Mask(text)
}

func (p *Preferences) path(scope string) (string, error) {
	if scope == "user" {
		return "", nil
	}
	if scope == "workspace" && p.workspace != "" {
		return p.workspace, nil
	}
	return "", errors.New("invalid preference scope or workspace unavailable")
}

func (p *Preferences) List(ctx context.Context) ([]Preference, error) {
	rows, err := p.reader.QueryContext(ctx, `SELECT workspace_path,pref_key,body,revision,COALESCE(source_id,0),confirmed_at FROM active_preferences WHERE workspace_path IN ('',?) ORDER BY workspace_path,pref_key LIMIT ?`, p.workspace, MaxPreferences*2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Preference, 0, MaxPreferences*2)
	for rows.Next() {
		var path string
		var v Preference
		if err := rows.Scan(&path, &v.Key, &v.Body, &v.Revision, &v.SourceID, &v.ConfirmedAt); err != nil {
			return nil, err
		}
		v.Scope = "user"
		if path != "" {
			v.Scope = "workspace"
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (v Preference) validate() error {
	if !prefKey.MatchString(v.Key) {
		return errors.New("use a short lowercase key such as reply.language")
	}
	if v.Body == "" || len(v.Body) > 128 || !utf8.ValidString(v.Body) || strings.IndexFunc(v.Body, unicode.IsControl) >= 0 || pii.Contains(v.Body) {
		return errors.New("use one line of 1–128 bytes without sensitive data")
	}
	return nil
}

func (p *Preferences) Propose(scope, key string, sourceID int64) (int64, error) {
	path, err := p.path(scope)
	if err != nil {
		return 0, err
	}
	tx, err := p.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	v := Preference{Key: key, Scope: scope}
	err = tx.QueryRow(`SELECT m.content FROM long_term_memories m JOIN conversation_sessions s ON m.session_id=s.session_id WHERE m.id=? AND m.category='preference' AND m.superseded_by IS NULL AND s.workspace_path=?`, sourceID, p.workspace).Scan(&v.Body)
	if err != nil {
		return 0, err
	}
	if err = v.validate(); err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(`INSERT INTO pending_memories (scope,workspace_path,kind,category,content,context,source,source_ids)
 SELECT ?,?,?,'preference',?,COALESCE((SELECT revision FROM active_preferences WHERE workspace_path=? AND pref_key=?),''),'preference','[' || ? || ']'
 WHERE NOT EXISTS(SELECT 1 FROM pending_memories WHERE status='pending' AND source='preference' AND scope=? AND workspace_path=? AND kind=? AND content=?) RETURNING id`, scope, p.workspace, key, v.Body, path, key, sourceID, scope, p.workspace, key, v.Body).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (p *Preferences) Approve(id int64) (Preference, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return Preference{}, err
	}
	defer tx.Rollback()
	var v Preference
	err = tx.QueryRow(`UPDATE pending_memories SET status='approved' WHERE id=? AND status='pending' AND source='preference' AND workspace_path=? RETURNING scope,kind,content,context,CAST(substr(source_ids,2,length(source_ids)-2) AS INTEGER)`, id, p.workspace).Scan(&v.Scope, &v.Key, &v.Body, &v.Revision, &v.SourceID)
	if err != nil {
		return Preference{}, err
	}
	var found int
	if err = tx.QueryRow(`SELECT 1 FROM long_term_memories m JOIN conversation_sessions s ON m.session_id=s.session_id WHERE m.id=? AND m.category='preference' AND m.superseded_by IS NULL AND m.content=? AND s.workspace_path=?`, v.SourceID, v.Body, p.workspace).Scan(&found); err != nil {
		return Preference{}, ErrPreferenceChanged
	}
	return p.confirm(tx, v, v.SourceID)
}

func (p *Preferences) Set(v Preference) (Preference, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return Preference{}, err
	}
	defer tx.Rollback()
	return p.confirm(tx, v, 0)
}

func (p *Preferences) confirm(tx *sql.Tx, v Preference, sourceID int64) (Preference, error) {
	path, err := p.path(v.Scope)
	if err != nil {
		return Preference{}, err
	}
	v.Body = strings.TrimSpace(v.Body)
	if err := v.validate(); err != nil {
		return Preference{}, err
	}
	previous := v.Revision
	v.Revision = rand.Text()
	v.SourceID = sourceID
	var row *sql.Row
	if previous == "" {
		row = tx.QueryRow(`INSERT INTO active_preferences(workspace_path,pref_key,body,revision,source_id)
 SELECT ?,?,?,?,NULLIF(?,0) WHERE (SELECT COUNT(*) FROM active_preferences WHERE workspace_path=?) < ?
 ON CONFLICT DO NOTHING RETURNING confirmed_at`, path, v.Key, v.Body, v.Revision, sourceID, path, MaxPreferences)
	} else {
		row = tx.QueryRow(`UPDATE active_preferences SET body=?,revision=?,source_id=NULLIF(?,0),confirmed_at=datetime('now') WHERE workspace_path=? AND pref_key=? AND revision=? RETURNING confirmed_at`, v.Body, v.Revision, sourceID, path, v.Key, previous)
	}
	if err = row.Scan(&v.ConfirmedAt); err == sql.ErrNoRows {
		if previous == "" {
			return Preference{}, errors.New("key already exists or scope has reached six preferences")
		}
		return Preference{}, ErrPreferenceChanged
	} else if err != nil {
		return Preference{}, err
	}
	if err = rejectObsolete(tx, path, v.Key); err != nil {
		return Preference{}, err
	}
	return v, tx.Commit()
}

func rejectObsolete(tx *sql.Tx, path, key string) error {
	_, err := tx.Exec(`UPDATE pending_memories SET status='rejected' WHERE source='preference' AND status='pending' AND kind=? AND ((scope='user' AND ?='') OR (scope='workspace' AND workspace_path=?))`, key, path, path)
	return err
}

func (p *Preferences) Remove(v Preference) error {
	path, err := p.path(v.Scope)
	if err != nil {
		return err
	}
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM active_preferences WHERE workspace_path=? AND pref_key=? AND revision=?`, path, v.Key, v.Revision)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrPreferenceChanged
	}
	if err = rejectObsolete(tx, path, v.Key); err != nil {
		return err
	}
	return tx.Commit()
}
