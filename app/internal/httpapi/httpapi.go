// Package httpapi mounts the routes of the app that do not belong to the
// workflow engine or the agents: health, live events, the shared log, the
// pass-through to the knowledge base, blobs, settings and the web files.
package httpapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"skanu/app/internal/audit"
	"skanu/app/internal/core"
	"skanu/app/internal/events"
	"skanu/app/internal/export"
	"skanu/app/internal/imaging"
	"skanu/app/internal/kbclient"
	"skanu/app/internal/settings"
	"skanu/app/internal/store"
)

// API bundles what the handlers need.
type API struct {
	Log      *audit.Log
	Bus      *events.Bus
	Blobs    *store.Blobs
	KB       *kbclient.Client
	Settings *settings.Store
	WebDir   string
}

// Register mounts all routes on mux.
func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", a.health)
	mux.HandleFunc("GET /api/events", a.events)
	mux.HandleFunc("GET /api/log", a.logList)
	mux.HandleFunc("GET /api/log/verify", a.logVerify)
	mux.HandleFunc("GET /api/blobs/{sha}", a.blob)
	mux.HandleFunc("GET /api/blobs/{sha}/seiten", a.pdfSeiten)
	mux.HandleFunc("GET /api/blobs/{sha}/seiten/{n}", a.pdfSeite)
	mux.HandleFunc("GET /api/settings", a.settingsGet)
	mux.HandleFunc("PUT /api/settings", a.settingsPut)
	mux.HandleFunc("GET /api/kb/documents/{id}/pdf", a.documentPDF)
	mux.Handle("/api/kb/", a.kbProxy())
	mux.Handle("/kb/mcp", a.mcpProxy())
	mux.Handle("/kb/mcp/", a.mcpProxy())
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		Error(w, http.StatusNotFound, "not_found", "Diesen Pfad gibt es nicht.")
	})
	mux.Handle("/", a.web())
}

// JSON writes v as JSON.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Error writes the error envelope of the contract.
func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// Recover turns a panic in a handler into a 500 instead of a dropped connection.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				log.Printf("panic %s %s: %v", r.Method, r.URL.Path, v)
				Error(w, http.StatusInternalServerError, "internal", "Interner Fehler.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ---- health ---------------------------------------------------------------

func present(v string) string {
	if v != "" {
		return "ok"
	}
	return "fehlt"
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	kb := "fehler"
	if a.KB.Healthy(r.Context()) {
		kb = "ok"
	}
	JSON(w, 200, map[string]string{
		"app":    "ok",
		"kb":     kb,
		"liquid": present(a.Settings.Get(core.SettingLiquidAPIKey)),
		"llm":    present(a.Settings.Get(core.SettingLLMAPIKey)),
	})
}

// ---- live events ----------------------------------------------------------

// WriteSSE writes one event in the envelope of the contract.
func WriteSSE(w io.Writer, e core.Event) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", e.Seq, e.Type, b)
	return err
}

func (a *API) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		Error(w, 500, "internal", "Live-Ereignisse werden nicht unterstützt.")
		return
	}
	after := int64(-1)
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			after = n
		}
	}
	ch, missed := a.Bus.SubscribeFrom(r.Context(), after)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	fmt.Fprint(w, ": verbunden\n\n")
	for _, e := range missed {
		WriteSSE(w, e)
	}
	fl.Flush()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		case e, ok := <-ch:
			if !ok {
				return
			}
			if err := WriteSSE(w, e); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// ---- shared log -----------------------------------------------------------

