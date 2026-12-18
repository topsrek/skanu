// Package store opens app.db and holds the app's own content-addressed
// clipboard for uploads and intermediate images (core.Blobs).
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Open opens (and creates) <dataDir>/app.db with WAL and a busy timeout.
func Open(dataDir string) (*sql.DB, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	p := filepath.ToSlash(filepath.Join(dataDir, "app.db"))
	dsn := "file:" + p +
		"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)" +
		"&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}
	return db, nil
}

var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ErrNotFound is returned by Get for an unknown reference.
var ErrNotFound = errors.New("blob nicht gefunden")

// Blobs implements core.Blobs on the file system: <dir>/<ab>/<sha256>.
type Blobs struct {
	db  *sql.DB
	dir string
}

// NewBlobs creates the table and the directory.
func NewBlobs(db *sql.DB, dir string) (*Blobs, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS app_blobs (
		sha256 TEXT PRIMARY KEY, mime TEXT NOT NULL, size INTEGER NOT NULL, created_at TEXT NOT NULL)`)
	if err != nil {
		return nil, err
	}
	return &Blobs{db: db, dir: dir}, nil
}

func (b *Blobs) path(sha string) string { return filepath.Join(b.dir, sha[:2], sha) }

// Put stores data and returns "blob:<sha256>". Storing the same bytes twice is a no-op.
func (b *Blobs) Put(ctx context.Context, data []byte, mime string) (string, error) {
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	p := b.path(sha)
	if _, err := os.Stat(p); err != nil {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		tmp, err := os.CreateTemp(filepath.Dir(p), "tmp-*")
		if err != nil {
			return "", err
		}
		_, werr := tmp.Write(data)
		cerr := tmp.Close()
		if werr != nil || cerr != nil {
			os.Remove(tmp.Name())
			return "", errors.Join(werr, cerr)
		}
		if err := os.Rename(tmp.Name(), p); err != nil {
			os.Remove(tmp.Name())
			if _, serr := os.Stat(p); serr != nil {
				return "", err
			}
		}
	}
	_, err := b.db.ExecContext(ctx, `INSERT INTO app_blobs (sha256, mime, size, created_at) VALUES (?,?,?,?)
		ON CONFLICT(sha256) DO NOTHING`, sha, mime, len(data), time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	if err != nil {
		return "", err
	}
	return "blob:" + sha, nil
}

// Get reads a blob by "blob:<sha256>" or by the bare hash.
func (b *Blobs) Get(ctx context.Context, ref string) ([]byte, string, error) {
	sha := strings.TrimPrefix(ref, "blob:")
	if !shaRe.MatchString(sha) {
		return nil, "", fmt.Errorf("%w: ungültiger Verweis", ErrNotFound)
	}
	data, err := os.ReadFile(b.path(sha))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", ErrNotFound
		}
		return nil, "", err
	}
	var mime string
	if err := b.db.QueryRowContext(ctx, `SELECT mime FROM app_blobs WHERE sha256 = ?`, sha).Scan(&mime); err != nil {
		mime = http.DetectContentType(data)
	}
	return data, mime, nil
}
