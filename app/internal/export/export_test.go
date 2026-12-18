package export

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	_ "modernc.org/sqlite"

	"skanu/app/internal/core"
)

type fakeKB struct {
	core.KB
	docs  []core.KBDocument
	calls int
	jpeg  []byte
}

func (k *fakeKB) GetRendition(context.Context, string, string) ([]byte, string, error) {
	if len(k.jpeg) == 0 {
		return nil, "", errors.New("keine Bildfassung")
	}
	return k.jpeg, "image/jpeg", nil
}

func (k *fakeKB) ListTypes(context.Context) ([]core.KBType, error) {
	return []core.KBType{{ID: "rechnung", Label: "Rechnung"}}, nil
}

func (k *fakeKB) GetSchema(_ context.Context, typeID string, _ int) (core.KBSchema, error) {
	if typeID != "rechnung" {
		return core.KBSchema{}, errors.New("unbekannt")
	}
	return core.KBSchema{TypeID: typeID, Version: 1, Fields: []core.KBSchemaField{
		{Key: "lieferant", Label: "Lieferant", Datatype: "text"},
		{Key: "datum", Label: "Rechnungsdatum", Datatype: "datum"},
		{Key: "brutto", Label: "Bruttobetrag", Datatype: "betrag"},
		{Key: "menge", Label: "Menge", Datatype: "zahl"},
	}}, nil
}

func (k *fakeKB) ListDocuments(_ context.Context, _ string, limit, offset int) ([]core.KBDocument, error) {
	k.calls++
	if offset >= len(k.docs) {
		return nil, nil
	}
	end := min(offset+limit, len(k.docs))
	return k.docs[offset:end], nil
}

type fakeLog struct{ entries []core.LogEntry }

func (l *fakeLog) Log(_ context.Context, e core.LogEntry) (string, error) {
	l.entries = append(l.entries, e)
	return fmt.Sprint(len(l.entries)), nil
}

func doc(id, lieferant, datum, brutto, menge string) core.KBDocument {
	return core.KBDocument{ID: id, Title: "Titel " + id, SourceName: id + ".pdf", CreatedAt: "2026-12-18T09:30:00Z",
		Fields: &core.KBFields{Data: map[string]string{"lieferant": lieferant, "datum": datum, "brutto": brutto, "menge": menge}}}
}

func setup(t *testing.T, docs ...core.KBDocument) (*http.ServeMux, *fakeKB, *fakeLog) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	kb, lg := &fakeKB{docs: docs}, &fakeLog{}
	mux := http.NewServeMux()
	if err := Register(mux, core.Deps{DB: db, KB: kb, Log: lg}); err != nil {
		t.Fatal(err)
	}
	return mux, kb, lg
}

