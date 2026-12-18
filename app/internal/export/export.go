// Package export liefert Exportvorlagen und den Datei-Export (XLSX, CSV) der
// Dokumente eines Typs. Die Daten kommen ausschließlich über core.KB.
package export

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"skanu/app/internal/core"
)

type Column struct {
	Field  string `json:"field"`
	Header string `json:"header"`
	Format string `json:"format"`
}

type Filter struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

type Sort struct {
	Field string `json:"field"`
	Dir   string `json:"dir"`
}

type Template struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	DocType   string   `json:"docType"`
	Columns   []Column `json:"columns"`
	Filter    []Filter `json:"filter"`
	Sort      *Sort    `json:"sort"`
	Status    string   `json:"status"`
	Author    string   `json:"author"`
	CreatedAt string   `json:"createdAt"`
}

type runRequest struct {
	TemplateID string   `json:"templateId"`
	DocType    string   `json:"docType"`
	Columns    []Column `json:"columns"`
	Format     string   `json:"format"`
	From       string   `json:"from"`
	To         string   `json:"to"`
}

const pageSize = 200

var (
	formats = map[string]bool{"text": true, "zahl": true, "betrag": true, "datum": true}
	ops     = map[string]bool{"=": true, "!=": true, ">": true, ">=": true, "<": true, "<=": true, "enthaelt": true}
)

type service struct {
	deps core.Deps
	now  func() time.Time
}

// Register legt die Tabelle ex_templates an und hängt die Export-Routen ein.
func Register(mux *http.ServeMux, deps core.Deps) error {
	internalSecret = deps.InternalSecret
	if deps.DB == nil {
		return errors.New("export: keine Datenbank übergeben")
	}
	_, err := deps.DB.Exec(`CREATE TABLE IF NOT EXISTS ex_templates (
		id         TEXT PRIMARY KEY,
		doc_type   TEXT NOT NULL,
		status     TEXT NOT NULL,
		body       TEXT NOT NULL,
		created_at TEXT NOT NULL
	)`)
	if err != nil {
		return fmt.Errorf("export: Tabelle ex_templates anlegen: %w", err)
	}
	s := &service{deps: deps, now: time.Now}
	mux.HandleFunc("GET /api/export/templates", s.listTemplates)
	mux.HandleFunc("POST /api/export/templates", s.saveTemplate)
	mux.HandleFunc("DELETE /api/export/templates/{id}", s.deleteTemplate)
	mux.HandleFunc("POST /api/export/run", s.run)
	return nil
}

// ---------------------------------------------------------------------------
// Hilfen
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// internalSecret is deps.InternalSecret; only requests that carry it may name an actor.
var internalSecret string

func actor(r *http.Request) string {
	if internalSecret != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get(core.HeaderInternal)), []byte(internalSecret)) == 1 {
		if a := strings.TrimSpace(r.Header.Get(core.HeaderActor)); a != "" {
			return a
		}
	}
	if u, ok := core.HeaderUser(r.Header.Get(core.HeaderActor)); ok {
		return u
	}
	return core.UserActor
}

