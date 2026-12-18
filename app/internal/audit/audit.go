// Package audit is the app's append-only log (core.Logger). Every entry is
// chained to the one before by SHA-256, the same way the knowledge base does it.
package audit

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"skanu/app/internal/core"
)

const tsLayout = "2006-01-02T15:04:05.000Z"

// Log implements core.Logger on app.db.
type Log struct {
	db  *sql.DB
	bus core.Bus
	mu  sync.Mutex
}

func New(db *sql.DB, bus core.Bus) (*Log, error) {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS app_log (
  seq INTEGER PRIMARY KEY,
  ts TEXT NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL,
  entity_type TEXT NOT NULL, entity_id TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '', before TEXT NOT NULL DEFAULT '', after TEXT NOT NULL DEFAULT '',
  data TEXT NOT NULL DEFAULT '', run_id TEXT NOT NULL DEFAULT '',
  prev_hash TEXT NOT NULL, hash TEXT NOT NULL UNIQUE);
CREATE INDEX IF NOT EXISTS idx_app_log_entity ON app_log(entity_type, entity_id, seq);
CREATE TRIGGER IF NOT EXISTS app_log_no_update BEFORE UPDATE ON app_log
BEGIN SELECT RAISE(ABORT, 'app_log ist nur anfügbar'); END;
CREATE TRIGGER IF NOT EXISTS app_log_no_delete BEFORE DELETE ON app_log
BEGIN SELECT RAISE(ABORT, 'app_log ist nur anfügbar'); END;`)
	if err != nil {
		return nil, err
	}
	return &Log{db: db, bus: bus}, nil
}

// ZeroHash is the predecessor of the first entry.
var ZeroHash = strings.Repeat("0", 64)

func chainHash(prev string, seq int64, ts, actor, action, entityType, entityID, reason, before, after, data, runID string) string {
	in, _ := json.Marshal([]string{prev, strconv.FormatInt(seq, 10), ts, actor, action, entityType, entityID, reason, before, after, data, runID})
	sum := sha256.Sum256(in)
	return hex.EncodeToString(sum[:])
}

// Log appends one entry and announces it as "log.appended".
func (l *Log) Log(ctx context.Context, e core.LogEntry) (string, error) {
	if e.Actor == "" {
		e.Actor = core.ActorFrom(ctx)
	}
	if e.Reason == "" {
		e.Reason = core.ReasonFrom(ctx)
	}
	ts := time.Now().UTC().Format(tsLayout)

	l.mu.Lock()
	tx, err := l.db.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		l.mu.Unlock()
		return "", err
	}
	var seq int64
	prev := ZeroHash
	err = tx.QueryRow(`SELECT seq, hash FROM app_log ORDER BY seq DESC LIMIT 1`).Scan(&seq, &prev)
	if err != nil && err != sql.ErrNoRows {
		tx.Rollback()
		l.mu.Unlock()
		return "", err
	}
	seq++
	hash := chainHash(prev, seq, ts, e.Actor, e.Action, e.EntityType, e.EntityID, e.Reason, string(e.Before), string(e.After), string(e.Data), e.RunID)
	_, err = tx.Exec(`INSERT INTO app_log (seq, ts, actor, action, entity_type, entity_id, reason, before, after, data, run_id, prev_hash, hash)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		seq, ts, e.Actor, e.Action, e.EntityType, e.EntityID, e.Reason, string(e.Before), string(e.After), string(e.Data), e.RunID, prev, hash)
	if err == nil {
		err = tx.Commit()
	} else {
		tx.Rollback()
	}
	l.mu.Unlock()
	if err != nil {
		return "", err
	}
	id := "a_" + strconv.FormatInt(seq, 10)
	if l.bus != nil {
		l.bus.Publish(core.Event{Type: "log.appended", RunID: e.RunID, Data: map[string]any{
			"id": id, "source": "app", "actor": e.Actor, "action": e.Action, "entityType": e.EntityType, "entityId": e.EntityID,
		}})
	}
	return id, nil
}

