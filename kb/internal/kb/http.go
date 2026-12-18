package kb

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func hasBadPath(u *url.URL) bool {
	ep := strings.ToLower(u.EscapedPath())
	if strings.Contains(ep, "%2e") || strings.Contains(ep, "%2f") || strings.Contains(ep, "%5c") {
		return true
	}
	if strings.Contains(u.Path, "\\") {
		return true
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if seg == ".." || seg == "." {
			return true
		}
	}
	for _, seg := range strings.Split(ep, "/") {
		if seg == ".." || seg == "." {
			return true
		}
	}
	return false
}

func safeBlobContentType(mimeType string) (ct string, safeRaster bool) {
	mt, _, err := mime.ParseMediaType(mimeType)
	if err != nil {
		return "application/octet-stream", false
	}
	switch strings.ToLower(mt) {
	case "image/png", "image/jpeg", "image/webp", "image/gif", "image/bmp", "image/avif":
		return strings.ToLower(mt), true
	default:
		return "application/octet-stream", false
	}
}

const maxRendition = 64 << 20

// Server verbindet Speicher, Token und Routen.
type Server struct {
	Store      *Store
	TokenRead  string
	TokenWrite string
	// MCPScope ist die Obergrenze der MCP-Stufe (read, review oder write).
	// Leer heißt: die Umgebung entscheidet, Vorgabe ist review.
	// Gesetzt bleibt die Stufe auch dann, wenn KB_MCP_ALLOW_WRITE write erlauben würde.
	MCPScope string
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func fail(w http.ResponseWriter, err error) {
	var e *Error
	if errors.As(err, &e) {
		writeError(w, e.Status, e.Code, e.Msg)
		return
	}
	log.Printf("interner Fehler: %v", err)
	writeError(w, http.StatusInternalServerError, "internal", "Interner Fehler der Wissensbasis.")
}

func tokenEq(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// auth prüft den Token: Lesen mit Lese- oder Schreib-Token, Schreiben nur mit
// dem Schreib-Token. /mcp nimmt nur den Lese-Token.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hasBadPath(r.URL) {
			writeError(w, http.StatusBadRequest, "bad_request", "Ungültiger Pfad.")
			return
		}
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		tok := bearer(r)
		isRead, isWrite := tokenEq(tok, s.TokenRead), tokenEq(tok, s.TokenWrite)
		if !isRead && !isWrite {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "unauthorized", "Der Zugangsschlüssel fehlt oder ist falsch.")
			return
		}
		if r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/") {
			if !isRead {
				writeError(w, http.StatusForbidden, "forbidden", "Der MCP-Zugang nimmt nur den Lese-Schlüssel an.")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		readOnly := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		if !readOnly && !isWrite {
			writeError(w, http.StatusForbidden, "forbidden", "Für diese Änderung ist der Schreib-Schlüssel nötig.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func unescape(v string) string {
	if d, err := url.PathUnescape(v); err == nil {
		return d
	}
	return v
}

func actorFrom(r *http.Request) Actor {
	name := strings.TrimSpace(r.Header.Get("X-Skanu-Actor"))
	if name == "" {
		name = "system"
	}
	return Actor{
		Name:      name,
		Kind:      ActorKind(name, strings.TrimSpace(r.Header.Get("X-Skanu-Actor-Kind"))),
		Reason:    unescape(r.Header.Get("X-Skanu-Reason")),
		RequestID: r.Header.Get("X-Request-Id"),
	}
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	return readBodyLimit(w, r, v, 16<<20)
}

func readBodyLimit(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Der Rumpf der Anfrage ist zu groß.")
		return false
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		body = []byte("{}")
	}
	if err := json.Unmarshal(body, v); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Der Rumpf der Anfrage ist kein gültiges JSON: "+err.Error())
		return false
	}
	return true
}

func qInt(r *http.Request, key string) int {
	n, _ := strconv.Atoi(r.URL.Query().Get(key))
	return n
}