func (s *service) log(ctx context.Context, e core.LogEntry) {
	if s.deps.Log == nil {
		return
	}
	e.EntityType = "export"
	if e.Reason == "" {
		e.Reason = core.ReasonFrom(ctx)
	}
	_, _ = s.deps.Log.Log(ctx, e)
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// ---------------------------------------------------------------------------
// Vorlagen
// ---------------------------------------------------------------------------

func (s *service) loadTemplate(ctx context.Context, id string) (*Template, error) {
	var body string
	err := s.deps.DB.QueryRowContext(ctx, `SELECT body FROM ex_templates WHERE id = ?`, id).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var t Template
	if err := json.Unmarshal([]byte(body), &t); err != nil {
		return nil, err
	}
	normalize(&t)
	return &t, nil
}

func normalize(t *Template) {
	if t.Columns == nil {
		t.Columns = []Column{}
	}
	if t.Filter == nil {
		t.Filter = []Filter{}
	}
}

func (s *service) listTemplates(w http.ResponseWriter, r *http.Request) {
	q := `SELECT body FROM ex_templates WHERE 1=1`
	var args []any
	if v := r.URL.Query().Get("docType"); v != "" {
		q += ` AND doc_type = ?`
		args = append(args, v)
	}
	if v := r.URL.Query().Get("status"); v != "" {
		q += ` AND status = ?`
		args = append(args, v)
	}
	q += ` ORDER BY created_at, id`
	rows, err := s.deps.DB.QueryContext(r.Context(), q, args...)
	if err != nil {
		writeErr(w, 500, "intern", "Die Exportvorlagen konnten nicht gelesen werden.")
		return
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		var body string
		var t Template
		if rows.Scan(&body) != nil || json.Unmarshal([]byte(body), &t) != nil {
			continue
		}
		normalize(&t)
		out = append(out, t)
	}
	writeJSON(w, 200, map[string]any{"templates": out})
}

func validateColumns(cols []Column) string {
	for i := range cols {
		c := &cols[i]
		c.Field = strings.TrimSpace(c.Field)
		if c.Field == "" {
			return fmt.Sprintf("Spalte %d hat kein Feld.", i+1)
		}
		if c.Format != "" && !formats[c.Format] {
			return fmt.Sprintf("Das Format „%s“ der Spalte „%s“ ist unbekannt. Erlaubt sind text, zahl, betrag und datum.", c.Format, c.Field)
		}
	}
	return ""
}

func (s *service) saveTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Template
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, 400, "ungueltig", "Die Anfrage ist kein gültiges JSON.")
		return
	}
	t := in.Template
	t.Name = strings.TrimSpace(t.Name)
	t.DocType = strings.TrimSpace(t.DocType)
	if t.Name == "" {
		writeErr(w, 400, "ungueltig", "Die Vorlage braucht einen Namen.")
		return
	}
	if t.DocType == "" {
		writeErr(w, 400, "ungueltig", "Die Vorlage braucht einen Dokumenttyp.")
		return
	}
	if len(t.Columns) == 0 {
		writeErr(w, 400, "ungueltig", "Die Vorlage braucht mindestens eine Spalte.")
		return
	}
	if msg := validateColumns(t.Columns); msg != "" {
		writeErr(w, 400, "ungueltig", msg)
		return
	}
	for i := range t.Columns {
		if t.Columns[i].Format == "" {
			t.Columns[i].Format = "text"
		}
		if t.Columns[i].Header == "" {
			t.Columns[i].Header = t.Columns[i].Field
		}
	}
	for _, f := range t.Filter {
		if f.Field == "" || !ops[f.Op] {
			writeErr(w, 400, "ungueltig", fmt.Sprintf("Der Filter „%s %s“ ist ungültig. Erlaubt sind =, !=, >, >=, <, <= und enthaelt.", f.Field, f.Op))
			return
		}
	}
	if t.Sort != nil {
		if t.Sort.Field == "" {
			t.Sort = nil
		} else if t.Sort.Dir == "" {
			t.Sort.Dir = "asc"
		} else if t.Sort.Dir != "asc" && t.Sort.Dir != "desc" {
			writeErr(w, 400, "ungueltig", "Die Sortierrichtung muss asc oder desc sein.")
			return
		}
	}
	switch t.Status {
	case "":
		t.Status = "aktiv"
	case "aktiv", "entwurf":
	default:
		writeErr(w, 400, "ungueltig", "Der Status muss entwurf oder aktiv sein.")
		return
	}
	t.Author = actor(r)
	normalize(&t)

	ctx := r.Context()
	var before *Template
	if t.ID != "" {
		var err error
		if before, err = s.loadTemplate(ctx, t.ID); err != nil {
			writeErr(w, 500, "intern", "Die Exportvorlage konnte nicht gelesen werden.")
			return
		}
	} else {
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		t.ID = "tpl_" + hex.EncodeToString(b)
	}
	if before != nil {
		t.CreatedAt = before.CreatedAt
	} else {
		t.CreatedAt = s.now().UTC().Format(time.RFC3339)
	}
	body, _ := json.Marshal(t)
	_, err := s.deps.DB.ExecContext(ctx, `INSERT INTO ex_templates (id, doc_type, status, body, created_at) VALUES (?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET doc_type = excluded.doc_type, status = excluded.status, body = excluded.body`,
		t.ID, t.DocType, t.Status, string(body), t.CreatedAt)
	if err != nil {
		writeErr(w, 500, "intern", "Die Exportvorlage konnte nicht gespeichert werden.")
		return
	}
	e := core.LogEntry{Actor: actor(r), Action: "export.template_save", EntityID: t.ID, Reason: in.Reason, After: raw(t)}
	status := 201
	if before != nil {
		e.Before = raw(before)
		status = 200
	}
	s.log(ctx, e)
	writeJSON(w, status, t)
}