// Entry is one line of the shared view over app and knowledge-base log.
type Entry struct {
	ID         string          `json:"id"`
	Source     string          `json:"source"`
	At         string          `json:"at"`
	Actor      string          `json:"actor"`
	Action     string          `json:"action"`
	EntityType string          `json:"entityType"`
	EntityID   string          `json:"entityId"`
	Reason     string          `json:"reason,omitempty"`
	Before     json.RawMessage `json:"before,omitempty"`
	After      json.RawMessage `json:"after,omitempty"`
	Data       json.RawMessage `json:"data,omitempty"`
	RunID      string          `json:"runId,omitempty"`
}

// Filter narrows List. Empty fields do not filter.
type Filter struct {
	Actor, Action, Entity, Q, Before string
	Limit                            int
}

func raw(s string) json.RawMessage {
	if s == "" || !json.Valid([]byte(s)) {
		if s == "" {
			return nil
		}
		b, _ := json.Marshal(s)
		return b
	}
	return json.RawMessage(s)
}

// List returns app entries, newest first.
func (l *Log) List(ctx context.Context, f Filter) ([]Entry, error) {
	q := `SELECT seq, ts, actor, action, entity_type, entity_id, reason, before, after, data, run_id FROM app_log WHERE 1=1`
	var args []any
	if f.Actor != "" {
		q += ` AND actor = ?`
		args = append(args, f.Actor)
	}
	if f.Action != "" {
		q += ` AND action LIKE ? ESCAPE '\'`
		args = append(args, likeEsc(f.Action)+"%")
	}
	if f.Entity != "" {
		q += ` AND (entity_id = ? OR entity_type = ? OR run_id = ?)`
		args = append(args, f.Entity, f.Entity, f.Entity)
	}
	if f.Q != "" {
		p := "%" + likeEsc(f.Q) + "%"
		q += ` AND (action LIKE ? ESCAPE '\' OR entity_id LIKE ? ESCAPE '\' OR reason LIKE ? ESCAPE '\' OR actor LIKE ? ESCAPE '\' OR data LIKE ? ESCAPE '\')`
		args = append(args, p, p, p, p, p)
	}
	if f.Before != "" {
		q += ` AND ts < ?`
		args = append(args, f.Before)
	}
	if f.Limit <= 0 {
		f.Limit = 100
	}
	q += ` ORDER BY seq DESC LIMIT ?`
	args = append(args, f.Limit)
	rows, err := l.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var seq int64
		var e Entry
		var before, after, data string
		if err := rows.Scan(&seq, &e.At, &e.Actor, &e.Action, &e.EntityType, &e.EntityID, &e.Reason, &before, &after, &data, &e.RunID); err != nil {
			return nil, err
		}
		e.ID = "a_" + strconv.FormatInt(seq, 10)
		e.Source = "app"
		e.Before, e.After, e.Data = raw(before), raw(after), raw(data)
		out = append(out, e)
	}
	return out, rows.Err()
}

func likeEsc(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// VerifyResult is the outcome of recomputing the chain.
type VerifyResult struct {
	OK          bool   `json:"ok"`
	Entries     int64  `json:"entries"`
	Head        string `json:"head"`
	FirstBadSeq int64  `json:"firstBadSeq,omitempty"`
}

// Verify recomputes the whole chain and reports the first entry that does not fit.
func (l *Log) Verify(ctx context.Context) (VerifyResult, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT seq, ts, actor, action, entity_type, entity_id, reason, before, after, data, run_id, prev_hash, hash FROM app_log ORDER BY seq`)
	if err != nil {
		return VerifyResult{}, err
	}
	defer rows.Close()
	res := VerifyResult{OK: true, Head: ZeroHash}
	prev := ZeroHash
	var want int64 = 1
	for rows.Next() {
		var seq int64
		var ts, actor, action, et, eid, reason, before, after, data, runID, prevHash, hash string
		if err := rows.Scan(&seq, &ts, &actor, &action, &et, &eid, &reason, &before, &after, &data, &runID, &prevHash, &hash); err != nil {
			return res, err
		}
		res.Entries++
		if res.OK && (seq != want || prevHash != prev || hash != chainHash(prev, seq, ts, actor, action, et, eid, reason, before, after, data, runID)) {
			res.OK = false
			bad := seq
			if seq > want {
				bad = want
			}
			res.FirstBadSeq = bad
		}
		prev = hash
		want = seq + 1
		res.Head = hash
	}
	return res, rows.Err()
}
