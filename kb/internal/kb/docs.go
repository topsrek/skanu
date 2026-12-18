package kb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Rendition ist eine Bildfassung eines Dokuments.
type Rendition struct {
	Version   int             `json:"version"`
	SHA256    string          `json:"sha256"`
	Mime      string          `json:"mime"`
	Size      int64           `json:"size"`
	Width     int             `json:"width"`
	Height    int             `json:"height"`
	URL       string          `json:"url"`
	CreatedBy string          `json:"created_by"`
	CreatedAt string          `json:"created_at"`
	Meta      json.RawMessage `json:"meta"`
}

// Fields ist eine Feldfassung.
type Fields struct {
	Version       int               `json:"version"`
	SchemaVersion int               `json:"schema_version"`
	Type          string            `json:"type"`
	CreatedBy     string            `json:"created_by"`
	CreatedAt     string            `json:"created_at"`
	Data          map[string]string `json:"data"`
	Details       json.RawMessage   `json:"details"`
	OCRText       string            `json:"ocr_text,omitempty"`
}

// Document ist ein Dokument mit Bildfassungen und aktuellem Feldstand.
type Document struct {
	ID            string                 `json:"id"`
	Type          *string                `json:"type"`
	Title         string                 `json:"title"`
	SourceName    string                 `json:"source_name"`
	CreatedAt     string                 `json:"created_at"`
	UpdatedAt     string                 `json:"updated_at"`
	Renditions    map[string][]Rendition `json:"renditions"`
	Fields        *Fields                `json:"fields"`
	FieldVersions []int                  `json:"field_versions"`
}

// FieldsWrite ist der Rumpf von PUT /v1/documents/{id}/fields.
type FieldsWrite struct {
	SchemaVersion int
	Data          map[string]string
	Details       json.RawMessage
	OCRText       string
}

var shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func loadFields(q querier, docID string, version int) (*Fields, error) {
	f := &Fields{Version: version}
	var data, details string
	err := q.QueryRow(`SELECT type_id, schema_version, data, details, ocr_text, created_by, created_at FROM field_versions WHERE doc_id = ? AND version = ?`,
		docID, version).Scan(&f.Type, &f.SchemaVersion, &data, &details, &f.OCRText, &f.CreatedBy, &f.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, errf(http.StatusNotFound, "not_found", "Die Feldfassung %d des Dokuments %s gibt es nicht.", version, docID)
	}
	if err != nil {
		return nil, err
	}
	f.Data = map[string]string{}
	if err := json.Unmarshal([]byte(data), &f.Data); err != nil {
		return nil, err
	}
	f.Details = json.RawMessage(details)
	return f, nil
}

