package kb

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type searchIn struct {
	Query string `json:"query" jsonschema:"Suchwörter, mit UND verknüpft, Präfixsuche"`
	Type  string `json:"type,omitempty" jsonschema:"Dokumenttyp, z. B. rechnung"`
	Limit int    `json:"limit,omitempty" jsonschema:"Höchstzahl der Treffer"`
}

type idIn struct {
	ID string `json:"id" jsonschema:"Kennung des Dokuments, z. B. doc_9f2c41d07ab35e18"`
}

type listIn struct {
	Type   string `json:"type,omitempty" jsonschema:"Dokumenttyp, z. B. rechnung"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Höchstzahl, Vorgabe 50"`
	Offset int    `json:"offset,omitempty" jsonschema:"Überspringt so viele Dokumente"`
}

type noIn struct{}

type schemaIn struct {
	Type    string `json:"type" jsonschema:"Dokumenttyp, z. B. rechnung"`
	Version int    `json:"version,omitempty" jsonschema:"Schemafassung, ohne Angabe die aktuelle"`
}

type auditIn struct {
	EntityID string `json:"entity_id,omitempty" jsonschema:"Kennung des Dokuments oder Typs"`
	Limit    int    `json:"limit,omitempty" jsonschema:"Höchstzahl, Vorgabe 100"`
}

type imageIn struct {
	ID   string `json:"id" jsonschema:"Kennung des Dokuments"`
	Kind string `json:"kind,omitempty" jsonschema:"Bildart: original, cleaned oder annotated. Vorgabe original"`
}

type reviewIn struct {
	ID              string            `json:"id" jsonschema:"Kennung des Dokuments"`
	Verdict         string            `json:"verdict" jsonschema:"Urteil: ok, korrektur_noetig oder abgelehnt"`
	Comment         string            `json:"comment" jsonschema:"Kurze deutsche Begründung"`
	Model           string            `json:"model,omitempty" jsonschema:"Modellname, z. B. grok-4.7"`
	SuggestedFields map[string]string `json:"suggested_fields,omitempty" jsonschema:"Korrigierte Feldwerte, maschinenlesbar"`
	Apply           bool              `json:"apply,omitempty" jsonschema:"true übernimmt suggested_fields als neue Fassung, nur mit Stufe write"`
}

type exportIn struct {
	Type   string `json:"type,omitempty" jsonschema:"Dokumenttyp, z. B. rechnung"`
	Format string `json:"format,omitempty" jsonschema:"json oder csv, Vorgabe json"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Höchstzahl, Vorgabe 100, höchstens 500"`
}

const (
	scopeRead   = "read"
	scopeReview = "review"
	scopeWrite  = "write"
)

type mcpCtxKey struct{ name string }

var (
	mcpScopeCtxKey = &mcpCtxKey{"scope"}
	mcpActorCtxKey = &mcpCtxKey{"actor"}
)

func scopeRank(s string) int {
	switch s {
	case scopeRead:
		return 0
	case scopeReview:
		return 1
	case scopeWrite:
		return 2
	default:
		return -1
	}
}

func normalizeScope(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if scopeRank(s) < 0 {
		return "", false
	}
	return s, true
}

func mcpAllowWrite() bool {
	v := strings.TrimSpace(os.Getenv("KB_MCP_ALLOW_WRITE"))
	return v == "1" || strings.EqualFold(v, "true")
}

// mcpCeiling ist die höchste Stufe, die dieser Server für MCP erlaubt.
// Ist Server.MCPScope gesetzt, gilt allein diese Stufe. Sonst gilt
// KB_MCP_SCOPE, und ohne gültigen Wert review. KB_MCP_ALLOW_WRITE=1 oder
// true hebt die Obergrenze aus der Umgebung auf write.
func (s *Server) mcpCeiling() string {
	if scope, ok := normalizeScope(s.MCPScope); ok {
		return scope
	}
	ceiling := scopeReview
	if scope, ok := normalizeScope(os.Getenv("KB_MCP_SCOPE")); ok {
		ceiling = scope
	}
	if mcpAllowWrite() {
		ceiling = scopeWrite
	}
	return ceiling
}