func (a *API) logList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	source := q.Get("source")
	if source == "" {
		source = "alle"
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	f := audit.Filter{Actor: q.Get("actor"), Action: q.Get("action"), Entity: q.Get("entity"), Q: q.Get("q"), Before: q.Get("before"), Limit: limit}
	entries := []audit.Entry{}
	var kbErr string
	if source == "alle" || source == "app" {
		es, err := a.Log.List(r.Context(), f)
		if err != nil {
			Error(w, 500, "internal", "Das Protokoll ist nicht lesbar: "+err.Error())
			return
		}
		entries = append(entries, es...)
	}
	if source == "alle" || source == "kb" {
		v := url.Values{"order": {"desc"}, "limit": {"1000"}}
		for from, to := range map[string]string{"actor": "actor", "action": "action", "entity": "entity_id", "q": "q"} {
			if s := q.Get(from); s != "" {
				v.Set(to, s)
			}
		}
		es, err := a.KB.Audit(r.Context(), v)
		if err != nil {
			kbErr = err.Error()
		}
		for _, e := range es {
			if f.Before != "" && e.TS >= f.Before {
				continue
			}
			data, _ := json.Marshal(map[string]any{"seq": e.Seq, "hash": e.Hash, "prevHash": e.PrevHash, "requestId": e.RequestID, "actorKind": e.ActorKind})
			entries = append(entries, audit.Entry{
				ID: "k_" + strconv.FormatInt(e.Seq, 10), Source: "kb", At: e.TS, Actor: e.Actor, Action: e.Action,
				EntityType: e.EntityType, EntityID: e.EntityID, Reason: e.Reason,
				Before: nonNull(e.Before), After: nonNull(e.After), Data: data,
			})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].At > entries[j].At })
	if len(entries) > limit {
		entries = entries[:limit]
	}
	out := map[string]any{"entries": entries}
	if len(entries) == limit {
		out["nextBefore"] = entries[len(entries)-1].At
	}
	if kbErr != "" {
		out["warning"] = "Das Protokoll der Wissensbasis ist gerade nicht erreichbar."
	}
	JSON(w, 200, out)
}

func nonNull(m json.RawMessage) json.RawMessage {
	if len(m) == 0 || string(m) == "null" || string(m) == `""` {
		return nil
	}
	return m
}

func (a *API) logVerify(w http.ResponseWriter, r *http.Request) {
	appRes, err := a.Log.Verify(r.Context())
	if err != nil {
		Error(w, 500, "internal", "Das Protokoll der App ist nicht prüfbar: "+err.Error())
		return
	}
	out := map[string]any{"ok": false, "app": appRes}
	raw, err := a.KB.AuditVerify(r.Context())
	if err != nil {
		out["entries"] = 0
		out["head"] = ""
		out["error"] = map[string]string{"code": "kb_unreachable", "message": "Die Wissensbasis ist nicht erreichbar."}
		JSON(w, 200, out)
		return
	}
	var kb map[string]any
	if err := json.Unmarshal(raw, &kb); err != nil || kb == nil {
		out["entries"] = 0
		out["head"] = ""
		out["error"] = map[string]string{"code": "kb_invalid_response", "message": "Die Prüfantwort der Wissensbasis ist ungültig."}
		JSON(w, 200, out)
		return
	}
	for k, v := range kb {
		out[k] = v
	}
	if bad, has := kb["first_bad_seq"]; has && bad != nil {
		out["firstBadSeq"] = bad
	}
	out["kb"] = kb
	kbOK, _ := kb["ok"].(bool)
	out["ok"] = kbOK && appRes.OK
	// Compare with the head the app noted in its own log: a chain that was
	// recomputed as a whole is consistent in itself but no longer contains it.
	if es, err := a.Log.List(r.Context(), audit.Filter{Action: "kb.head", Limit: 1}); err == nil && len(es) == 1 {
		var noted struct {
			Seq  int64  `json:"seq"`
			Hash string `json:"hash"`
		}
		_ = json.Unmarshal(es[0].Data, &noted)
		check := map[string]any{"seq": noted.Seq, "hash": noted.Hash, "notedAt": es[0].At, "ok": true}
		if noted.Seq > 0 {
			got, err := a.KB.Audit(r.Context(), url.Values{"after_seq": {strconv.FormatInt(noted.Seq-1, 10)}, "order": {"asc"}, "limit": {"1"}})
			if err != nil || len(got) != 1 || got[0].Seq != noted.Seq || got[0].Hash != noted.Hash {
				check["ok"] = false
				out["ok"] = false
			}
		}
		out["notedHead"] = check
	}
	if seq, hash, err := a.KB.AuditHead(r.Context()); err == nil && out["ok"] == true {
		a.NoteHead(r.Context(), seq, hash)
	}
	JSON(w, 200, out)
}

// ---- blobs ----------------------------------------------------------------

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

