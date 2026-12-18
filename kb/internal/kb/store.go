// Package kb enthält den Wissensbasis-Dienst: Speicher, Protokoll, REST und MCP.
package kb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS doc_types (
  id              TEXT PRIMARY KEY,
  label           TEXT NOT NULL,
  current_schema  INTEGER NOT NULL DEFAULT 0,
  created_at      TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS schema_versions (
  type_id     TEXT NOT NULL REFERENCES doc_types(id),
  version     INTEGER NOT NULL,
  fields      TEXT NOT NULL CHECK (json_valid(fields)),
  migration   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(migration)),
  reason      TEXT NOT NULL,
  created_by  TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  PRIMARY KEY (type_id, version)
);
CREATE TABLE IF NOT EXISTS documents (
  id              TEXT PRIMARY KEY,
  type_id         TEXT REFERENCES doc_types(id),
  title           TEXT NOT NULL DEFAULT '',
  source_name     TEXT NOT NULL DEFAULT '',
  fields_version  INTEGER NOT NULL DEFAULT 0,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_documents_type ON documents(type_id, created_at DESC);
CREATE TABLE IF NOT EXISTS blobs (
  sha256      TEXT PRIMARY KEY,
  size        INTEGER NOT NULL,
  mime        TEXT NOT NULL,
  created_at  TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS renditions (
  doc_id      TEXT NOT NULL REFERENCES documents(id),
  kind        TEXT NOT NULL CHECK (kind IN ('original','cleaned','annotated')),
  version     INTEGER NOT NULL,
  sha256      TEXT NOT NULL REFERENCES blobs(sha256),
  width       INTEGER,
  height      INTEGER,
  meta        TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(meta)),
  created_by  TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  PRIMARY KEY (doc_id, kind, version)
);
CREATE TABLE IF NOT EXISTS field_versions (
  doc_id          TEXT NOT NULL REFERENCES documents(id),
  version         INTEGER NOT NULL,
  type_id         TEXT NOT NULL,
  schema_version  INTEGER NOT NULL,
  data            TEXT NOT NULL CHECK (json_valid(data)),
  details         TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details)),
  ocr_text        TEXT NOT NULL DEFAULT '',
  created_by      TEXT NOT NULL,
  created_at      TEXT NOT NULL,
  PRIMARY KEY (doc_id, version),
  FOREIGN KEY (type_id, schema_version) REFERENCES schema_versions(type_id, version)
);
CREATE TABLE IF NOT EXISTS audit_log (
  seq          INTEGER PRIMARY KEY AUTOINCREMENT,
  ts           TEXT NOT NULL,
  actor        TEXT NOT NULL,
  actor_kind   TEXT NOT NULL CHECK (actor_kind IN ('user','agent','workflow','system')),
  action       TEXT NOT NULL,
  entity_type  TEXT NOT NULL,
  entity_id    TEXT NOT NULL,
  before       TEXT NOT NULL DEFAULT '',
  after        TEXT NOT NULL DEFAULT '',
  reason       TEXT NOT NULL DEFAULT '',
  request_id   TEXT NOT NULL DEFAULT '',
  prev_hash    TEXT NOT NULL,
  hash         TEXT NOT NULL UNIQUE
);
CREATE INDEX IF NOT EXISTS idx_audit_entity ON audit_log(entity_type, entity_id, seq);
CREATE TRIGGER IF NOT EXISTS audit_no_update BEFORE UPDATE ON audit_log
BEGIN SELECT RAISE(ABORT, 'audit_log ist nur anfügbar'); END;
CREATE TRIGGER IF NOT EXISTS audit_no_delete BEFORE DELETE ON audit_log
BEGIN SELECT RAISE(ABORT, 'audit_log ist nur anfügbar'); END;
CREATE VIRTUAL TABLE IF NOT EXISTS search_idx USING fts5(
  doc_id UNINDEXED, type_id UNINDEXED, title, fields, ocr_text,
  tokenize = "unicode61 remove_diacritics 2"
);
`

// Store ist der einzige Zugang zu Datenbank und Blob-Verzeichnis.
type Store struct {
	db  *sql.DB
	dir string
	mu  sync.Mutex // Schreibzugriffe laufen nacheinander (Hash-Kette)
}

// Actor ist der Urheber einer Schreiboperation, wie er im Protokoll steht.
type Actor struct {
	Name      string
	Kind      string
	Reason    string
	RequestID string
}

// SystemActor ist der Urheber der Startdaten.
var SystemActor = Actor{Name: "system", Kind: "system"}

// Error ist ein Fehler mit HTTP-Status und Kennung für die API.
type Error struct {
	Status int
	Code   string
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

func errf(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Msg: fmt.Sprintf(format, args...)}
}

func errNotFound(what string) *Error {
	return errf(http.StatusNotFound, "not_found", "%s wurde nicht gefunden.", what)
}

// querier wird von *sql.DB und *sql.Tx erfüllt.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

// Open öffnet die Wissensbasis im Verzeichnis dir und legt Schema und Startdaten an.
func Open(dir string) (*Store, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(abs, "blobs"), 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.ToSlash(filepath.Join(abs, "kb.db")) +
		"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)" +
		"&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Wenige Verbindungen: Leser stören sich in WAL nicht, Schreiber laufen
	// über s.mu nacheinander, damit entsteht kein SQLITE_BUSY.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	s := &Store{db: db, dir: abs}
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("Schema anlegen: %w", err)
	}
	if err := s.seed(); err != nil {
		db.Close()
		return nil, fmt.Errorf("Startdaten anlegen: %w", err)
	}
	return s, nil
}

// Close schließt die Datenbank.
func (s *Store) Close() error { return s.db.Close() }

// DB gibt die Datenbank für Tests heraus.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func newDocID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "doc_" + hex.EncodeToString(b)
}

// ActorKind leitet die Art des Urhebers aus der Vorsilbe ab.
func ActorKind(actor, explicit string) string {
	switch explicit {
	case "user", "agent", "workflow", "system":
		return explicit
	}
	prefix, _, _ := strings.Cut(actor, ":")
	switch prefix {
	case "user", "agent", "workflow", "system":
		return prefix
	}
	return "system"
}

func clamp(v, def, max int) int {
	if v <= 0 {
		return def
	}
	if v > max {
		return max
	}
	return v
}