// mcpScopeFor bestimmt die Stufe einer Anfrage. Die Kopfzeile
// X-Skanu-MCP-Scope kann die Obergrenze nur senken oder gleich lassen.
func (s *Server) mcpScopeFor(r *http.Request) string {
	ceiling := s.mcpCeiling()
	if got, ok := normalizeScope(r.Header.Get("X-Skanu-MCP-Scope")); ok && scopeRank(got) <= scopeRank(ceiling) {
		return got
	}
	return ceiling
}

func mcpScopeFrom(ctx context.Context) string {
	s, _ := ctx.Value(mcpScopeCtxKey).(string)
	if scope, ok := normalizeScope(s); ok {
		return scope
	}
	return scopeRead
}

func mcpActorFrom(ctx context.Context) string {
	s, _ := ctx.Value(mcpActorCtxKey).(string)
	return strings.TrimSpace(s)
}

// toolResult packt einen Wert als JSON-Text in das Ergebnis eines Werkzeugs.
func toolResult(v any, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return nil, nil, err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
}

// mcpServer baut den MCP-Server. Lesen geht in jeder Stufe, Prüfen ab review,
// direktes Überschreiben der Felder nur in write.
func (s *Server) mcpServer() *mcp.Server {
	st := s.Store
	srv := mcp.NewServer(&mcp.Implementation{Name: "skanu-kb", Version: "0.1.0"}, nil)

	mcp.AddTool(srv, &mcp.Tool{Name: "search_documents", Description: "Volltextsuche über Titel, Feldwerte und erkannten Text der Dokumente."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, any, error) {
			hits, err := st.Search(in.Query, in.Type, in.Limit)
			return toolResult(map[string]any{"hits": hits}, err)
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_document", Description: "Ein Dokument mit Bildfassungen, aktuellen Feldern und Fassungsliste."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in idIn) (*mcp.CallToolResult, any, error) {
			return toolResult(st.GetDocument(in.ID))
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "list_documents", Description: "Kurzliste der Dokumente, neueste zuerst."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, any, error) {
			docs, total, err := st.ListDocuments(in.Type, in.Limit, in.Offset)
			if err != nil {
				return nil, nil, err
			}
			short := make([]map[string]any, 0, len(docs))
			for _, d := range docs {
				item := map[string]any{"id": d.ID, "type": d.Type, "title": d.Title, "source_name": d.SourceName,
					"created_at": d.CreatedAt, "updated_at": d.UpdatedAt}
				if d.Fields != nil {
					item["fields"] = d.Fields.Data
				}
				short = append(short, item)
			}
			return toolResult(map[string]any{"documents": short, "total": total}, nil)
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "list_document_types", Description: "Alle Dokumenttypen mit aktueller Schemafassung und Zahl der Dokumente."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ noIn) (*mcp.CallToolResult, any, error) {
			types, err := st.ListTypes()
			return toolResult(map[string]any{"types": types}, err)
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_schema", Description: "Feldliste eines Dokumenttyps in einer Schemafassung."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in schemaIn) (*mcp.CallToolResult, any, error) {
			return toolResult(st.GetSchema(in.Type, in.Version))
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_audit_log", Description: "Protokolleinträge, neueste zuerst, wahlweise zu einem Dokument oder Typ."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in auditIn) (*mcp.CallToolResult, any, error) {
			entries, err := st.AuditList(AuditFilter{EntityID: in.EntityID, Limit: in.Limit})
			return toolResult(map[string]any{"entries": entries}, err)
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_document_image", Description: "Aktuelle Bildfassung eines Dokuments (original, cleaned oder annotated) samt Kurzdaten."},
		s.toolDocumentImage)
	mcp.AddTool(srv, &mcp.Tool{Name: "review_document_fields", Description: "Prüfurteil zu den Feldern. Mit Stufe write und apply werden Korrekturen als neue Fassung übernommen."},
		s.toolReviewFields)
	mcp.AddTool(srv, &mcp.Tool{Name: "export_documents", Description: "Export als JSON oder deutsches CSV mit Semikolon, Dezimalkomma und Datum TT.MM.JJJJ."},
		s.toolExportDocuments)

	return srv
}

func (s *Server) toolDocumentImage(ctx context.Context, _ *mcp.CallToolRequest, in imageIn) (*mcp.CallToolResult, any, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, nil, errors.New("Die Kennung des Dokuments fehlt.")
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "original"
	}
	if !validKind(kind) {
		return nil, nil, fmt.Errorf("Die Art „%s“ ist unbekannt. Erlaubt sind original, cleaned und annotated.", kind)
	}
	doc, err := s.Store.GetDocument(id)
	if err != nil {
		return nil, nil, err
	}
	list := doc.Renditions[kind]
	if len(list) == 0 {
		return nil, nil, errNotFound("Die Bildfassung")
	}
	r := list[len(list)-1]
	f, mimeType, err := s.Store.OpenBlob(r.SHA256)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, nil, errors.New("Das Bild ließ sich nicht lesen.")
	}
	if mimeType == "" {
		mimeType = r.Mime
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	meta, err := json.Marshal(map[string]any{
		"id": id, "kind": kind, "version": r.Version, "sha256": r.SHA256,
		"mime": mimeType, "size": len(data), "width": r.Width, "height": r.Height,
	})
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: string(meta)},
		&mcp.ImageContent{Data: data, MIMEType: mimeType},
	}}, nil, nil
}