func (s *service) deleteTemplate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	before, err := s.loadTemplate(ctx, id)
	if err != nil {
		writeErr(w, 500, "intern", "Die Exportvorlage konnte nicht gelesen werden.")
		return
	}
	if before == nil {
		writeErr(w, 404, "nicht_gefunden", fmt.Sprintf("Die Exportvorlage „%s“ gibt es nicht.", id))
		return
	}
	if _, err := s.deps.DB.ExecContext(ctx, `DELETE FROM ex_templates WHERE id = ?`, id); err != nil {
		writeErr(w, 500, "intern", "Die Exportvorlage konnte nicht gelöscht werden.")
		return
	}
	s.log(ctx, core.LogEntry{Actor: actor(r), Action: "export.template_delete", EntityID: id, Before: raw(before)})
	w.WriteHeader(204)
}

// ---------------------------------------------------------------------------
// Export
// ---------------------------------------------------------------------------

func validDay(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func (s *service) run(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in runRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, 400, "ungueltig", "Die Anfrage ist kein gültiges JSON.")
		return
	}
	if in.Format == "" {
		in.Format = "xlsx"
	}
	if in.Format != "xlsx" && in.Format != "csv" && in.Format != "pdf" && in.Format != "bericht" {
		writeErr(w, 400, "ungueltig", "Das Format muss xlsx, csv, pdf oder bericht sein.")
		return
	}
	special := in.Format == "pdf" || in.Format == "bericht"
	if (in.From != "" && !validDay(in.From)) || (in.To != "" && !validDay(in.To)) {
		writeErr(w, 400, "ungueltig", "Von und Bis müssen ein Datum in der Form JJJJ-MM-TT sein.")
		return
	}

	var tpl *Template
	if in.TemplateID != "" {
		var err error
		if tpl, err = s.loadTemplate(ctx, in.TemplateID); err != nil {
			writeErr(w, 500, "intern", "Die Exportvorlage konnte nicht gelesen werden.")
			return
		}
		if tpl == nil {
			writeErr(w, 404, "nicht_gefunden", fmt.Sprintf("Die Exportvorlage „%s“ gibt es nicht.", in.TemplateID))
			return
		}
		if in.DocType == "" {
			in.DocType = tpl.DocType
		}
	}
	if in.DocType == "" {
		writeErr(w, 400, "ungueltig", "Für den Export fehlt der Dokumenttyp.")
		return
	}
	if s.deps.KB == nil {
		writeErr(w, 502, "wissensbasis", "Die Wissensbasis ist nicht erreichbar.")
		return
	}

	types, err := s.deps.KB.ListTypes(ctx)
	if err != nil {
		writeErr(w, 502, "wissensbasis", "Die Wissensbasis ist nicht erreichbar.")
		return
	}
	label := ""
	found := false
	for _, t := range types {
		if t.ID == in.DocType {
			label, found = t.Label, true
		}
	}
	if !found {
		writeErr(w, 404, "nicht_gefunden", fmt.Sprintf("Den Dokumenttyp „%s“ gibt es nicht.", in.DocType))
		return
	}
	if label == "" {
		label = in.DocType
	}
	schema, err := s.deps.KB.GetSchema(ctx, in.DocType, 0)
	if err != nil {
		writeErr(w, 502, "wissensbasis", fmt.Sprintf("Das Schema des Dokumenttyps „%s“ konnte nicht gelesen werden.", in.DocType))
		return
	}
	byKey := map[string]core.KBSchemaField{}
	for _, f := range schema.Fields {
		byKey[f.Key] = f
	}

	// Spalten: Anfrage vor Vorlage vor Schema.
	var cols []Column
	switch {
	case len(in.Columns) > 0:
		cols = append(cols, in.Columns...)
	case tpl != nil:
		cols = append(cols, tpl.Columns...)
	default:
		for _, f := range schema.Fields {
			cols = append(cols, Column{Field: f.Key})
		}
	}
	if msg := validateColumns(cols); msg != "" {
		writeErr(w, 400, "ungueltig", msg)
		return
	}
	if len(cols) == 0 && !special {
		writeErr(w, 400, "ungueltig", fmt.Sprintf("Der Dokumenttyp „%s“ hat noch keine Felder, die exportiert werden können.", label))
		return
	}
	for i := range cols {
		c := &cols[i]
		f, ok := byKey[c.Field]
		if c.Header == "" {
			switch {
			case ok && f.Label != "":
				c.Header = f.Label
			case specialHeaders[c.Field] != "":
				c.Header = specialHeaders[c.Field]
			default:
				c.Header = c.Field
			}
		}
		if c.Format == "" {
			switch {
			case ok && formats[f.Datatype]:
				c.Format = f.Datatype
			case c.Field == "_angelegt":
				c.Format = "datum"
			default:
				c.Format = "text"
			}
		}
	}

	// Dokumente seitenweise holen.
	var docs []core.KBDocument
	for offset := 0; ; offset += pageSize {
		page, err := s.deps.KB.ListDocuments(ctx, in.DocType, pageSize, offset)
		if err != nil {
			writeErr(w, 502, "wissensbasis", "Die Dokumente konnten nicht aus der Wissensbasis gelesen werden.")
			return
		}
		docs = append(docs, page...)
		if len(page) < pageSize {
			break
		}
	}

	var filters []Filter
	var srt *Sort
	if tpl != nil {
		filters, srt = tpl.Filter, tpl.Sort
	}
	kept := docs[:0]
	for _, d := range docs {
		if in.From != "" || in.To != "" {
			day := dayPrefix(fieldValue(d, "datum"))
			if day == "" {
				day = dayPrefix(d.CreatedAt)
			}
			if day == "" || (in.From != "" && day < in.From) || (in.To != "" && day > in.To) {
				continue
			}
		}
		ok := true
		for _, f := range filters {
			if !matches(fieldValue(d, f.Field), f.Op, f.Value) {
				ok = false
				break
			}
		}
		if ok {
			kept = append(kept, d)
		}
	}
	docs = kept
	if srt != nil && srt.Field != "" {
		sort.SliceStable(docs, func(i, j int) bool {
			c := compare(fieldValue(docs[i], srt.Field), fieldValue(docs[j], srt.Field))
			if srt.Dir == "desc" {
				return c > 0
			}
			return c < 0
		})
	}

	if in.Format == "pdf" {
		s.writePDF(w, r, docs, in)
		return
	}
	if in.Format == "bericht" {
		s.writeBericht(w, r, docs, in, label)
		return
	}

	rows := make([][]string, len(docs))
	for i, d := range docs {
		row := make([]string, len(cols))
		for j, c := range cols {
			row[j] = fieldValue(d, c.Field)
		}
		rows[i] = row
	}

	var data []byte
	var mime string
	if in.Format == "csv" {
		data, err = renderCSV(cols, rows)
		mime = "text/csv; charset=utf-8"
	} else {
		data, err = renderXLSX(label, cols, rows)
		mime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	if err != nil {
		writeErr(w, 500, "intern", "Die Exportdatei konnte nicht erzeugt werden.")
		return
	}

	s.log(ctx, core.LogEntry{
		Actor: actor(r), Action: "export.run", EntityID: in.DocType,
		Data: raw(map[string]any{
			"format": in.Format, "rows": len(rows), "templateId": in.TemplateID,
			"docType": in.DocType, "from": in.From, "to": in.To,
		}),
	})

	name := fmt.Sprintf("%s_%s.%s", safeName(in.DocType), s.now().Format("2006-01-02"), in.Format)
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Skanu-Rows", strconv.Itoa(len(rows)))
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

const maxPDFPages = 100

type renditionGetter interface {
	GetRendition(ctx context.Context, docID, kind string) ([]byte, string, error)
}

func (s *service) writePDF(w http.ResponseWriter, r *http.Request, docs []core.KBDocument, in runRequest) {
	ctx := r.Context()
	getter, _ := s.deps.KB.(renditionGetter)
	pages := make([]PDFPage, 0, min(len(docs), maxPDFPages))
	for _, d := range docs {
		if len(pages) >= maxPDFPages {
			break
		}
		if getter == nil || d.ID == "" {
			continue
		}
		kind := "cleaned"
		data, _, err := getter.GetRendition(ctx, d.ID, kind)
		if err != nil || len(data) == 0 {
			kind = "original"
			data, _, err = getter.GetRendition(ctx, d.ID, kind)
		}
		if err != nil || len(data) == 0 {
			continue
		}
		width, height := renditionPixels(d, kind)
		pages = append(pages, PDFPage{JPEG: data, Width: width, Height: height})
	}
	var pdf []byte
	var err error
	if len(pages) == 0 {
		pdf = notePDF("Belegmappe", "Keine Bildfassung vorhanden. Die Belegmappe braucht die bereinigte oder die ursprüngliche Fassung der Dokumente.")
	} else {
		pdf, err = ImagesToPDF(pages, "Belegmappe")
		if err != nil {
			writeErr(w, 500, "intern", "Die Belegmappe konnte nicht erzeugt werden.")
			return
		}
	}
	s.log(ctx, core.LogEntry{
		Actor: actor(r), Action: "export.run", EntityID: in.DocType,
		Data: raw(map[string]any{"format": "pdf", "rows": len(docs), "pages": len(pages), "templateId": in.TemplateID, "docType": in.DocType, "from": in.From, "to": in.To}),
	})
	name := "belegmappe_" + s.now().Format("2006-01-02") + ".pdf"
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(pdf)))
	w.WriteHeader(200)
	_, _ = w.Write(pdf)
}