func loadDoc(q querier, id string) (*Document, error) {
	d := &Document{ID: id, Renditions: map[string][]Rendition{}, FieldVersions: []int{}}
	var typ sql.NullString
	var fv int
	err := q.QueryRow(`SELECT type_id, title, source_name, fields_version, created_at, updated_at FROM documents WHERE id = ?`, id).
		Scan(&typ, &d.Title, &d.SourceName, &fv, &d.CreatedAt, &d.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, errNotFound("Das Dokument " + id)
	}
	if err != nil {
		return nil, err
	}
	if typ.Valid {
		d.Type = &typ.String
	}
	rows, err := q.Query(`SELECT r.kind, r.version, r.sha256, b.mime, b.size, COALESCE(r.width,0), COALESCE(r.height,0), r.meta, r.created_by, r.created_at
		FROM renditions r JOIN blobs b ON b.sha256 = r.sha256 WHERE r.doc_id = ? ORDER BY r.kind, r.version`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var kind, meta string
		var r Rendition
		if err := rows.Scan(&kind, &r.Version, &r.SHA256, &r.Mime, &r.Size, &r.Width, &r.Height, &meta, &r.CreatedBy, &r.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		r.URL = "/v1/blobs/" + r.SHA256
		r.Meta = json.RawMessage(meta)
		d.Renditions[kind] = append(d.Renditions[kind], r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(`SELECT version FROM field_versions WHERE doc_id = ? ORDER BY version`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return nil, err
		}
		d.FieldVersions = append(d.FieldVersions, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if fv > 0 {
		if d.Fields, err = loadFields(q, id, fv); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// GetDocument liefert ein Dokument vollständig.
func (s *Store) GetDocument(id string) (*Document, error) { return loadDoc(s.db, id) }

// GetFields liefert eine Feldfassung, version 0 ist die aktuelle.
func (s *Store) GetFields(id string, version int) (*Fields, error) {
	var fv int
	err := s.db.QueryRow(`SELECT fields_version FROM documents WHERE id = ?`, id).Scan(&fv)
	if err == sql.ErrNoRows {
		return nil, errNotFound("Das Dokument " + id)
	}
	if err != nil {
		return nil, err
	}
	if version <= 0 {
		version = fv
	}
	if version <= 0 {
		return nil, errf(http.StatusNotFound, "not_found", "Das Dokument %s hat noch keine Felder.", id)
	}
	return loadFields(s.db, id, version)
}

// ListDocuments liefert Dokumente, neueste zuerst, und die Gesamtzahl.
func (s *Store) ListDocuments(typeID string, limit, offset int) ([]*Document, int, error) {
	where, args := "", []any{}
	if typeID != "" {
		where, args = " WHERE type_id = ?", []any{typeID}
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM documents`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.Query(`SELECT id FROM documents`+where+` ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?`,
		append(args, clamp(limit, 50, 500), offset)...)
	if err != nil {
		return nil, 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	out := make([]*Document, 0, len(ids))
	for _, id := range ids {
		d, err := loadDoc(s.db, id)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, nil
}

func typeExists(q querier, id string) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM doc_types WHERE id = ?`, id).Scan(&n)
	return n > 0, err
}

func unknownType(id string) *Error {
	return errf(http.StatusUnprocessableEntity, "unknown_type", "Den Dokumenttyp „%s“ gibt es nicht.", id)
}

func docSummary(d *Document) map[string]any {
	return map[string]any{"id": d.ID, "type": d.Type, "title": d.Title, "source_name": d.SourceName}
}

// CreateDocument legt ein Dokument an.
func (s *Store) CreateDocument(ctx context.Context, a Actor, typ *string, title, sourceName string) (*Document, error) {
	if typ != nil && *typ == "" {
		typ = nil
	}
	var doc *Document
	err := s.write(ctx, func(tx *sql.Tx) error {
		if typ != nil {
			ok, err := typeExists(tx, *typ)
			if err != nil {
				return err
			}
			if !ok {
				return unknownType(*typ)
			}
		}
		id, ts := newDocID(), now()
		if _, err := tx.Exec(`INSERT INTO documents (id, type_id, title, source_name, fields_version, created_at, updated_at) VALUES (?,?,?,?,0,?,?)`,
			id, typ, title, sourceName, ts, ts); err != nil {
			return err
		}
		if err := reindex(tx, id); err != nil {
			return err
		}
		var err error
		if doc, err = loadDoc(tx, id); err != nil {
			return err
		}
		return s.audit(tx, a, "document.create", "document", id, nil, docSummary(doc))
	})
	return doc, err
}

// PatchDocument setzt Titel und/oder Typ. setType sagt, ob der Typ geändert
// werden soll; typ nil löst den Typ.
func (s *Store) PatchDocument(ctx context.Context, a Actor, id string, title *string, setType bool, typ *string) (*Document, error) {
	if typ != nil && *typ == "" {
		typ = nil
	}
	var doc *Document
	err := s.write(ctx, func(tx *sql.Tx) error {
		old, err := loadDoc(tx, id)
		if err != nil {
			return err
		}
		newTitle, newType := old.Title, old.Type
		if title != nil {
			newTitle = *title
		}
		if setType {
			if typ != nil {
				ok, err := typeExists(tx, *typ)
				if err != nil {
					return err
				}
				if !ok {
					return unknownType(*typ)
				}
			}
			newType = typ
		}
		if _, err := tx.Exec(`UPDATE documents SET title = ?, type_id = ?, updated_at = ? WHERE id = ?`, newTitle, newType, now(), id); err != nil {
			return err
		}
		if err := reindex(tx, id); err != nil {
			return err
		}
		if doc, err = loadDoc(tx, id); err != nil {
			return err
		}
		return s.audit(tx, a, "document.update", "document", id, docSummary(old), docSummary(doc))
	})
	return doc, err
}

func (s *Store) blobPath(sha string) string {
	return filepath.Join(s.dir, "blobs", sha[:2], sha)
}

// saveBlob schreibt den Datenstrom nach Inhalts-Hash auf die Platte.
func (s *Store) saveBlob(r io.Reader) (sha string, size int64, err error) {
	blobs := filepath.Join(s.dir, "blobs")
	tmp, err := os.CreateTemp(blobs, "tmp-*")
	if err != nil {
		return "", 0, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // nach dem Umbenennen wirkungslos
	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(tmp, h), r)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, err
	}
	if size == 0 {
		return "", 0, nil
	}
	sha = hex.EncodeToString(h.Sum(nil))
	target := s.blobPath(sha)
	if _, statErr := os.Stat(target); statErr == nil {
		return sha, size, nil // gleiche Datei liegt schon da
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", 0, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		if _, statErr := os.Stat(target); statErr == nil {
			return sha, size, nil // paralleler Schreibvorgang hat dieselbe Datei angelegt
		}
		return "", 0, err
	}
	return sha, size, nil
}

// OpenBlob öffnet einen Blob und liefert MIME und Größe.
func (s *Store) OpenBlob(sha string) (*os.File, string, error) {
	if !shaPattern.MatchString(sha) {
		return nil, "", errNotFound("Die Datei")
	}
	var mimeType string
	err := s.db.QueryRow(`SELECT mime FROM blobs WHERE sha256 = ?`, sha).Scan(&mimeType)
	if err == sql.ErrNoRows {
		return nil, "", errNotFound("Die Datei")
	}
	if err != nil {
		return nil, "", err
	}
	f, err := os.Open(s.blobPath(sha))
	if err != nil {
		return nil, "", errNotFound("Die Datei")
	}
	return f, mimeType, nil
}

// RenditionSHA liefert den Hash einer Bildfassung, version 0 ist die neueste.
func (s *Store) RenditionSHA(docID, kind string, version int) (string, error) {
	var sha string
	var err error
	if version > 0 {
		err = s.db.QueryRow(`SELECT sha256 FROM renditions WHERE doc_id = ? AND kind = ? AND version = ?`, docID, kind, version).Scan(&sha)
	} else {
		err = s.db.QueryRow(`SELECT sha256 FROM renditions WHERE doc_id = ? AND kind = ? ORDER BY version DESC LIMIT 1`, docID, kind).Scan(&sha)
	}
	if err == sql.ErrNoRows {
		return "", errNotFound("Die Bildfassung")
	}
	return sha, err
}

func validKind(kind string) bool {
	return kind == "original" || kind == "cleaned" || kind == "annotated"
}

// AddRendition legt die nächste Bildfassung einer Art an.
func (s *Store) AddRendition(ctx context.Context, a Actor, docID, kind string, body io.Reader, contentType, meta string) (*Rendition, error) {
	if !validKind(kind) {
		return nil, errf(http.StatusBadRequest, "invalid_kind", "Die Art „%s“ ist unbekannt. Erlaubt sind original, cleaned und annotated.", kind)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM documents WHERE id = ?`, docID).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errNotFound("Das Dokument " + docID)
	}
	sha, size, err := s.saveBlob(body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, errf(http.StatusRequestEntityTooLarge, "too_large", "Die Datei ist zu groß. Erlaubt sind höchstens 64 MB.")
		}
		return nil, err
	}
	if size == 0 {
		return nil, errf(http.StatusBadRequest, "empty", "Der Rumpf der Anfrage ist leer.")
	}
	mimeType := ""
	if mt, _, err := mime.ParseMediaType(contentType); err == nil {
		mimeType = mt
	}
	width, height := 0, 0
	if f, err := os.Open(s.blobPath(sha)); err == nil {
		if mimeType == "" || mimeType == "application/octet-stream" {
			head := make([]byte, 512)
			k, _ := io.ReadFull(f, head)
			mimeType = http.DetectContentType(head[:k])
			if mt, _, err := mime.ParseMediaType(mimeType); err == nil {
				mimeType = mt
			}
			f.Seek(0, io.SeekStart)
		}
		if cfg, _, err := image.DecodeConfig(f); err == nil {
			width, height = cfg.Width, cfg.Height
		}
		f.Close()
	}
	meta = strings.TrimSpace(meta)
	if meta == "" {
		meta = "{}"
	} else if !json.Valid([]byte(meta)) {
		meta = jsonText(map[string]string{"raw": meta})
	}
	var out *Rendition
	err = s.write(ctx, func(tx *sql.Tx) error {
		ts := now()
		if _, err := tx.Exec(`INSERT OR IGNORE INTO blobs (sha256, size, mime, created_at) VALUES (?,?,?,?)`, sha, size, mimeType, ts); err != nil {
			return err
		}
		var version int
		if err := tx.QueryRow(`SELECT COALESCE(MAX(version),0)+1 FROM renditions WHERE doc_id = ? AND kind = ?`, docID, kind).Scan(&version); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO renditions (doc_id, kind, version, sha256, width, height, meta, created_by, created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
			docID, kind, version, sha, width, height, meta, a.Name, ts); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE documents SET updated_at = ? WHERE id = ?`, ts, docID); err != nil {
			return err
		}
		// MIME aus der Blob-Zeile, falls dieselbe Datei schon abgelegt war.
		if err := tx.QueryRow(`SELECT mime, size FROM blobs WHERE sha256 = ?`, sha).Scan(&mimeType, &size); err != nil {
			return err
		}
		out = &Rendition{Version: version, SHA256: sha, Mime: mimeType, Size: size, Width: width, Height: height,
			URL: "/v1/blobs/" + sha, CreatedBy: a.Name, CreatedAt: ts, Meta: json.RawMessage(meta)}
		return s.audit(tx, a, "rendition.add", "rendition", docID, nil, map[string]any{
			"kind": kind, "version": version, "sha256": sha, "mime": mimeType, "size": size,
			"width": width, "height": height, "meta": json.RawMessage(meta)})
	})
	return out, err
}

// PutFields legt die nächste Feldfassung an und liefert ihre Nummer und die Schemafassung.
func (s *Store) PutFields(ctx context.Context, a Actor, docID string, in FieldsWrite) (version, schemaVersion int, err error) {
	if in.Data == nil {
		in.Data = map[string]string{}
	}
	details := strings.TrimSpace(string(in.Details))
	if details == "" || details == "null" {
		details = "{}"
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		var typ sql.NullString
		var fv int
		err := tx.QueryRow(`SELECT type_id, fields_version FROM documents WHERE id = ?`, docID).Scan(&typ, &fv)
		if err == sql.ErrNoRows {
			return errNotFound("Das Dokument " + docID)
		}
		if err != nil {
			return err
		}
		if !typ.Valid {
			return errf(http.StatusConflict, "no_type", "Das Dokument %s hat noch keinen Typ. Felder brauchen einen Typ.", docID)
		}
		sc, err := getSchema(tx, typ.String, in.SchemaVersion)
		if err != nil {
			var e *Error
			if errors.As(err, &e) && e.Status == http.StatusNotFound {
				return errf(http.StatusUnprocessableEntity, "unknown_schema_version", "Die Schemafassung %d des Typs „%s“ gibt es nicht.", in.SchemaVersion, typ.String)
			}
			return err
		}
		allowed := map[string]bool{}
		for _, f := range sc.Fields {
			allowed[f.Key] = true
		}
		var unknown []string
		for k := range in.Data {
			if !allowed[k] {
				unknown = append(unknown, k)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return errf(http.StatusUnprocessableEntity, "unknown_field", "Diese Felder stehen nicht im Schema „%s“ (Fassung %d): %s.",
				typ.String, sc.Version, strings.Join(unknown, ", "))
		}
		var before any
		if fv > 0 {
			old, err := loadFields(tx, docID, fv)
			if err != nil {
				return err
			}
			before = map[string]any{"version": old.Version, "schema_version": old.SchemaVersion, "data": old.Data}
		}
		if err := tx.QueryRow(`SELECT COALESCE(MAX(version),0)+1 FROM field_versions WHERE doc_id = ?`, docID).Scan(&version); err != nil {
			return err
		}
		schemaVersion = sc.Version
		ts := now()
		if _, err := tx.Exec(`INSERT INTO field_versions (doc_id, version, type_id, schema_version, data, details, ocr_text, created_by, created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
			docID, version, typ.String, sc.Version, jsonText(in.Data), details, in.OCRText, a.Name, ts); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE documents SET fields_version = ?, updated_at = ? WHERE id = ?`, version, ts, docID); err != nil {
			return err
		}
		if err := reindex(tx, docID); err != nil {
			return err
		}
		return s.audit(tx, a, "fields.write", "fields", docID, before,
			map[string]any{"version": version, "schema_version": sc.Version, "data": in.Data})
	})
	return version, schemaVersion, err
}

// BulkDocItem ist ein bereits analysiertes Dokument für den Sammelimport.
type BulkDocItem struct {
	TypeID     string            `json:"type"`
	Title      string            `json:"title"`
	SourceName string            `json:"source_name"`
	CreatedAt  string            `json:"created_at,omitempty"` // optionaler ISO-Zeitpunkt
	Data       map[string]string `json:"data"`
	Details    json.RawMessage   `json:"details,omitempty"`
	OCRText    string            `json:"ocr_text,omitempty"`
}

// BulkImportResult ist die Antwort von POST /v1/documents/bulk.
type BulkImportResult struct {
	Created int      `json:"created"`
	DocIDs  []string `json:"doc_ids"`
}

const maxBulkDocs = 5000

// BulkImportDocuments legt viele Dokumente in einer Transaktion an.
// Unbekannte Typen fallen auf „sonstiges“ zurück. Das Protokoll bekommt
// dafür genau einen Eintrag, damit die Hash-Kette kurz und ungebrochen bleibt.
func (s *Store) BulkImportDocuments(ctx context.Context, a Actor, items []BulkDocItem) (BulkImportResult, error) {
	if len(items) == 0 {
		return BulkImportResult{DocIDs: []string{}}, nil
	}
	if len(items) > maxBulkDocs {
		return BulkImportResult{}, errf(http.StatusUnprocessableEntity, "invalid_input",
			"Es sind höchstens 5.000 Dokumente auf einmal erlaubt.")
	}
	if strings.TrimSpace(a.Name) == "" {
		a.Name = "system"
	}
	a.Kind = ActorKind(a.Name, a.Kind)
	var res BulkImportResult
	err := s.write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, current_schema FROM doc_types`)
		if err != nil {
			return err
		}
		schemas := map[string]int{}
		for rows.Next() {
			var id string
			var ver int
			if err := rows.Scan(&id, &ver); err != nil {
				rows.Close()
				return err
			}
			schemas[id] = ver
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		insDoc, err := tx.PrepareContext(ctx, `INSERT INTO documents (id, type_id, title, source_name, fields_version, created_at, updated_at) VALUES (?,?,?,?,1,?,?)`)
		if err != nil {
			return err
		}
		defer insDoc.Close()
		insFields, err := tx.PrepareContext(ctx, `INSERT INTO field_versions (doc_id, version, type_id, schema_version, data, details, ocr_text, created_by, created_at) VALUES (?,1,?,?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer insFields.Close()
		insSearch, err := tx.PrepareContext(ctx, `INSERT INTO search_idx (doc_id, type_id, title, fields, ocr_text) VALUES (?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer insSearch.Close()

		ids := make([]string, 0, len(items))
		counts := map[string]int{}
		for _, item := range items {
			typeID := strings.TrimSpace(item.TypeID)
			schemaVer, ok := schemas[typeID]
			if !ok {
				asked := typeID
				typeID = "sonstiges"
				schemaVer, ok = schemas[typeID]
				if !ok {
					if asked == "" {
						asked = "(leer)"
					}
					return errf(http.StatusUnprocessableEntity, "unknown_type",
						"Den Dokumenttyp „%s“ gibt es nicht, und der Ersatztyp „sonstiges“ fehlt.", asked)
				}
			}
			if schemaVer <= 0 {
				return errf(http.StatusUnprocessableEntity, "unknown_type",
					"Der Dokumenttyp „%s“ hat kein Schema.", typeID)
			}
			ts, err := bulkCreatedAt(item.CreatedAt)
			if err != nil {
				return err
			}
			details, err := bulkDetails(item.Details)
			if err != nil {
				return err
			}
			data := item.Data
			if data == nil {
				data = map[string]string{}
			}
			id := newDocID()
			if _, err := insDoc.ExecContext(ctx, id, typeID, item.Title, item.SourceName, ts, ts); err != nil {
				return err
			}
			if _, err := insFields.ExecContext(ctx, id, typeID, schemaVer, jsonText(data), details, item.OCRText, a.Name, ts); err != nil {
				return err
			}
			if _, err := insSearch.ExecContext(ctx, id, typeID, item.Title, fieldIndexText(data), item.OCRText); err != nil {
				return err
			}
			ids = append(ids, id)
			counts[typeID]++
		}
		res = BulkImportResult{Created: len(ids), DocIDs: ids}
		return s.audit(tx, a, "document.bulk_import", "kb", "bulk", nil, map[string]any{
			"count": len(ids), "by_type": counts,
		})
	})
	if err != nil {
		return BulkImportResult{}, err
	}
	return res, nil
}

func bulkCreatedAt(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return now(), nil
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UTC().Format("2006-01-02T15:04:05.000Z"), nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t.UTC().Format("2006-01-02T15:04:05.000Z"), nil
	}
	return "", errf(http.StatusUnprocessableEntity, "invalid_input",
		"Das Erstellungsdatum „%s“ ist kein gültiger Zeitpunkt.", raw)
}

func bulkDetails(raw json.RawMessage) (string, error) {
	d := strings.TrimSpace(string(raw))
	if d == "" || d == "null" {
		return "{}", nil
	}
	if !json.Valid([]byte(d)) || d[0] != '{' {
		return "", errf(http.StatusUnprocessableEntity, "invalid_input", "„details“ muss ein JSON-Objekt sein.")
	}
	return d, nil
}

// fieldIndexText baut den Suchtext der Feldwerte, Schlüssel aufsteigend.
func fieldIndexText(data map[string]string) string {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if data[k] != "" {
			parts = append(parts, data[k])
		}
	}
	return strings.Join(parts, " ")
}

// reindex schreibt den Sucheintrag eines Dokuments neu.
func reindex(tx *sql.Tx, docID string) error {
	var typ sql.NullString
	var title string
	var fv int
	if err := tx.QueryRow(`SELECT type_id, title, fields_version FROM documents WHERE id = ?`, docID).Scan(&typ, &title, &fv); err != nil {
		return err
	}
	values, ocr := "", ""
	if fv > 0 {
		f, err := loadFields(tx, docID, fv)
		if err != nil {
			return err
		}
		values, ocr = fieldIndexText(f.Data), f.OCRText
	}
	if _, err := tx.Exec(`DELETE FROM search_idx WHERE doc_id = ?`, docID); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO search_idx (doc_id, type_id, title, fields, ocr_text) VALUES (?,?,?,?,?)`,
		docID, typ.String, title, values, ocr)
	return err
}

// SearchHit ist ein Treffer der Volltextsuche.
type SearchHit struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

// matchQuery baut aus der Nutzereingabe einen sicheren FTS5-Ausdruck.
func matchQuery(q string) string {
	words := strings.FieldsFunc(q, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	parts := make([]string, 0, len(words))
	for _, w := range words {
		parts = append(parts, `"`+strings.ReplaceAll(w, `"`, `""`)+`"*`)
	}
	return strings.Join(parts, " ")
}

// Search sucht im Volltextindex. Leere Eingabe ergibt eine leere Liste.
func (s *Store) Search(q, typeID string, limit int) ([]SearchHit, error) {
	out := []SearchHit{}
	m := matchQuery(q)
	if m == "" {
		return out, nil
	}
	sqlText := `SELECT search_idx.doc_id, search_idx.type_id, d.title, snippet(search_idx, -1, '[', ']', ' … ', 12)
		FROM search_idx JOIN documents d ON d.id = search_idx.doc_id WHERE search_idx MATCH ?`
	args := []any{m}
	if typeID != "" {
		sqlText += ` AND search_idx.type_id = ?`
		args = append(args, typeID)
	}
	sqlText += ` ORDER BY rank LIMIT ?`
	args = append(args, clamp(limit, 20, 200))
	rows, err := s.db.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.ID, &h.Type, &h.Title, &h.Snippet); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// RawTables ist die feste Liste der Tabellen für die Rohansicht.
var RawTables = []string{"doc_types", "schema_versions", "documents", "blobs", "renditions", "field_versions", "audit_log", "search_idx"}

// TableInfo ist eine Tabelle mit Zeilenzahl.
type TableInfo struct {
	Name string `json:"name"`
	Rows int    `json:"rows"`
}

// ListTables liefert die Tabellen mit Zeilenzahl.
func (s *Store) ListTables() ([]TableInfo, error) {
	out := make([]TableInfo, 0, len(RawTables))
	for _, name := range RawTables {
		t := TableInfo{Name: name}
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + name).Scan(&t.Rows); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// TableRows liefert Spalten und Zeilen einer Tabelle aus der festen Liste.
func (s *Store) TableRows(name string, limit int) ([]string, [][]any, error) {
	known := false
	for _, t := range RawTables {
		if t == name {
			known = true
		}
	}
	if !known {
		return nil, nil, errNotFound("Die Tabelle „" + name + "“")
	}
	order := " ORDER BY rowid DESC"
	rows, err := s.db.Query(`SELECT * FROM `+name+order+` LIMIT ?`, clamp(limit, 100, 1000))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}
	out := [][]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, err
		}
		for i, v := range vals {
			if b, ok := v.([]byte); ok {
				vals[i] = string(b)
			}
		}
		out = append(out, vals)
	}
	return cols, out, rows.Err()
}