func validVerdict(v string) bool {
	return v == "ok" || v == "korrektur_noetig" || v == "abgelehnt"
}

func cleanModel(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

func detailObject(raw json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return out
	}
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]json.RawMessage{}
	}
	return out
}

func (s *Server) toolReviewFields(ctx context.Context, _ *mcp.CallToolRequest, in reviewIn) (*mcp.CallToolResult, any, error) {
	scope := mcpScopeFrom(ctx)
	if scope == scopeRead {
		return nil, nil, errors.New("Keine Schreib- oder Prüfrechte (MCP-Scope ist read).")
	}
	if in.Apply && scope != scopeWrite {
		return nil, nil, errors.New("Direktes Überschreiben erfordert MCP-Scope write; im Modus review nur apply=false möglich.")
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, nil, errors.New("Die Kennung des Dokuments fehlt.")
	}
	verdict := strings.TrimSpace(in.Verdict)
	if !validVerdict(verdict) {
		return nil, nil, fmt.Errorf("Das Urteil „%s“ ist unbekannt. Erlaubt sind ok, korrektur_noetig und abgelehnt.", in.Verdict)
	}
	comment := strings.TrimSpace(in.Comment)
	if comment == "" {
		return nil, nil, errors.New("Die Begründung fehlt.")
	}
	model := cleanModel(in.Model)
	doc, err := s.Store.GetDocument(id)
	if err != nil {
		return nil, nil, err
	}
	cur := &Fields{Data: map[string]string{}, Details: json.RawMessage(`{}`)}
	if doc.Fields != nil {
		cur = doc.Fields
	}
	data := map[string]string{}
	for k, v := range cur.Data {
		data[k] = v
	}
	suggested := map[string]string{}
	for k, v := range in.SuggestedFields {
		suggested[k] = v
	}
	applied := false
	if in.Apply && len(suggested) > 0 {
		for k, v := range suggested {
			data[k] = v
		}
		applied = true
	}
	details := detailObject(cur.Details)
	review, err := json.Marshal(map[string]any{
		"verdict":          verdict,
		"comment":          comment,
		"model":            model,
		"reviewed_at":      now(),
		"applied":          applied,
		"suggested_fields": suggested,
	})
	if err != nil {
		return nil, nil, err
	}
	details["_pruefung"] = review
	var warnungen []any
	if rawW, ok := details["_warnungen"]; ok && len(rawW) > 0 {
		_ = json.Unmarshal(rawW, &warnungen)
	}
	gefiltert := make([]any, 0, len(warnungen)+1)
	for _, w := range warnungen {
		if m, ok := w.(map[string]any); ok && fmt.Sprint(m["code"]) == "mcp_pruefung" {
			continue
		}
		gefiltert = append(gefiltert, w)
	}
	if verdict == "korrektur_noetig" || verdict == "abgelehnt" {
		sev := "warnung"
		titel := "MCP-Prüfung: Korrektur nötig"
		if verdict == "abgelehnt" {
			sev = "kritisch"
			titel = "MCP-Prüfung: Abgelehnt"
		}
		gefiltert = append(gefiltert, map[string]any{
			"code":     "mcp_pruefung",
			"severity": sev,
			"title":    titel,
			"detail":   comment,
			"block":    "mcp_pruefer",
		})
	}
	if len(gefiltert) > 0 {
		if rawW, err := json.Marshal(gefiltert); err == nil {
			details["_warnungen"] = rawW
		}
	} else {
		delete(details, "_warnungen")
	}
	rawDetails, err := json.Marshal(details)
	if err != nil {
		return nil, nil, err
	}
	name := "agent:mcp-pruefer"
	if model != "" {
		name += ":" + model
	}
	actor := Actor{Name: name, Kind: "agent", Reason: comment, RequestID: mcpActorFrom(ctx)}
	version, schemaVersion, err := s.Store.PutFields(ctx, actor, id, FieldsWrite{
		SchemaVersion: cur.SchemaVersion,
		Data:          data,
		Details:       rawDetails,
		OCRText:       cur.OCRText,
	})
	if err != nil {
		return nil, nil, err
	}
	return toolResult(map[string]any{
		"id": id, "version": version, "schema_version": schemaVersion,
		"applied": applied, "verdict": verdict, "model": model,
	}, nil)
}