func call(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

var sample = []core.KBDocument{
	doc("d1", "Müller GmbH", "2026-12-11", "148.80", "3"),
	doc("d2", "=HYPERLINK(\"x\")", "2026-11-02", "-12.5", "1.5"),
	doc("d3", "Bäcker; Sohn", "kein Datum", "ca. 20", "2"),
}

func TestCSVGermanFormat(t *testing.T) {
	mux, _, lg := setup(t, sample...)
	rec := call(mux, "POST", "/api/export/run", `{"docType":"rechnung","format":"csv"}`)
	if rec.Code != 200 {
		t.Fatalf("Status %d: %s", rec.Code, rec.Body)
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, `attachment; filename="rechnung_`) || !strings.HasSuffix(cd, `.csv"`) {
		t.Errorf("Content-Disposition: %s", cd)
	}
	want := "\xEF\xBB\xBFLieferant;Rechnungsdatum;Bruttobetrag;Menge\r\n" +
		"Müller GmbH;11.12.2026;148,80;3\r\n" +
		"\"'=HYPERLINK(\"\"x\"\")\";02.11.2026;-12,50;1,5\r\n" +
		"\"Bäcker; Sohn\";kein Datum;ca. 20;2\r\n"
	if got := rec.Body.String(); got != want {
		t.Errorf("CSV\n got: %q\nwant: %q", got, want)
	}
	if len(lg.entries) != 1 || lg.entries[0].Action != "export.run" || lg.entries[0].EntityType != "export" ||
		!strings.Contains(string(lg.entries[0].Data), `"rows":3`) {
		t.Errorf("Protokoll: %+v", lg.entries)
	}
}

func TestDefuse(t *testing.T) {
	for in, want := range map[string]string{
		"=1+1": "'=1+1", "+49 170": "'+49 170", "-abc": "'-abc", "@x": "'@x",
		"-12,50": "-12,50", "+3": "+3", "normal": "normal", "": "",
	} {
		if got := defuse(in); got != want {
			t.Errorf("defuse(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestXLSX(t *testing.T) {
	mux, _, _ := setup(t, sample...)
	rec := call(mux, "POST", "/api/export/run", `{"docType":"rechnung","format":"xlsx"}`)
	if rec.Code != 200 {
		t.Fatalf("Status %d: %s", rec.Code, rec.Body)
	}
	f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got := f.GetSheetName(0); got != "Rechnung" {
		t.Fatalf("Blattname %q", got)
	}
	get := func(ref string, raw bool) string {
		var opts []excelize.Options
		if raw {
			opts = append(opts, excelize.Options{RawCellValue: true})
		}
		v, err := f.GetCellValue("Rechnung", ref, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	checks := []struct {
		ref  string
		raw  bool
		want string
	}{
		{"A1", false, "Lieferant"}, {"C1", false, "Bruttobetrag"},
		{"A2", false, "Müller GmbH"},
		{"B2", false, "11.12.2026"}, {"B2", true, "46367"}, // echtes Datum
		{"C2", true, "148.8"}, {"C2", false, "148.80"}, // echte Zahl
		{"C3", true, "-12.5"}, {"D3", true, "1.5"},
		{"A3", false, `=HYPERLINK("x")`}, // Text, keine Formel
		{"B4", false, "kein Datum"}, {"C4", false, "ca. 20"},
		{"B5", false, "Summe"},
	}
	for _, c := range checks {
		if got := get(c.ref, c.raw); got != c.want {
			t.Errorf("%s (raw=%v) = %q, erwartet %q", c.ref, c.raw, got, c.want)
		}
	}
	if typ, _ := f.GetCellType("Rechnung", "A3"); typ == excelize.CellTypeFormula {
		t.Error("A3 ist eine Formel")
	}
	if formula, _ := f.GetCellFormula("Rechnung", "C5"); formula != "SUM(C2:C4)" {
		t.Errorf("Summenformel %q", formula)
	}
	if v, err := f.CalcCellValue("Rechnung", "C5", excelize.Options{RawCellValue: true}); err != nil || v != "136.3" {
		t.Errorf("Summe = %q, %v", v, err)
	}
	style, _ := f.GetCellStyle("Rechnung", "A1")
	if st, err := f.GetStyle(style); err != nil || st.Font == nil || !st.Font.Bold {
		t.Error("Kopfzeile ist nicht fett")
	}
	if p, err := f.GetPanes("Rechnung"); err != nil || !p.Freeze || p.YSplit != 1 {
		t.Errorf("Kopfzeile nicht fixiert: %+v %v", p, err)
	}
	if w, _ := f.GetColWidth("Rechnung", "A"); w < 12 {
		t.Errorf("Spalte A zu schmal: %v", w)
	}
}

func TestEmptyAndUnknownType(t *testing.T) {
	mux, _, _ := setup(t)
	rec := call(mux, "POST", "/api/export/run", `{"docType":"rechnung","format":"csv"}`)
	if rec.Code != 200 || rec.Body.String() != "\xEF\xBB\xBFLieferant;Rechnungsdatum;Bruttobetrag;Menge\r\n" {
		t.Errorf("leerer Export: %d %q", rec.Code, rec.Body)
	}
	rec = call(mux, "POST", "/api/export/run", `{"docType":"rechnung","format":"xlsx"}`)
	if _, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes())); rec.Code != 200 || err != nil {
		t.Errorf("leere XLSX: %d %v", rec.Code, err)
	}
	rec = call(mux, "POST", "/api/export/run", `{"docType":"gibtsnicht","format":"csv"}`)
	var e struct {
		Error struct{ Code, Message string }
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if rec.Code != 404 || e.Error.Code == "" || !strings.Contains(e.Error.Message, "gibtsnicht") {
		t.Errorf("unbekannter Typ: %d %s", rec.Code, rec.Body)
	}
}

func TestTemplatesAndRunWithTemplate(t *testing.T) {
	docs := append([]core.KBDocument{}, sample...)
	for i := range 450 { // erzwingt drei Seiten
		docs = append(docs, doc(fmt.Sprintf("x%03d", i), "Klein", "2025-01-01", "1.00", "1"))
	}
	mux, kb, lg := setup(t, docs...)

	rec := call(mux, "POST", "/api/export/templates", `{"name":"Große Rechnungen","docType":"rechnung",
		"columns":[{"field":"_id","header":"Nr","format":"text"},{"field":"_angelegt","header":"Angelegt","format":"datum"},{"field":"brutto","header":"Brutto","format":"betrag"}],
		"filter":[{"field":"brutto","op":">","value":"5"}],"sort":{"field":"brutto","dir":"desc"}}`)
	if rec.Code != 201 {
		t.Fatalf("anlegen: %d %s", rec.Code, rec.Body)
	}
	var tpl Template
	_ = json.Unmarshal(rec.Body.Bytes(), &tpl)
	if !strings.HasPrefix(tpl.ID, "tpl_") || tpl.Status != "aktiv" || tpl.Author != "user:peter" || tpl.CreatedAt == "" {
		t.Fatalf("Vorlage: %+v", tpl)
	}

	rec = call(mux, "POST", "/api/export/run", `{"templateId":"`+tpl.ID+`","docType":"rechnung","format":"csv"}`)
	want := "\xEF\xBB\xBFNr;Angelegt;Brutto\r\nd1;18.12.2026;148,80\r\n"
	if rec.Body.String() != want {
		t.Errorf("Vorlagen-Export: %q", rec.Body)
	}
	if kb.calls != 3 {
		t.Errorf("ListDocuments %d-mal aufgerufen, erwartet 3", kb.calls)
	}

	// from/to filtern auf das Feld datum
	rec = call(mux, "POST", "/api/export/run", `{"docType":"rechnung","format":"csv","columns":[{"field":"_id"},{"field":"datum"}],"from":"2026-11-01","to":"2026-11-30"}`)
	if rec.Body.String() != "\xEF\xBB\xBFID;Rechnungsdatum\r\nd2;02.11.2026\r\n" {
		t.Errorf("Zeitraum: %q", rec.Body)
	}

	// überschreiben
	tpl.Status = "entwurf"
	b, _ := json.Marshal(tpl)
	if rec = call(mux, "POST", "/api/export/templates", string(b)); rec.Code != 200 {
		t.Fatalf("überschreiben: %d %s", rec.Code, rec.Body)
	}
	var list struct{ Templates []Template }
	rec = call(mux, "GET", "/api/export/templates?docType=rechnung&status=entwurf", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Templates) != 1 || list.Templates[0].CreatedAt != tpl.CreatedAt {
		t.Errorf("Liste: %s", rec.Body)
	}
	rec = call(mux, "GET", "/api/export/templates?status=aktiv", "")
	if strings.TrimSpace(rec.Body.String()) != `{"templates":[]}` {
		t.Errorf("leere Liste: %s", rec.Body)
	}

	if rec = call(mux, "POST", "/api/export/templates", `{"name":"x","docType":"rechnung","columns":[{"field":"a","format":"geld"}]}`); rec.Code != 400 {
		t.Errorf("ungültiges Format: %d", rec.Code)
	}
	if rec = call(mux, "DELETE", "/api/export/templates/"+tpl.ID, ""); rec.Code != 204 {
		t.Errorf("löschen: %d", rec.Code)
	}
	if rec = call(mux, "DELETE", "/api/export/templates/"+tpl.ID, ""); rec.Code != 404 {
		t.Errorf("zweites Löschen: %d", rec.Code)
	}

	var actions []string
	for _, e := range lg.entries {
		actions = append(actions, e.Action)
	}
	if got := strings.Join(actions, ","); got != "export.template_save,export.run,export.run,export.template_save,export.template_delete" {
		t.Errorf("Protokoll: %s", got)
	}
	if lg.entries[3].Before == nil || lg.entries[3].After == nil || lg.entries[4].Before == nil {
		t.Error("Before/After fehlen im Protokoll")
	}
}

func TestTemplateAuthorAlwaysServerSide(t *testing.T) {
	mux, _, lg := setup(t, sample...)
	rec := call(mux, "POST", "/api/export/templates", `{"name":"Fremder Urheber","docType":"rechnung","author":"agent:export-berater","columns":[{"field":"brutto","header":"Brutto","format":"betrag"}]}`)
	if rec.Code != 201 {
		t.Fatalf("Status %d: %s", rec.Code, rec.Body)
	}
	var tpl Template
	_ = json.Unmarshal(rec.Body.Bytes(), &tpl)
	if tpl.Author != core.UserActor {
		t.Fatalf("Author=%q, erwartet %q", tpl.Author, core.UserActor)
	}
	if len(lg.entries) != 1 || lg.entries[0].Actor != core.UserActor || !strings.Contains(string(lg.entries[0].After), `"author":"user:peter"`) {
		t.Fatalf("Protokoll: %+v", lg.entries)
	}
}

func TestPDFUndBericht(t *testing.T) {
	typ := "rechnung"
	details, _ := json.Marshal(map[string]any{
		"_abteilung":   "Buchhaltung",
		"_mitarbeiter": "Anna Klein (AK)",
		"_slug":        "2026-12-11_wienfluss",
		"_warnungen": []map[string]string{{
			"severity": "warnung", "title": "Kleine Rundung", "detail": "Differenz 0,01",
		}},
	})
	doc := core.KBDocument{
		ID: "d1", Type: &typ, Title: "Wienfluss Spedition OG", SourceName: "r.pdf", CreatedAt: "2026-12-11T09:00:00Z",
		Fields: &core.KBFields{Data: map[string]string{
			"lieferant": "Wienfluss Spedition OG", "datum": "2026-12-11",
			"brutto": "148.80", "netto": "124.00", "ust": "24.80", "waehrung": "EUR", "kategorie": "Transport",
		}, Details: details},
	}
	mux, kb, _ := setup(t, doc)
	rec := call(mux, "POST", "/api/export/run", `{"docType":"rechnung","format":"pdf"}`)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("pdf %d %s %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF-1.4")) || !bytes.Contains(rec.Body.Bytes(), []byte("Bildfassung")) {
		t.Fatal("Hinweis-PDF fehlt")
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), `belegmappe_`) || !strings.HasSuffix(rec.Header().Get("Content-Disposition"), `.pdf"`) {
		t.Fatalf("dateiname %s", rec.Header().Get("Content-Disposition"))
	}
	kb.jpeg = tinyJPEG(t)
	rec = call(mux, "POST", "/api/export/run", `{"docType":"rechnung","format":"pdf"}`)
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("/Count 1")) || !bytes.Contains(rec.Body.Bytes(), []byte("/DCTDecode")) {
		t.Fatalf("sammelpdf %d", rec.Code)
	}
	rec = call(mux, "POST", "/api/export/run", `{"docType":"rechnung","format":"bericht"}`)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("bericht %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "ausgabenbericht_") {
		t.Fatalf("dateiname %s", rec.Header().Get("Content-Disposition"))
	}
	body := rec.Body.String()
	for _, part := range []string{"Buchhaltung", "Anna Klein (AK)", "148,80", "24,80", "Drucken", "@media print", "Kleine Rundung", "Wienfluss Spedition OG"} {
		if !strings.Contains(body, part) {
			t.Fatalf("Bericht ohne %q", part)
		}
	}
}

func TestFromToFallbackAndTitleMapping(t *testing.T) {
	noDate := core.KBDocument{
		ID: "d_nodate", Title: "Ohne Datum", SourceName: "x.pdf", CreatedAt: "2026-12-18T09:30:00Z",
		Fields: &core.KBFields{Data: map[string]string{"lieferant": "Test AG", "datum": ""}},
	}
	badDate := core.KBDocument{
		ID: "d_baddate", Title: "Kaputtes Datum", SourceName: "y.pdf", CreatedAt: "2026-12-19T10:00:00Z",
		Fields: &core.KBFields{Data: map[string]string{"lieferant": "Alt AG", "datum": "kein Datum"}},
	}
	mux, _, _ := setup(t, noDate, badDate)

	// from/to fällt bei leerem/ungültigem datum auf CreatedAt zurück.
	rec := call(mux, "POST", "/api/export/run", `{"docType":"rechnung","format":"csv","columns":[{"field":"_id"},{"field":"titel"},{"field":"_titel"}],"from":"2026-12-18","to":"2026-12-18"}`)
	if rec.Code != 200 {
		t.Fatalf("Status %d: %s", rec.Code, rec.Body)
	}
	want := "\xEF\xBB\xBFID;Titel;Titel\r\nd_nodate;Ohne Datum;Ohne Datum\r\n"
	if got := rec.Body.String(); got != want {
		t.Fatalf("Export\n got: %q\nwant: %q", got, want)
	}
}