// textValue macht aus einem JSON-Wert den Text für ein Feld.
func textValue(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	t := strings.TrimSpace(string(raw))
	if t == "null" {
		return ""
	}
	return t
}

// Handler baut alle Routen samt Token-Prüfung.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	st := s.Store

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /v1/documents", func(w http.ResponseWriter, r *http.Request) {
		docs, total, err := st.ListDocuments(r.URL.Query().Get("type"), qInt(r, "limit"), qInt(r, "offset"))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"documents": docs, "total": total})
	})

	mux.HandleFunc("POST /v1/documents", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Type       *string `json:"type"`
			Title      string  `json:"title"`
			SourceName string  `json:"source_name"`
		}
		if !readBody(w, r, &in) {
			return
		}
		doc, err := st.CreateDocument(r.Context(), actorFrom(r), in.Type, in.Title, in.SourceName)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, doc)
	})

	mux.HandleFunc("POST /v1/documents/bulk", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Documents []BulkDocItem `json:"documents"`
		}
		if !readBodyLimit(w, r, &in, 32<<20) {
			return
		}
		res, err := st.BulkImportDocuments(r.Context(), actorFrom(r), in.Documents)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, res)
	})

	mux.HandleFunc("GET /v1/documents/{id}", func(w http.ResponseWriter, r *http.Request) {
		doc, err := st.GetDocument(r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, doc)
	})

	mux.HandleFunc("PATCH /v1/documents/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]json.RawMessage
		if !readBody(w, r, &in) {
			return
		}
		var title, typ *string
		setType := false
		if raw, ok := in["title"]; ok {
			var t string
			if json.Unmarshal(raw, &t) != nil {
				writeError(w, http.StatusBadRequest, "bad_request", "Der Titel muss Text sein.")
				return
			}
			title = &t
		}
		if raw, ok := in["type"]; ok {
			setType = true
			if json.Unmarshal(raw, &typ) != nil {
				writeError(w, http.StatusBadRequest, "bad_request", "Der Typ muss Text oder null sein.")
				return
			}
		}
		doc, err := st.PatchDocument(r.Context(), actorFrom(r), r.PathValue("id"), title, setType, typ)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, doc)
	})

	mux.HandleFunc("POST /v1/documents/{id}/renditions/{kind}", func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > maxRendition {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Die Datei ist zu groß. Erlaubt sind höchstens 64 MB.")
			return
		}
		body := http.MaxBytesReader(w, r.Body, maxRendition)
		rend, err := st.AddRendition(r.Context(), actorFrom(r), r.PathValue("id"), r.PathValue("kind"),
			body, r.Header.Get("Content-Type"), unescape(r.Header.Get("X-Skanu-Meta")))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, rend)
	})

	serveBlob := func(w http.ResponseWriter, r *http.Request, sha string) {
		f, mimeType, err := st.OpenBlob(sha)
		if err != nil {
			fail(w, err)
			return
		}
		defer f.Close()
		ct, safeRaster := safeBlobContentType(mimeType)
		if !safeRaster {
			w.Header().Set("Content-Disposition", "attachment")
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("ETag", `"`+sha+`"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, "", time.Time{}, f)
	}

	mux.HandleFunc("GET /v1/documents/{id}/renditions/{kind}", func(w http.ResponseWriter, r *http.Request) {
		sha, err := st.RenditionSHA(r.PathValue("id"), r.PathValue("kind"), qInt(r, "version"))
		if err != nil {
			fail(w, err)
			return
		}
		serveBlob(w, r, sha)
	})

	mux.HandleFunc("GET /v1/blobs/{sha}", func(w http.ResponseWriter, r *http.Request) {
		serveBlob(w, r, r.PathValue("sha"))
	})

	mux.HandleFunc("PUT /v1/documents/{id}/fields", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SchemaVersion int                        `json:"schema_version"`
			Data          map[string]json.RawMessage `json:"data"`
			Details       json.RawMessage            `json:"details"`
			OCRText       string                     `json:"ocr_text"`
		}
		if !readBody(w, r, &in) {
			return
		}
		if d := strings.TrimSpace(string(in.Details)); d != "" && d != "null" && !strings.HasPrefix(d, "{") {
			writeError(w, http.StatusBadRequest, "bad_request", "„details“ muss ein JSON-Objekt sein.")
			return
		}
		data := make(map[string]string, len(in.Data))
		for k, v := range in.Data {
			data[k] = textValue(v)
		}
		version, schemaVersion, err := st.PutFields(r.Context(), actorFrom(r), r.PathValue("id"),
			FieldsWrite{SchemaVersion: in.SchemaVersion, Data: data, Details: in.Details, OCRText: in.OCRText})
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"version": version, "schema_version": schemaVersion})
	})

	mux.HandleFunc("GET /v1/documents/{id}/fields", func(w http.ResponseWriter, r *http.Request) {
		f, err := st.GetFields(r.PathValue("id"), qInt(r, "version"))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, f)
	})

	mux.HandleFunc("GET /v1/types", func(w http.ResponseWriter, r *http.Request) {
		types, err := st.ListTypes()
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"types": types})
	})

	mux.HandleFunc("POST /v1/types", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     string        `json:"id"`
			Label  string        `json:"label"`
			Fields []SchemaField `json:"fields"`
			Reason string        `json:"reason"`
		}
		if !readBody(w, r, &in) {
			return
		}
		t, err := st.CreateType(r.Context(), actorFrom(r), in.ID, in.Label, in.Fields, in.Reason)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, t)
	})

	mux.HandleFunc("GET /v1/types/{id}/schema", func(w http.ResponseWriter, r *http.Request) {
		sc, err := st.GetSchema(r.PathValue("id"), qInt(r, "version"))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, sc)
	})

	mux.HandleFunc("POST /v1/types/{id}/schema", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Fields    []SchemaField   `json:"fields"`
			Migration []MigrationStep `json:"migration"`
			Reason    string          `json:"reason"`
		}
		if !readBody(w, r, &in) {
			return
		}
		version, err := st.ChangeSchema(r.Context(), actorFrom(r), r.PathValue("id"), in.Fields, in.Migration, in.Reason)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"version": version})
	})

	mux.HandleFunc("GET /v1/search", func(w http.ResponseWriter, r *http.Request) {
		hits, err := st.Search(r.URL.Query().Get("q"), r.URL.Query().Get("type"), qInt(r, "limit"))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
	})

	mux.HandleFunc("GET /v1/audit", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		after, _ := strconv.ParseInt(q.Get("after_seq"), 10, 64)
		before, _ := strconv.ParseInt(q.Get("before_seq"), 10, 64)
		entries, err := st.AuditList(AuditFilter{
			EntityID: q.Get("entity_id"), EntityType: q.Get("entity_type"), Actor: q.Get("actor"),
			Action: q.Get("action"), Q: q.Get("q"), AfterSeq: after, BeforeSeq: before,
			Limit: qInt(r, "limit"), Asc: q.Get("order") == "asc",
		})
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
	})

	mux.HandleFunc("GET /v1/audit/head", func(w http.ResponseWriter, r *http.Request) {
		h, err := st.AuditHead()
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, h)
	})

	mux.HandleFunc("GET /v1/audit/verify", func(w http.ResponseWriter, r *http.Request) {
		res, err := st.AuditVerify()
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET /v1/raw/tables", func(w http.ResponseWriter, r *http.Request) {
		tables, err := st.ListTables()
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"tables": tables})
	})

	mux.HandleFunc("GET /v1/raw/tables/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		cols, rows, err := st.TableRows(name, qInt(r, "limit"))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"name": name, "columns": cols, "rows": rows})
	})

	mux.Handle("/mcp", s.mcpHandler())

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "Diesen Pfad gibt es nicht.")
	})

	return s.auth(mux)
}