type exportRow struct {
	ID        string            `json:"id"`
	Type      *string           `json:"type"`
	Title     string            `json:"title"`
	CreatedAt string            `json:"created_at"`
	Fields    map[string]string `json:"fields"`
	Warnings  any               `json:"warnings"`
	Review    any               `json:"review"`
}

func detailsValue(raw json.RawMessage, key string) any {
	obj := detailObject(raw)
	v, ok := obj[key]
	if !ok || len(bytes.TrimSpace(v)) == 0 || string(bytes.TrimSpace(v)) == "null" {
		return nil
	}
	var out any
	if err := json.Unmarshal(v, &out); err != nil {
		return nil
	}
	return out
}

func (s *Server) toolExportDocuments(ctx context.Context, _ *mcp.CallToolRequest, in exportIn) (*mcp.CallToolResult, any, error) {
	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		return nil, nil, fmt.Errorf("Das Format „%s“ ist unbekannt. Erlaubt sind json und csv.", in.Format)
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	docs, _, err := s.Store.ListDocuments(strings.TrimSpace(in.Type), limit, 0)
	if err != nil {
		return nil, nil, err
	}
	if format == "csv" {
		text, err := s.renderExportCSV(strings.TrimSpace(in.Type), docs)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	}
	rows := make([]exportRow, 0, len(docs))
	for _, d := range docs {
		fields := map[string]string{}
		var details json.RawMessage
		if d.Fields != nil {
			if d.Fields.Data != nil {
				fields = d.Fields.Data
			}
			details = d.Fields.Details
		}
		rows = append(rows, exportRow{
			ID: d.ID, Type: d.Type, Title: d.Title, CreatedAt: d.CreatedAt,
			Fields: fields, Warnings: detailsValue(details, "_warnungen"), Review: detailsValue(details, "_pruefung"),
		})
	}
	return toolResult(rows, nil)
}

type exportCol struct {
	key, header, datatype string
}

