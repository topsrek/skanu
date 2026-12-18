package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS wf_workflows (
  id         TEXT PRIMARY KEY,
  doc_type   TEXT NOT NULL,
  name       TEXT NOT NULL,
  current    INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS wf_revisions (
  workflow_id  TEXT NOT NULL,
  version      INTEGER NOT NULL,
  parent       INTEGER NOT NULL,
  author       TEXT NOT NULL,
  confirmed_by TEXT NOT NULL DEFAULT '',
  reason       TEXT NOT NULL,
  ops          TEXT NOT NULL,
  diff         TEXT NOT NULL,
  graph        TEXT NOT NULL,
  created_at   TEXT NOT NULL,
  log_entry_id TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (workflow_id, version)
);
CREATE TABLE IF NOT EXISTS wf_runs (
  id          TEXT PRIMARY KEY,
  workflow_id TEXT NOT NULL,
  version     INTEGER NOT NULL,
  doc_type    TEXT NOT NULL DEFAULT '',
  file_name   TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL,
  started_at  TEXT NOT NULL,
  ended_at    TEXT NOT NULL DEFAULT '',
  doc_id      TEXT NOT NULL DEFAULT '',
  confidence  REAL,
  state       TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS wf_runs_started ON wf_runs (started_at DESC);
CREATE TABLE IF NOT EXISTS wf_questions (
  run_id      TEXT NOT NULL,
  node_id     TEXT NOT NULL,
  doc_type    TEXT NOT NULL DEFAULT '',
  file_name   TEXT NOT NULL DEFAULT '',
  text        TEXT NOT NULL,
  image       TEXT NOT NULL DEFAULT '',
  fields      TEXT NOT NULL DEFAULT '',
  reason      TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  answer      TEXT NOT NULL DEFAULT '',
  answered_at TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (run_id, node_id)
);
CREATE TABLE IF NOT EXISTS wf_corrections (
  id       INTEGER PRIMARY KEY AUTOINCREMENT,
  doc_id   TEXT NOT NULL,
  doc_type TEXT NOT NULL DEFAULT '',
  field    TEXT NOT NULL,
  at       TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS wf_corrections_doc_type ON wf_corrections (doc_type, at DESC);
`

var errNotFound = errors.New("nicht gefunden")

// store keeps workflows, revisions, runs and questions in deps.DB. Writes go
// through one mutex: SQLite has one writer anyway.
type store struct {
	db *sql.DB
	mu sync.Mutex
}

func newStore(db *sql.DB) (*store, error) {
	if _, err := db.Exec(schemaSQL); err != nil {
		return nil, err
	}
	return &store{db: db}, nil
}

func ts(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func parseTS(s string) time.Time {
	t, _ := time.Parse("2006-01-02T15:04:05.000Z", s)
	return t
}

type workflowInfo struct {
	ID        string    `json:"id"`
	DocType   string    `json:"docType"`
	Name      string    `json:"name"`
	Version   int       `json:"version"`
	NodeCount int       `json:"nodeCount"`
	Author    string    `json:"author"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (s *store) listWorkflows(ctx context.Context) ([]workflowInfo, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT w.id, w.doc_type, w.name, w.current, w.created_at, w.updated_at, r.author, r.reason, r.graph
FROM wf_workflows w JOIN wf_revisions r ON r.workflow_id = w.id AND r.version = w.current
ORDER BY w.created_at, w.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []workflowInfo{}
	for rows.Next() {
		var i workflowInfo
		var c, u, graph string
		if err := rows.Scan(&i.ID, &i.DocType, &i.Name, &i.Version, &c, &u, &i.Author, &i.Reason, &graph); err != nil {
			return nil, err
		}
		i.CreatedAt, i.UpdatedAt = parseTS(c), parseTS(u)
		var g Workflow
		_ = json.Unmarshal([]byte(graph), &g)
		i.NodeCount = len(g.Nodes)
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *store) currentVersion(ctx context.Context, id string) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, `SELECT current FROM wf_workflows WHERE id = ?`, id).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errNotFound
	}
	return v, err
}

// workflowForDocType returns the id of the workflow for a document type.
func (s *store) workflowForDocType(ctx context.Context, docType string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM wf_workflows WHERE doc_type = ? ORDER BY created_at LIMIT 1`, docType).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errNotFound
	}
	return id, err
}

const revCols = `workflow_id, version, parent, author, confirmed_by, reason, ops, diff, graph, created_at, log_entry_id`

func scanRev(sc interface{ Scan(...any) error }) (Revision, error) {
	var r Revision
	var ops, diff, graph, created string
	if err := sc.Scan(&r.WorkflowID, &r.Version, &r.Parent, &r.Author, &r.ConfirmedBy, &r.Reason, &ops, &diff, &graph, &created, &r.LogEntryID); err != nil {
		return r, err
	}
	_ = json.Unmarshal([]byte(ops), &r.Ops)
	_ = json.Unmarshal([]byte(diff), &r.Diff)
	_ = json.Unmarshal([]byte(graph), &r.Graph)
	if r.Ops == nil {
		r.Ops = []Op{}
	}
	r.CreatedAt = parseTS(created)
	return r, nil
}

// revision returns one version, version 0 = the current one.
func (s *store) revision(ctx context.Context, id string, version int) (Revision, error) {
	if version == 0 {
		v, err := s.currentVersion(ctx, id)
		if err != nil {
			return Revision{}, err
		}
		version = v
	}
	r, err := scanRev(s.db.QueryRowContext(ctx, `SELECT `+revCols+` FROM wf_revisions WHERE workflow_id = ? AND version = ?`, id, version))
	if errors.Is(err, sql.ErrNoRows) {
		return r, errNotFound
	}
	return r, err
}

func (s *store) revisions(ctx context.Context, id string) ([]Revision, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+revCols+` FROM wf_revisions WHERE workflow_id = ? ORDER BY version DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Revision{}
	for rows.Next() {
		r, err := scanRev(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// insertRevision appends a revision and moves the workflow's pointer. The
// caller holds s.mu.
func (s *store) insertRevision(ctx context.Context, r Revision) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ops, _ := json.Marshal(r.Ops)
	diff, _ := json.Marshal(r.Diff)
	graph, _ := json.Marshal(r.Graph)
	now := ts(r.CreatedAt)
	if _, err := tx.ExecContext(ctx, `INSERT INTO wf_revisions (`+revCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		r.WorkflowID, r.Version, r.Parent, r.Author, r.ConfirmedBy, r.Reason, string(ops), string(diff), string(graph), now, r.LogEntryID); err != nil {
		return err
	}
	if r.Version == 1 {
		_, err = tx.ExecContext(ctx, `INSERT INTO wf_workflows (id, doc_type, name, current, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
			r.WorkflowID, r.Graph.DocType, r.Graph.Name, 1, now, now)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE wf_workflows SET current = ?, updated_at = ? WHERE id = ?`, r.Version, now, r.WorkflowID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *store) setRevisionLogID(ctx context.Context, id string, version int, logID string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE wf_revisions SET log_entry_id = ? WHERE workflow_id = ? AND version = ?`, logID, id, version)
}

func (s *store) recordCorrection(ctx context.Context, docID, docType, field string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if docType == "" && docID != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT doc_type FROM wf_runs WHERE doc_id = ? ORDER BY started_at DESC LIMIT 1`, docID).Scan(&docType)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO wf_corrections (doc_id, doc_type, field, at) VALUES (?,?,?,?)`, docID, docType, field, ts(at))
	return err
}

func (s *store) correctionCounts(ctx context.Context, docType string) (map[string]int, error) {
	sqlText := `SELECT field, COUNT(*) FROM wf_corrections`
	var args []any
	if docType != "" {
		sqlText += ` WHERE doc_type = ?`
		args = append(args, docType)
	}
	sqlText += ` GROUP BY field`
	rows, err := s.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var f string
		var c int
		if rows.Scan(&f, &c) == nil {
			out[f] = c
		}
	}
	return out, rows.Err()
}
