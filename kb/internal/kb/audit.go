package kb

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

const zeroHash = "0000000000000000000000000000000000000000000000000000000000000000"

// AuditEntry ist eine Zeile des Protokolls.
type AuditEntry struct {
	Seq        int64           `json:"seq"`
	TS         string          `json:"ts"`
	Actor      string          `json:"actor"`
	ActorKind  string          `json:"actor_kind"`
	Action     string          `json:"action"`
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	Before     json.RawMessage `json:"before"`
	After      json.RawMessage `json:"after"`
	Reason     string          `json:"reason"`
	RequestID  string          `json:"request_id"`
	PrevHash   string          `json:"prev_hash"`
	Hash       string          `json:"hash"`
}

func chainHash(prev string, seq int64, ts, actor, kind, action, etype, eid, before, after, reason, reqID string) string {
	in, _ := json.Marshal([]string{prev, strconv.FormatInt(seq, 10), ts, actor, kind,
		action, etype, eid, before, after, reason, reqID})
	sum := sha256.Sum256(in)
	return hex.EncodeToString(sum[:])
}

// jsonText serialisiert einen Wert für die Spalten before/after; nil ergibt "".
func jsonText(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// audit fügt in der laufenden Transaktion einen Protokolleintrag an.
func (s *Store) audit(tx *sql.Tx, a Actor, action, etype, eid string, before, after any) error {
	var seq int64
	prev := zeroHash
	var last sql.NullString
	if err := tx.QueryRow(`SELECT COALESCE(MAX(seq),0)+1 FROM audit_log`).Scan(&seq); err != nil {
		return err
	}
	if seq > 1 {
		if err := tx.QueryRow(`SELECT hash FROM audit_log WHERE seq = ?`, seq-1).Scan(&last); err != nil && err != sql.ErrNoRows {
			return err
		}
		if !last.Valid {
			if err := tx.QueryRow(`SELECT hash FROM audit_log ORDER BY seq DESC LIMIT 1`).Scan(&last); err != nil {
				return err
			}
		}
		prev = last.String
	}
	if a.Name == "" {
		a.Name = "system"
	}
	a.Kind = ActorKind(a.Name, a.Kind)
	ts := now()
	b, af := jsonText(before), jsonText(after)
	h := chainHash(prev, seq, ts, a.Name, a.Kind, action, etype, eid, b, af, a.Reason, a.RequestID)
	_, err := tx.Exec(`INSERT INTO audit_log
		(seq, ts, actor, actor_kind, action, entity_type, entity_id, before, after, reason, request_id, prev_hash, hash)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		seq, ts, a.Name, a.Kind, action, etype, eid, b, af, a.Reason, a.RequestID, prev, h)
	return err
}

// AuditFilter schränkt die Protokollabfrage ein.
type AuditFilter struct {
	EntityID   string
	EntityType string
	Actor      string
	Action     string // Präfix
	Q          string
	AfterSeq   int64
	BeforeSeq  int64
	Limit      int
	Asc        bool
}

func embedJSON(s string) json.RawMessage {
	if s == "" {
		return json.RawMessage("null")
	}
	if json.Valid([]byte(s)) {
		return json.RawMessage(s)
	}
	b, _ := json.Marshal(s)
	return b
}

// AuditList liefert Protokolleinträge, ohne weitere Angabe die neuesten zuerst.
func (s *Store) AuditList(f AuditFilter) ([]AuditEntry, error) {
	var where []string
	var args []any
	add := func(cond string, v ...any) { where = append(where, cond); args = append(args, v...) }
	if f.EntityID != "" {
		add("entity_id = ?", f.EntityID)
	}
	if f.EntityType != "" {
		add("entity_type = ?", f.EntityType)
	}
	if f.Actor != "" {
		add("actor = ?", f.Actor)
	}
	if f.Action != "" {
		add("substr(action, 1, length(?)) = ?", f.Action, f.Action)
	}
	if f.Q != "" {
		q := strings.ToLower(f.Q)
		add(`(instr(lower(action), ?) > 0 OR instr(lower(entity_id), ?) > 0 OR instr(lower(reason), ?) > 0 OR instr(lower(actor), ?) > 0)`, q, q, q, q)
	}
	if f.AfterSeq > 0 {
		add("seq > ?", f.AfterSeq)
	}
	if f.BeforeSeq > 0 {
		add("seq < ?", f.BeforeSeq)
	}
	sqlText := `SELECT seq, ts, actor, actor_kind, action, entity_type, entity_id, before, after, reason, request_id, prev_hash, hash FROM audit_log`
	if len(where) > 0 {
		sqlText += " WHERE " + strings.Join(where, " AND ")
	}
	if f.Asc {
		sqlText += " ORDER BY seq ASC"
	} else {
		sqlText += " ORDER BY seq DESC"
	}
	sqlText += " LIMIT ?"
	args = append(args, clamp(f.Limit, 100, 1000))
	rows, err := s.db.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var before, after string
		if err := rows.Scan(&e.Seq, &e.TS, &e.Actor, &e.ActorKind, &e.Action, &e.EntityType, &e.EntityID,
			&before, &after, &e.Reason, &e.RequestID, &e.PrevHash, &e.Hash); err != nil {
			return nil, err
		}
		e.Before, e.After = embedJSON(before), embedJSON(after)
		out = append(out, e)
	}
	return out, rows.Err()
}

// AuditHead ist der Kopf der Kette.
type AuditHead struct {
	Seq  int64  `json:"seq"`
	Hash string `json:"hash"`
}

// AuditHead liefert die letzte Folgenummer und ihren Hash.
func (s *Store) AuditHead() (AuditHead, error) {
	h := AuditHead{Hash: zeroHash}
	err := s.db.QueryRow(`SELECT seq, hash FROM audit_log ORDER BY seq DESC LIMIT 1`).Scan(&h.Seq, &h.Hash)
	if err == sql.ErrNoRows {
		err = nil
	}
	return h, err
}

// VerifyResult ist das Ergebnis der Kettenprüfung.
type VerifyResult struct {
	OK          bool   `json:"ok"`
	Entries     int64  `json:"entries"`
	FirstBadSeq *int64 `json:"first_bad_seq,omitempty"`
	Head        string `json:"head"`
}

// AuditVerify rechnet die ganze Kette nach und meldet die erste abweichende Zeile.
func (s *Store) AuditVerify() (VerifyResult, error) {
	res := VerifyResult{OK: true, Head: zeroHash}
	rows, err := s.db.Query(`SELECT seq, ts, actor, actor_kind, action, entity_type, entity_id, before, after, reason, request_id, prev_hash, hash FROM audit_log ORDER BY seq ASC`)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	prev := zeroHash
	var expectSeq int64 = 1
	for rows.Next() {
		var seq int64
		var ts, actor, kind, action, etype, eid, before, after, reason, reqID, prevHash, hash string
		if err := rows.Scan(&seq, &ts, &actor, &kind, &action, &etype, &eid, &before, &after, &reason, &reqID, &prevHash, &hash); err != nil {
			return res, err
		}
		res.Entries++
		res.Head = hash
		if res.OK {
			want := chainHash(prev, seq, ts, actor, kind, action, etype, eid, before, after, reason, reqID)
			if seq != expectSeq || prevHash != prev || hash != want {
				res.OK = false
				bad := seq
				if seq > expectSeq {
					bad = expectSeq // hier fehlt eine Zeile
				}
				res.FirstBadSeq = &bad
			}
		}
		prev = hash
		expectSeq = seq + 1
	}
	return res, rows.Err()
}