func (s *Server) exportColumns(typeID string, docs []*Document) ([]exportCol, error) {
	cols := []exportCol{
		{key: "_id", header: "id", datatype: "text"},
		{key: "_typ", header: "typ", datatype: "text"},
		{key: "_titel", header: "titel", datatype: "text"},
		{key: "_angelegt", header: "angelegt", datatype: "datum"},
	}
	seen := map[string]bool{}
	add := func(sc Schema) {
		for _, f := range sc.Fields {
			if seen[f.Key] {
				continue
			}
			seen[f.Key] = true
			header := f.Label
			if header == "" {
				header = f.Key
			}
			cols = append(cols, exportCol{key: f.Key, header: header, datatype: f.Datatype})
		}
	}
	if typeID != "" {
		sc, err := s.Store.GetSchema(typeID, 0)
		if err != nil {
			return nil, err
		}
		add(sc)
		return cols, nil
	}
	need := map[string]bool{}
	for _, d := range docs {
		if d.Type != nil && *d.Type != "" {
			need[*d.Type] = true
		}
	}
	types, err := s.Store.ListTypes()
	if err != nil {
		return nil, err
	}
	for _, t := range types {
		if !need[t.ID] {
			continue
		}
		sc, err := s.Store.GetSchema(t.ID, 0)
		if err != nil {
			return nil, err
		}
		add(sc)
	}
	return cols, nil
}

func exportCell(d *Document, col exportCol) string {
	switch col.key {
	case "_id":
		return d.ID
	case "_typ":
		if d.Type != nil {
			return *d.Type
		}
		return ""
	case "_titel":
		return d.Title
	case "_angelegt":
		return d.CreatedAt
	default:
		if d.Fields != nil && d.Fields.Data != nil {
			return d.Fields.Data[col.key]
		}
		return ""
	}
}

func parseExportNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' && r != '-' && r != '+' {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f != f {
		return 0, false
	}
	return f, true
}

func parseExportDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) > 10 && (s[10] == 'T' || s[10] == ' ') {
		s = s[:10]
	}
	t, err := time.Parse("2006-01-02", s)
	return t, err == nil
}

func germanExportCell(val, datatype string) string {
	switch datatype {
	case "betrag":
		if f, ok := parseExportNumber(val); ok {
			return strings.Replace(strconv.FormatFloat(f, 'f', 2, 64), ".", ",", 1)
		}
	case "zahl":
		if _, ok := parseExportNumber(val); ok {
			return strings.Replace(strings.TrimSpace(val), ".", ",", 1)
		}
	case "datum":
		if t, ok := parseExportDay(val); ok {
			return t.Format("02.01.2006")
		}
	}
	return val
}

func csvDefuse(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		if _, ok := parseExportNumber(strings.Replace(s, ",", ".", 1)); ok {
			return s
		}
		return "'" + s
	}
	return s
}

func (s *Server) renderExportCSV(typeID string, docs []*Document) (string, error) {
	cols, err := s.exportColumns(typeID, docs)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	w.UseCRLF = true
	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = csvDefuse(c.header)
	}
	if err := w.Write(header); err != nil {
		return "", err
	}
	row := make([]string, len(cols))
	for _, d := range docs {
		for i, c := range cols {
			row[i] = csvDefuse(germanExportCell(exportCell(d, c), c.datatype))
		}
		if err := w.Write(row); err != nil {
			return "", err
		}
	}
	w.Flush()
	return buf.String(), w.Error()
}

func (s *Server) mcpHandler() http.Handler {
	srv := s.mcpServer()
	inner := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// Der Zugang ist durch den Token geschützt und wird über die App
		// durchgereicht, deren Host-Kopfzeile hier ankommt.
		DisableLocalhostProtection: true,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope := s.mcpScopeFor(r)
		actor := strings.TrimSpace(r.Header.Get("X-Skanu-Actor"))
		ctx := context.WithValue(r.Context(), mcpScopeCtxKey, scope)
		ctx = context.WithValue(ctx, mcpActorCtxKey, actor)
		inner.ServeHTTP(w, r.WithContext(ctx))
	})
}