func renditionPixels(d core.KBDocument, kind string) (int, int) {
	list := d.Renditions[kind]
	if len(list) == 0 {
		return 0, 0
	}
	last := list[len(list)-1]
	return last.Width, last.Height
}

func (s *service) writeBericht(w http.ResponseWriter, r *http.Request, docs []core.KBDocument, in runRequest, label string) {
	ctx := r.Context()
	htmlDoc := buildReport(docs, label, in.From, in.To, s.now())
	s.log(ctx, core.LogEntry{
		Actor: actor(r), Action: "export.run", EntityID: in.DocType,
		Data: raw(map[string]any{"format": "bericht", "rows": len(docs), "templateId": in.TemplateID, "docType": in.DocType, "from": in.From, "to": in.To}),
	})
	name := "ausgabenbericht_" + s.now().Format("2006-01-02") + ".html"
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(htmlDoc)))
	w.WriteHeader(200)
	_, _ = w.Write([]byte(htmlDoc))
}

var specialHeaders = map[string]string{
	"_id": "ID", "_titel": "Titel", "titel": "Titel", "_datei": "Datei", "_angelegt": "Angelegt",
}

func dayPrefix(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		s = s[:10]
	}
	if validDay(s) {
		return s
	}
	return ""
}

func fieldValue(d core.KBDocument, field string) string {
	switch field {
	case "_id":
		return d.ID
	case "_titel":
		return d.Title
	case "titel":
		if d.Fields != nil && d.Fields.Data["titel"] != "" {
			return d.Fields.Data["titel"]
		}
		return d.Title
	case "_datei":
		return d.SourceName
	case "_angelegt":
		return d.CreatedAt
	}
	if d.Fields == nil {
		return ""
	}
	return d.Fields.Data[field]
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "export"
	}
	return b.String()
}

// compare ordnet zwei Werte: als Zahlen, wenn beide Zahlen sind, sonst als
// Text (ISO-Datumswerte sortieren damit richtig).
func compare(a, b string) int {
	if x, ok := parseNumber(a); ok {
		if y, ok := parseNumber(b); ok {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		}
	}
	return strings.Compare(strings.ToLower(a), strings.ToLower(b))
}

func matches(val, op, want string) bool {
	if op == "enthaelt" {
		return strings.Contains(strings.ToLower(val), strings.ToLower(want))
	}
	// Ein Zahlenfilter trifft nur auf Werte zu, die selbst Zahlen sind.
	if _, num := parseNumber(want); num {
		if _, ok := parseNumber(val); !ok {
			return op == "!="
		}
	}
	c := compare(strings.TrimSpace(val), strings.TrimSpace(want))
	switch op {
	case "=":
		return c == 0
	case "!=":
		return c != 0
	case ">":
		return c > 0
	case ">=":
		return c >= 0
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	}
	return false
}