func (a *API) blob(w http.ResponseWriter, r *http.Request) {
	sha := strings.TrimPrefix(r.PathValue("sha"), "blob:")
	data, mimeType, err := a.Blobs.Get(r.Context(), sha)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			Error(w, 404, "not_found", "Dieses Bild gibt es nicht.")
			return
		}
		Error(w, 500, "internal", "Das Bild ist nicht lesbar.")
		return
	}
	ct, safeRaster := safeBlobContentType(mimeType)
	if !safeRaster {
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// pdfBlob loads an uploaded PDF from the blob store; anything else is 404.
func (a *API) pdfBlob(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	sha := strings.TrimPrefix(r.PathValue("sha"), "blob:")
	data, mimeType, err := a.Blobs.Get(r.Context(), sha)
	if err != nil || !strings.HasPrefix(mimeType, "application/pdf") {
		Error(w, 404, "not_found", "Zu dieser Datei gibt es keine PDF.")
		return nil, false
	}
	return data, true
}

// pdfSeiten tells how many pages an uploaded PDF has. The knowledge base keeps
// only the first page as image; the side panels show the rest from here.
func (a *API) pdfSeiten(w http.ResponseWriter, r *http.Request) {
	data, ok := a.pdfBlob(w, r)
	if !ok {
		return
	}
	n, err := imaging.PDFPages(data)
	if err != nil {
		Error(w, 422, "pdf_unreadable", "Die PDF ist nicht lesbar.")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	JSON(w, 200, map[string]any{"seiten": n})
}

// pdfSeite renders page n (from 1) of an uploaded PDF as JPEG.
func (a *API) pdfSeite(w http.ResponseWriter, r *http.Request) {
	data, ok := a.pdfBlob(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 || n > 200 {
		Error(w, 400, "bad_page", "Ungültige Seitenzahl.")
		return
	}
	img, err := imaging.DecodePDFPage(data, n-1)
	if err != nil {
		Error(w, 404, "not_found", "Diese Seite gibt es nicht.")
		return
	}
	jpg, err := imaging.EncodeJPEG(imaging.Resize(img, 1600), 85)
	if err != nil {
		Error(w, 500, "internal", "Die Seite ließ sich nicht umwandeln.")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(jpg)
}

// ---- settings -------------------------------------------------------------

func (a *API) settingsView(ctx context.Context) map[string]any {
	vals := map[string]string{}
	src := map[string]string{}
	for _, d := range settings.Defs {
		vals[d.Key] = a.Settings.Shown(d)
		_, s := a.Settings.Lookup(d.Key)
		src[d.Key] = s
	}
	kb := "fehler"
	if a.KB.Healthy(ctx) {
		kb = "ok"
	}
	return map[string]any{
		"settings": vals,
		"sources":  src,
		"status": map[string]string{
			"liquid": present(a.Settings.Get(core.SettingLiquidAPIKey)),
			"llm":    present(a.Settings.Get(core.SettingLLMAPIKey)),
			"kb":     kb,
		},
	}
}

func (a *API) settingsGet(w http.ResponseWriter, r *http.Request) {
	JSON(w, 200, a.settingsView(r.Context()))
}

func validBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (a *API) settingsPut(w http.ResponseWriter, r *http.Request) {
	var body map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		Error(w, 400, "bad_request", "Die Einstellungen sind kein gültiges JSON.")
		return
	}
	if inner, ok := body["settings"]; ok {
		var m map[string]json.RawMessage
		if json.Unmarshal(inner, &m) == nil {
			body = m
		}
	}
	// Zuerst alle Felder vollständig dekodieren und validieren, bevor irgendetwas
	// geschrieben wird.
	updates := map[string]string{}
	changed := map[string]bool{}
	for _, d := range settings.Defs {
		rawV, ok := body[d.Key]
		if !ok {
			continue
		}
		var v string
		if json.Unmarshal(rawV, &v) != nil {
			Error(w, 400, "bad_request", "Der Wert für "+d.Key+" muss Text sein.")
			return
		}
		v = strings.TrimSpace(v)
		if strings.HasPrefix(v, "••••") { // the masked value came back unchanged
			continue
		}
		if v != "" && settings.KeyOf(d.Key) != "" && !validBaseURL(v) {
			Error(w, 400, "bad_request", "Die Adresse für "+d.Key+" muss mit http:// oder https:// beginnen und einen Host enthalten.")
			return
		}
		if canon, ok := settings.Canonical(d.Key, v); !ok {
			Error(w, 400, "bad_request", "Der Wert für "+d.Key+" muss einer von "+strings.Join(d.Allowed, ", ")+" sein.")
			return
		} else {
			v = canon
		}
		if v == a.Settings.Get(d.Key) {
			continue
		}
		updates[d.Key] = v
		changed[d.Key] = true
	}
	// A changed address needs its key entered again; the old key is dropped.
	droppedKeys := map[string]bool{}
	for _, d := range settings.Defs {
		if k := settings.KeyOf(d.Key); k != "" && changed[d.Key] && !changed[k] {
			updates[k] = ""
			droppedKeys[k] = true
		}
	}
	if len(updates) > 0 {
		before := map[string]string{}
		for _, d := range settings.Defs {
			if changed[d.Key] || droppedKeys[d.Key] {
				before[d.Key] = a.Settings.Shown(d)
			}
		}
		if err := a.Settings.SetBatch(updates); err != nil {
			Error(w, 500, "internal", "Die Einstellungen konnten nicht gespeichert werden.")
			return
		}
		after := map[string]string{}
		for _, d := range settings.Defs {
			if changed[d.Key] || droppedKeys[d.Key] {
				after[d.Key] = a.Settings.Shown(d)
			}
		}
		b, _ := json.Marshal(before)
		af, _ := json.Marshal(after)
		ctx := core.WithActor(r.Context(), core.UserActor)
		a.Log.Log(ctx, core.LogEntry{Action: "settings.update", EntityType: "settings", EntityID: "app", Reason: "Einstellungen geändert", Before: b, After: af})
	}
	JSON(w, 200, a.settingsView(r.Context()))
}

// ---- pass-through to the knowledge base -----------------------------------

var (
	kbWriteFields = regexp.MustCompile(`^/v1/documents/[^/]+/fields$`)
	kbWriteDoc    = regexp.MustCompile(`^/v1/documents/[^/]+$`)
)

func (a *API) target() *url.URL {
	u, err := url.Parse(a.KB.BaseURL)
	if err != nil {
		u = &url.URL{Scheme: "http", Host: "127.0.0.1:8081"}
	}
	return u
}

func proxyError(w http.ResponseWriter, r *http.Request, err error) {
	Error(w, http.StatusBadGateway, "kb_unreachable", "Die Wissensbasis ist nicht erreichbar.")
}

func proxyTransport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 30 * time.Second
	return tr
}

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

// documentPDF returns one document image as a single-page PDF.
func (a *API) documentPDF(w http.ResponseWriter, r *http.Request) {
	if a == nil || a.KB == nil {
		Error(w, http.StatusBadGateway, "kb_unreachable", "Die Wissensbasis ist nicht erreichbar.")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		Error(w, http.StatusBadRequest, "bad_request", "Die Dokumentkennung fehlt.")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if kind == "" {
		kind = "cleaned"
	}
	switch kind {
	case "cleaned", "original", "annotated":
	default:
		Error(w, http.StatusBadRequest, "ungueltig", "Die Bildfassung muss cleaned, original oder annotated sein.")
		return
	}
	doc, err := a.KB.GetDocument(r.Context(), id)
	if err != nil {
		var ke *kbclient.Error
		if errors.As(err, &ke) && ke.Status == http.StatusNotFound {
			Error(w, http.StatusNotFound, "nicht_gefunden", "Dieses Dokument gibt es nicht.")
			return
		}
		Error(w, http.StatusBadGateway, "kb_unreachable", "Die Wissensbasis ist nicht erreichbar.")
		return
	}
	data, _, err := a.KB.GetRendition(r.Context(), id, kind)
	used := kind
	if (err != nil || len(data) == 0) && kind == "cleaned" {
		used = "original"
		data, _, err = a.KB.GetRendition(r.Context(), id, used)
	}
	if err != nil || len(data) == 0 {
		Error(w, http.StatusNotFound, "nicht_gefunden", "Für dieses Dokument liegt keine Bildfassung vor.")
		return
	}
	width, height := 0, 0
	if list := doc.Renditions[used]; len(list) > 0 {
		last := list[len(list)-1]
		width, height = last.Width, last.Height
	}
	pdf, err := export.ImagesToPDF([]export.PDFPage{{JPEG: data, Width: width, Height: height}}, doc.Title)
	if err != nil {
		Error(w, http.StatusUnprocessableEntity, "ungueltig", "Aus der Bildfassung ließ sich kein PDF erzeugen.")
		return
	}
	name := pdfSlug(doc, id) + ".pdf"
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(pdf)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdf)
}

func pdfSlug(doc core.KBDocument, fallback string) string {
	if doc.Fields != nil && len(doc.Fields.Details) > 0 {
		var det map[string]any
		if json.Unmarshal(doc.Fields.Details, &det) == nil {
			if s, ok := det["_slug"].(string); ok {
				if name := safePDFName(s); name != "" {
					return name
				}
			}
		}
	}
	if name := safePDFName(fallback); name != "" {
		return name
	}
	return "dokument"
}

func safePDFName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 64 {
		out = strings.Trim(out[:64], "_-")
	}
	return out
}

// kbProxy forwards /api/kb/... to /v1/... of the knowledge base. Reading uses
// the read token. Writing is limited to the two corrections a user may make
// and always carries the actor user:peter.
func (a *API) kbProxy() http.Handler {
	t := a.target()
	rp := &httputil.ReverseProxy{
		Transport: proxyTransport(),
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(t)
			pr.Out.URL.Path = "/v1/" + strings.TrimPrefix(pr.In.URL.Path, "/api/kb/")
			pr.Out.URL.RawPath = ""
			pr.Out.Host = t.Host
			pr.Out.Header.Del("Accept-Encoding")
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Del(core.HeaderInternal)
			pr.Out.Header.Del(core.HeaderConfirmedBy)
			for _, h := range []string{"X-Skanu-Actor", "X-Skanu-Actor-Kind", "X-Skanu-Reason"} {
				pr.Out.Header.Del(h)
			}
			if pr.In.Method == http.MethodGet || pr.In.Method == http.MethodHead {
				pr.Out.Header.Set("Authorization", "Bearer "+a.KB.ReadToken)
				return
			}
			reason := strings.TrimSpace(pr.In.Header.Get("X-Skanu-Reason"))
			if un, err := url.PathUnescape(reason); err == nil {
				reason = strings.TrimSpace(un)
			}
			if reason == "" {
				reason = strings.TrimSpace(core.ReasonFrom(pr.In.Context()))
			}
			if reason == "" {
				reason = "Korrektur durch den Nutzer"
			}
			pr.Out.Header.Set("Authorization", "Bearer "+a.KB.WriteToken)
			kbclient.SetActorHeaders(pr.Out.Header, actingUser(pr.In), reason)
		},
		ErrorHandler: proxyError,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hasBadPath(r.URL) {
			Error(w, http.StatusBadRequest, "bad_request", "Ungültiger Pfad.")
			return
		}
		p := "/v1/" + strings.TrimPrefix(r.URL.Path, "/api/kb/")
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		case http.MethodPut:
			if !kbWriteFields.MatchString(p) {
				Error(w, http.StatusForbidden, "forbidden", "Diesen Schreibzugriff reicht die App nicht an die Wissensbasis durch.")
				return
			}
		case http.MethodPatch:
			if !kbWriteDoc.MatchString(p) {
				Error(w, http.StatusForbidden, "forbidden", "Diesen Schreibzugriff reicht die App nicht an die Wissensbasis durch.")
				return
			}
		default:
			Error(w, http.StatusMethodNotAllowed, "method_not_allowed", "Die Wissensbasis ist über die App nur lesbar; erlaubt sind Korrekturen an Feldern, Titel und Typ.")
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			rp.ServeHTTP(w, r)
			return
		}
		a.correct(rp, w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(c int) { s.status = c; s.ResponseWriter.WriteHeader(c) }

// correct forwards a correction by the user and announces what changed as
// "document.corrected", so that the run statistics can count corrections.
func (a *API) correct(rp http.Handler, w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/kb/documents/"), "/")
	docID := parts[0]
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		Error(w, 400, "bad_request", "Die Anfrage ist nicht lesbar.")
		return
	}
	var meta struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(body, &meta)
	if reason := strings.TrimSpace(meta.Reason); reason != "" {
		r = r.WithContext(core.WithReason(r.Context(), reason))
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	before, _ := a.KB.GetDocument(r.Context(), docID)
	sw := &statusWriter{ResponseWriter: w, status: 200}
	rp.ServeHTTP(sw, r)
	if sw.status >= 300 {
		return
	}
	type change struct {
		Field  string `json:"field"`
		Before string `json:"before"`
		After  string `json:"after"`
	}
	changed := []change{}
	docType := ""
	if before.Type != nil {
		docType = *before.Type
	}
	if r.Method == http.MethodPut {
		var in struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(body, &in)
		old := map[string]string{}
		if before.Fields != nil {
			old = before.Fields.Data
		}
		keys := map[string]bool{}
		for k := range old {
			keys[k] = true
		}
		for k := range in.Data {
			keys[k] = true
		}
		for k := range keys {
			nv := ""
			if v, ok := in.Data[k]; ok && v != nil {
				nv = fmt.Sprint(v)
			}
			if old[k] != nv {
				changed = append(changed, change{k, old[k], nv})
			}
		}
	} else {
		var in struct {
			Title *string `json:"title"`
			Type  *string `json:"type"`
		}
		_ = json.Unmarshal(body, &in)
		if in.Title != nil && *in.Title != before.Title {
			changed = append(changed, change{"_titel", before.Title, *in.Title})
		}
		if in.Type != nil && *in.Type != docType {
			changed = append(changed, change{"_typ", docType, *in.Type})
			docType = *in.Type
		}
	}
	sort.Slice(changed, func(i, j int) bool { return changed[i].Field < changed[j].Field })
	if len(changed) > 0 {
		a.Bus.Publish(core.Event{Type: "document.corrected", Data: map[string]any{"docId": docID, "docType": docType, "actor": actingUser(r), "changed": changed}})
	}
}

// actingUser is a two-initial human from X-Skanu-Actor, otherwise the default user.
func actingUser(r *http.Request) string {
	if u, ok := core.HeaderUser(r.Header.Get(core.HeaderActor)); ok {
		return u
	}
	return core.UserActor
}

// BasicAuth asks for a login on everything except /api/health when user and
// password are set. Calls the app makes to itself carry the internal secret.
func BasicAuth(user, pass, internal string, next http.Handler) http.Handler {
	if user == "" || pass == "" {
		return next
	}
	eq := func(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" || (internal != "" && eq(r.Header.Get(core.HeaderInternal), internal)) {
			next.ServeHTTP(w, r)
			return
		}
		u, p, ok := r.BasicAuth()
		if !ok || !eq(u, user) || !eq(p, pass) {
			w.Header().Set("WWW-Authenticate", `Basic realm="skanu", charset="UTF-8"`)
			Error(w, http.StatusUnauthorized, "unauthorized", "Bitte anmelden.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// mcpProxy forwards /kb/mcp to the MCP server of the knowledge base with the
// read token. That server offers reading tools only.
func (a *API) mcpProxy() http.Handler {
	t := a.target()
	rp := &httputil.ReverseProxy{
		Transport: proxyTransport(),
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(t)
			pr.Out.URL.Path = "/mcp" + strings.TrimPrefix(pr.In.URL.Path, "/kb/mcp")
			pr.Out.URL.RawPath = ""
			pr.Out.Host = t.Host
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Set("Authorization", "Bearer "+a.KB.ReadToken)
		},
		FlushInterval: -1,
		ErrorHandler:  proxyError,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hasBadPath(r.URL) {
			Error(w, http.StatusBadRequest, "bad_request", "Ungültiger Pfad.")
			return
		}
		rp.ServeHTTP(w, r)
	})
}

// ---- web files ------------------------------------------------------------

// web serves SKANU_WEB_DIR; unknown paths get index.html so that the router
// of the single-page app can take over.
func (a *API) web() http.Handler {
	fs := http.FileServer(http.Dir(a.WebDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			Error(w, http.StatusMethodNotAllowed, "method_not_allowed", "Diese Methode ist hier nicht erlaubt.")
			return
		}
		index := filepath.Join(a.WebDir, "index.html")
		if _, err := os.Stat(index); err != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprintln(w, "skanu läuft. Die Oberfläche ist noch nicht gebaut (web/dist fehlt); in der Entwicklung läuft sie unter http://localhost:5173.")
			return
		}
		clean := filepath.Join(a.WebDir, filepath.FromSlash(strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+r.URL.Path)), "/")))
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			if st, err := os.Stat(clean); err != nil || st.IsDir() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			fs.ServeHTTP(w, r)
			return
		}
		if st, err := os.Stat(clean); err != nil || st.IsDir() || r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			http.ServeFile(w, r, index)
			return
		}
		fs.ServeHTTP(w, r)
	})
}

// NoteHead writes the head of the knowledge base's hash chain into the app's
// log, unless that head is already the last one noted.
func (a *API) NoteHead(ctx context.Context, seq int64, hash string) {
	if es, err := a.Log.List(ctx, audit.Filter{Action: "kb.head", Limit: 1}); err == nil && len(es) == 1 && bytes.Contains(es[0].Data, []byte(hash)) {
		return
	}
	data, _ := json.Marshal(map[string]any{"seq": seq, "hash": hash})
	a.Log.Log(ctx, core.LogEntry{Actor: "system", Action: "kb.head", EntityType: "kb", EntityID: "audit_log", Reason: "Kopf der Hash-Kette der Wissensbasis festgehalten", Data: data})
}
