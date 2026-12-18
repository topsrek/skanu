package kb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type testEnv struct {
	t     *testing.T
	store *Store
	srv   *httptest.Server
}

func newEnv(t *testing.T) *testEnv {
	return newScopedEnv(t, "")
}

func newScopedEnv(t *testing.T, scope string) *testEnv {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: store, TokenRead: "r", TokenWrite: "w", MCPScope: scope}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); store.Close() })
	return &testEnv{t: t, store: store, srv: ts}
}

// do schickt eine Anfrage und liefert Status und dekodierten Rumpf.
func (e *testEnv) do(method, path, token string, body any, headers ...string) (int, map[string]any) {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	default:
		raw, _ := json.Marshal(b)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

func (e *testEnv) must(want int, method, path, token string, body any, headers ...string) map[string]any {
	e.t.Helper()
	status, out := e.do(method, path, token, body, headers...)
	if status != want {
		e.t.Fatalf("%s %s: Status %d, erwartet %d: %v", method, path, status, want, out)
	}
	return out
}

func errCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func (e *testEnv) newDoc(typ, title string) string {
	e.t.Helper()
	out := e.must(201, "POST", "/v1/documents", "w", map[string]any{"type": typ, "title": title, "source_name": "a.jpg"},
		"X-Skanu-Actor", "workflow:rechnung@1")
	return out["id"].(string)
}

func TestSeedAndTypes(t *testing.T) {
	e := newEnv(t)
	out := e.must(200, "GET", "/v1/types", "r", nil)
	types := out["types"].([]any)
	if len(types) != 4 {
		t.Fatalf("erwartet 4 Typen, bekommen %d", len(types))
	}
	sc := e.must(200, "GET", "/v1/types/rechnung/schema", "r", nil)
	if len(sc["fields"].([]any)) != 36 || sc["version"].(float64) != 1 || sc["created_by"] != "system" {
		t.Fatalf("Schema rechnung falsch: %v", sc)
	}
	hints := map[string]string{}
	for _, raw := range sc["fields"].([]any) {
		f := raw.(map[string]any)
		if h, ok := f["hint"].(string); ok {
			hints[f["key"].(string)] = h
		}
	}
	if !strings.Contains(hints["lieferant"], "Seitenleiste") || !strings.Contains(hints["datum"], "Belegdatum") || !strings.Contains(hints["brutto"], "brutto") {
		t.Fatalf("Hinweise Rechnung: %v", hints)
	}
	so := e.must(200, "GET", "/v1/types/sonstiges/schema", "r", nil)
	var zusammenfassung string
	for _, raw := range so["fields"].([]any) {
		f := raw.(map[string]any)
		if f["key"] == "zusammenfassung" {
			zusammenfassung, _ = f["hint"].(string)
		}
	}
	if !strings.Contains(zusammenfassung, "ein bis zwei Sätzen") {
		t.Fatalf("Hinweis Zusammenfassung: %q", zusammenfassung)
	}
	v := e.must(200, "GET", "/v1/audit/verify", "r", nil)
	if v["ok"] != true || v["entries"].(float64) != 4 {
		t.Fatalf("verify nach Start: %v", v)
	}
}

func TestSeedExtendedFieldsAndIdempotent(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	assertSeedSchemas(t, s, 1)
	head, err := s.AuditHead()
	if err != nil {
		t.Fatal(err)
	}
	if head.Seq != 4 {
		t.Fatalf("Protokolleinträge nach erstem Start: %d", head.Seq)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	assertSeedSchemas(t, s, 1)
	head2, err := s.AuditHead()
	if err != nil {
		t.Fatal(err)
	}
	if head2.Seq != head.Seq || head2.Hash != head.Hash {
		t.Fatalf("zweiter Start hat geschrieben: vorher %d %s, nachher %d %s", head.Seq, head.Hash, head2.Seq, head2.Hash)
	}
	v, err := s.AuditVerify()
	if err != nil || !v.OK || v.Entries != 4 {
		t.Fatalf("verify nach zweitem Start: %v %v", err, v)
	}
}

func TestSeedUpgradesMissingFields(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	old := []SchemaField{
		sf("lieferant", "Lieferant", "text", true, "Aussteller/Firma im Briefkopf oder der Seitenleiste, nicht der Empfänger"),
		sf("rechnungsnummer", "Rechnungsnummer", "text", false, "Rechnungsnummer, nicht die Kunden- oder Bestellnummer"),
		sf("datum", "Datum", "datum", true, "Rechnungs- bzw. Belegdatum"),
		sf("netto", "Netto", "betrag", false, "Nettobetrag ohne Steuer"),
		sf("ust", "Umsatzsteuer", "betrag", false, "Umsatzsteuerbetrag"),
		sf("brutto", "Brutto", "betrag", true, "Endbetrag brutto inkl. Steuer"),
		sf("waehrung", "Währung", "text", false, "Währung des Endbetrags, zum Beispiel EUR"),
		sf("uid", "UID-Nummer", "text", false, "UID oder USt-IdNr. des Ausstellers"),
		sf("iban", "IBAN", "text", false, "IBAN des Ausstellers"),
	}
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`UPDATE schema_versions SET fields = ? WHERE type_id = ? AND version = 1`, string(raw), "rechnung"); err != nil {
		t.Fatal(err)
	}
	typ := "rechnung"
	doc, err := s.CreateDocument(context.Background(), SystemActor, &typ, "Alte Rechnung", "a.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.PutFields(context.Background(), SystemActor, doc.ID, FieldsWrite{
		Data:    map[string]string{"lieferant": "Alt GmbH", "brutto": "10.00"},
		OCRText: "Rechnung Alt",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := s.GetSchema("rechnung", 0)
	if err != nil {
		t.Fatal(err)
	}
	if sc.Version != 2 || sc.Reason != seedUpgradeReason || sc.CreatedBy != "system" {
		t.Fatalf("Schema nach Upgrade: Version %d, Grund %q, Urheber %q", sc.Version, sc.Reason, sc.CreatedBy)
	}
	wantOrder := []string{
		"lieferant", "rechnungsnummer", "datum", "netto", "ust", "brutto", "waehrung", "uid", "iban",
		"lieferant_adresse", "empfaenger", "empfaenger_adresse", "lieferadresse", "faellig_am", "zahlungsziel",
		"leistungszeitraum", "steuersatz", "rabatt", "versandkosten", "zahlungsart", "skonto",
		"verwendungszweck", "bic", "bank_name", "steuernummer", "firmenbuch_register", "bestellnummer",
		"kundennummer", "projekt_kostenstelle", "ansprechpartner", "telefon", "email", "website",
		"steuerhinweis", "kategorie", "positionen",
	}
	if len(sc.Fields) != len(wantOrder) {
		t.Fatalf("Feldzahl nach Upgrade: %d", len(sc.Fields))
	}
	for i, key := range wantOrder {
		f := sc.Fields[i]
		if f.Key != key {
			t.Fatalf("Feld %d: %q, erwartet %q", i, f.Key, key)
		}
		if f.Key == "lieferant" && (!f.Required || !strings.Contains(f.Hint, "Seitenleiste")) {
			t.Fatalf("bestehendes Feld verändert: %+v", f)
		}
		if f.Key == "positionen" && (f.Required || f.Hint != "Alle einzelnen Rechnungspositionen, je eine pro Zeile: Menge x Bezeichnung = Betrag") {
			t.Fatalf("positionen: %+v", f)
		}
	}
	var steps []MigrationStep
	if err := json.Unmarshal(sc.Migration, &steps); err != nil {
		t.Fatal(err)
	}
	if len(steps) != len(wantOrder)-len(old) {
		t.Fatalf("Migrationsschritte: %d", len(steps))
	}
	for i, st := range steps {
		if st.Op != "add" || st.Key != wantOrder[len(old)+i] {
			t.Fatalf("Schritt %d: %+v", i, st)
		}
	}
	prev, err := s.GetSchema("rechnung", 1)
	if err != nil || len(prev.Fields) != len(old) {
		t.Fatalf("Fassung 1 bleibt die alte: %v %+v", err, prev.Fields)
	}
	for _, id := range []string{"kassenbon", "brief", "sonstiges"} {
		other, err := s.GetSchema(id, 0)
		if err != nil || other.Version != 1 {
			t.Fatalf("%s sollte Fassung 1 bleiben: %v %+v", id, err, other.Version)
		}
	}
	got, err := s.GetDocument(doc.ID)
	if err != nil || got.Fields == nil {
		t.Fatal(err)
	}
	if got.Fields.Version != 2 || got.Fields.SchemaVersion != 2 || got.Fields.OCRText != "Rechnung Alt" ||
		got.Fields.Data["lieferant"] != "Alt GmbH" || got.Fields.Data["brutto"] != "10.00" {
		t.Fatalf("Felder nach Migration: %+v", got.Fields)
	}
	if _, ok := got.Fields.Data["positionen"]; ok {
		t.Fatalf("positionen wurde erfunden: %v", got.Fields.Data)
	}
	v, err := s.AuditVerify()
	if err != nil || !v.OK {
		t.Fatalf("verify nach Upgrade: %v %v", err, v)
	}
	head, err := s.AuditHead()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sc, err = s.GetSchema("rechnung", 0)
	if err != nil || sc.Version != 2 {
		t.Fatalf("dritter Start hebt noch einmal an: %v %+v", err, sc.Version)
	}
	head2, err := s.AuditHead()
	if err != nil || head2.Seq != head.Seq || head2.Hash != head.Hash {
		t.Fatalf("dritter Start hat geschrieben: %v vorher %+v nachher %+v", err, head, head2)
	}
}

func assertSeedSchemas(t *testing.T, s *Store, version int) {
	t.Helper()
	want := map[string]struct {
		keys     []string
		required map[string]bool
		hints    map[string]string
	}{
		"rechnung": {
			keys: []string{
				"lieferant", "lieferant_adresse", "empfaenger", "empfaenger_adresse", "lieferadresse", "rechnungsnummer",
				"datum", "faellig_am", "zahlungsziel", "leistungszeitraum", "netto", "ust", "steuersatz", "rabatt",
				"versandkosten", "brutto", "waehrung", "zahlungsart", "skonto", "verwendungszweck", "iban", "bic",
				"bank_name", "uid", "steuernummer", "firmenbuch_register", "bestellnummer", "kundennummer",
				"projekt_kostenstelle", "ansprechpartner", "telefon", "email", "website",
				"steuerhinweis", "kategorie", "positionen",
			},
			required: map[string]bool{"lieferant": true, "datum": true, "brutto": true},
			hints: map[string]string{
				"positionen": "Alle einzelnen Rechnungspositionen, je eine pro Zeile: Menge x Bezeichnung = Betrag",
				"kategorie":  "Material",
				"steuersatz": "19 % / 7 %",
			},
		},
		"kassenbon": {
			keys: []string{
				"haendler", "filiale_adresse", "datum", "uhrzeit", "netto", "ust", "steuersatz", "rabatt", "brutto",
				"waehrung", "zahlungsart", "kartentyp", "trinkgeld", "gegeben", "rueckgeld", "bon_nummer", "kasse_bediener",
				"rksv_tse_code", "uid", "kategorie", "positionen",
			},
			required: map[string]bool{"haendler": true, "datum": true, "brutto": true},
			hints: map[string]string{
				"positionen": "Alle einzelnen Artikel/Positionen auf dem Kassenbon, je eine pro Zeile: Menge x Artikel = Preis",
				"kategorie":  "Lebensmittel",
			},
		},
		"brief": {
			keys: []string{
				"absender", "absender_adresse", "empfaenger", "empfaenger_adresse", "datum", "betreff", "aktenzeichen",
				"kundennummer", "ansprechpartner", "kontakt", "frist", "dringlichkeit", "handlungsbedarf", "anlagen",
				"kategorie", "zusammenfassung",
			},
			hints: map[string]string{"kontakt": "Telefonnummer oder E-Mail"},
		},
		"sonstiges": {
			keys: []string{
				"titel", "dokumentart", "aussteller", "empfaenger", "datum", "gueltig_von", "gueltig_bis",
				"kuendigungsfrist", "referenznummer", "stunden_menge", "betrag", "waehrung", "unterschrieben_von",
				"kategorie", "zusammenfassung", "weitere_angaben",
			},
			hints: map[string]string{
				"dokumentart":     "Angebot",
				"weitere_angaben": "Alle weiteren wichtigen Kennzahlen, Nummern, Namen oder Bedingungen auf dem Dokument",
				"zusammenfassung": "ein bis zwei Sätzen",
			},
		},
	}
	for id, w := range want {
		sc, err := s.GetSchema(id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if sc.Version != version {
			t.Fatalf("%s: Fassung %d, erwartet %d", id, sc.Version, version)
		}
		if len(sc.Fields) != len(w.keys) {
			t.Fatalf("%s: %d Felder, erwartet %d", id, len(sc.Fields), len(w.keys))
		}
		for i, f := range sc.Fields {
			if f.Key != w.keys[i] {
				t.Fatalf("%s Feld %d: %q, erwartet %q", id, i, f.Key, w.keys[i])
			}
			if f.Required != w.required[f.Key] {
				t.Fatalf("%s.%s Pflicht = %v", id, f.Key, f.Required)
			}
			if f.Hint == "" {
				t.Fatalf("%s.%s ohne Hinweis", id, f.Key)
			}
			if part, ok := w.hints[f.Key]; ok && !strings.Contains(f.Hint, part) {
				t.Fatalf("%s.%s Hinweis %q enthält nicht %q", id, f.Key, f.Hint, part)
			}
		}
	}
}

func TestTokens(t *testing.T) {
	e := newEnv(t)
	if s, _ := e.do("GET", "/healthz", "", nil); s != 200 {
		t.Fatalf("healthz %d", s)
	}
	if s, out := e.do("GET", "/v1/types", "", nil); s != 401 || errCode(out) != "unauthorized" {
		t.Fatalf("ohne Token: %d %v", s, out)
	}
	if s, out := e.do("GET", "/v1/types", "falsch", nil); s != 401 || errCode(out) != "unauthorized" {
		t.Fatalf("falscher Token: %d %v", s, out)
	}
	if s, out := e.do("POST", "/v1/documents", "r", map[string]any{}); s != 403 || errCode(out) != "forbidden" {
		t.Fatalf("Lese-Token auf Schreibpfad: %d %v", s, out)
	}
	if s, _ := e.do("GET", "/v1/types", "w", nil); s != 200 {
		t.Fatalf("Schreib-Token darf lesen, bekam %d", s)
	}
	if s, out := e.do("GET", "/v1/gibtsnicht", "r", nil); s != 404 || errCode(out) != "not_found" {
		t.Fatalf("unbekannter Pfad: %d %v", s, out)
	}
}

func TestFieldVersions(t *testing.T) {
	e := newEnv(t)
	plain := e.must(201, "POST", "/v1/documents", "w", map[string]any{"type": nil, "source_name": "x.jpg"})
	if plain["type"] != nil || plain["fields"] != nil {
		t.Fatalf("Dokument ohne Typ: %v", plain)
	}
	pid := plain["id"].(string)
	if !strings.HasPrefix(pid, "doc_") || len(pid) != 20 {
		t.Fatalf("ID-Format: %s", pid)
	}
	if s, out := e.do("PUT", "/v1/documents/"+pid+"/fields", "w", map[string]any{"data": map[string]string{}}); s != 409 || errCode(out) != "no_type" {
		t.Fatalf("ohne Typ: %d %v", s, out)
	}
	if s, out := e.do("PATCH", "/v1/documents/"+pid, "w", map[string]any{"type": "gibtsnicht"}); s != 422 || errCode(out) != "unknown_type" {
		t.Fatalf("unbekannter Typ: %d %v", s, out)
	}
	e.must(200, "PATCH", "/v1/documents/"+pid, "w", map[string]any{"type": "rechnung", "title": "Rechnung Huber"})

	out := e.must(200, "PUT", "/v1/documents/"+pid+"/fields", "w", map[string]any{
		"data":     map[string]string{"lieferant": "Huber Bürobedarf GmbH", "brutto": "148.80"},
		"details":  map[string]any{"_unbekannt": map[string]string{"fax": "123"}, "brutto": map[string]any{"confidence": 0.93}},
		"ocr_text": "Rechnung Nr. 2026-0412",
	}, "X-Skanu-Actor", "workflow:rechnung@3", "X-Skanu-Reason", url.PathEscape("Erfassung über Workflow"), "X-Request-Id", "req-1")
	if out["version"].(float64) != 1 || out["schema_version"].(float64) != 1 {
		t.Fatalf("erste Feldfassung: %v", out)
	}
	if s, out := e.do("PUT", "/v1/documents/"+pid+"/fields", "w", map[string]any{"data": map[string]string{"fax": "1", "abc": "2"}}); s != 422 ||
		errCode(out) != "unknown_field" || !strings.Contains(out["error"].(map[string]any)["message"].(string), "abc, fax") {
		t.Fatalf("unbekanntes Feld: %d %v", s, out)
	}
	out = e.must(200, "PUT", "/v1/documents/"+pid+"/fields", "w", map[string]any{
		"schema_version": 1, "data": map[string]string{"lieferant": "Huber Bürobedarf GmbH", "brutto": "149.80"},
	}, "X-Skanu-Actor", "user:peter")
	if out["version"].(float64) != 2 {
		t.Fatalf("zweite Feldfassung: %v", out)
	}

	doc := e.must(200, "GET", "/v1/documents/"+pid, "r", nil)
	fields := doc["fields"].(map[string]any)
	if fields["version"].(float64) != 2 || fields["created_by"] != "user:peter" ||
		fields["data"].(map[string]any)["brutto"] != "149.80" || len(doc["field_versions"].([]any)) != 2 {
		t.Fatalf("Dokument nach zwei Fassungen: %v", doc)
	}
	old := e.must(200, "GET", "/v1/documents/"+pid+"/fields?version=1", "r", nil)
	if old["data"].(map[string]any)["brutto"] != "148.80" || old["type"] != "rechnung" || old["ocr_text"] != "Rechnung Nr. 2026-0412" ||
		old["created_by"] != "workflow:rechnung@3" {
		t.Fatalf("alte Fassung: %v", old)
	}

	audit := e.must(200, "GET", "/v1/audit?entity_id="+pid+"&action=fields.", "r", nil)
	entries := audit["entries"].([]any)
	if len(entries) != 2 {
		t.Fatalf("erwartet 2 Feld-Einträge, bekommen %d", len(entries))
	}
	newest, first := entries[0].(map[string]any), entries[1].(map[string]any)
	if newest["actor"] != "user:peter" || newest["actor_kind"] != "user" ||
		newest["before"].(map[string]any)["data"].(map[string]any)["brutto"] != "148.80" {
		t.Fatalf("neuester Eintrag: %v", newest)
	}
	if first["reason"] != "Erfassung über Workflow" || first["request_id"] != "req-1" || first["actor_kind"] != "workflow" || first["before"] != nil {
		t.Fatalf("erster Eintrag: %v", first)
	}

	list := e.must(200, "GET", "/v1/documents?type=rechnung", "r", nil)
	if list["total"].(float64) != 1 || len(list["documents"].([]any)) != 1 {
		t.Fatalf("Liste: %v", list)
	}
}

func TestSchemaChangeMigrates(t *testing.T) {
	e := newEnv(t)
	id := e.newDoc("brief", "Brief vom Amt")
	e.must(200, "PUT", "/v1/documents/"+id+"/fields", "w", map[string]any{
		"data": map[string]string{"absender": "Finanzamt", "betreff": "Bescheid", "frist": "2027-01-15"}})
	out := e.must(200, "POST", "/v1/types/brief/schema", "w", map[string]any{
		"fields": []map[string]any{
			{"key": "absender", "label": "Absender", "datatype": "text"},
			{"key": "thema", "label": "Thema", "datatype": "text"},
			{"key": "aktenzeichen", "label": "Aktenzeichen", "datatype": "text"},
		},
		"migration": []map[string]string{{"op": "rename", "from": "betreff", "to": "thema"}, {"op": "remove", "key": "frist"}, {"op": "add", "key": "aktenzeichen"}},
		"reason":    "Betreff heißt jetzt Thema",
	}, "X-Skanu-Actor", "agent:schema-kurator")
	if out["version"].(float64) != 2 {
		t.Fatalf("Schemafassung: %v", out)
	}
	doc := e.must(200, "GET", "/v1/documents/"+id, "r", nil)
	f := doc["fields"].(map[string]any)
	data := f["data"].(map[string]any)
	if f["version"].(float64) != 2 || f["schema_version"].(float64) != 2 || f["created_by"] != "agent:schema-kurator" ||
		data["thema"] != "Bescheid" || data["betreff"] != nil || data["frist"] != nil || data["absender"] != "Finanzamt" {
		t.Fatalf("Felder nach Migration: %v", f)
	}
	if hits := e.must(200, "GET", "/v1/search?q=bescheid", "r", nil)["hits"].([]any); len(hits) != 1 {
		t.Fatalf("Suche nach Migration: %v", hits)
	}
	mig := e.must(200, "GET", "/v1/audit?action=fields.migrate", "r", nil)["entries"].([]any)
	if len(mig) != 1 || mig[0].(map[string]any)["reason"] != "Betreff heißt jetzt Thema" {
		t.Fatalf("Migrationseintrag: %v", mig)
	}
	old := e.must(200, "GET", "/v1/types/brief/schema?version=1", "r", nil)
	if len(old["fields"].([]any)) != 16 {
		t.Fatalf("alte Schemafassung: %v", old)
	}
	types := e.must(200, "GET", "/v1/types", "r", nil)["types"].([]any)
	for _, raw := range types {
		ty := raw.(map[string]any)
		if ty["id"] == "brief" && (ty["current_schema"].(float64) != 2 || ty["count"].(float64) != 1) {
			t.Fatalf("Typ brief: %v", ty)
		}
	}
	e.must(201, "POST", "/v1/types", "w", map[string]any{"id": "vertrag", "label": "Vertrag",
		"fields": []map[string]any{{"key": "partner", "label": "Partner", "datatype": "text"}}, "reason": "neu"})
	if s, out := e.do("POST", "/v1/types", "w", map[string]any{"id": "vertrag", "label": "Vertrag"}); s != 409 || errCode(out) != "exists" {
		t.Fatalf("doppelter Typ: %d %v", s, out)
	}
	if v := e.must(200, "GET", "/v1/audit/verify", "r", nil); v["ok"] != true {
		t.Fatalf("verify: %v", v)
	}
}

func TestSearch(t *testing.T) {
	e := newEnv(t)
	a := e.newDoc("rechnung", "Rechnung Bürobedarf Huber")
	b := e.newDoc("kassenbon", "Kassenbon Supermarkt")
	e.must(200, "PUT", "/v1/documents/"+a+"/fields", "w", map[string]any{
		"data": map[string]string{"lieferant": "Huber GmbH", "rechnungsnummer": "2026-0412"}, "ocr_text": "Kopierpapier A4 weiß"})
	e.must(200, "PUT", "/v1/documents/"+b+"/fields", "w", map[string]any{
		"data": map[string]string{"haendler": "Billa"}, "ocr_text": "Milch Brot Papier"})

	hits := func(q string) []any {
		return e.must(200, "GET", "/v1/search?"+q, "r", nil)["hits"].([]any)
	}
	if h := hits("q=buro"); len(h) != 1 || h[0].(map[string]any)["id"] != a || h[0].(map[string]any)["type"] != "rechnung" ||
		!strings.Contains(h[0].(map[string]any)["snippet"].(string), "[") {
		t.Fatalf("Suche ohne Umlaut: %v", h)
	}
	if h := hits("q=0412"); len(h) != 1 {
		t.Fatalf("Suche im Feldwert: %v", h)
	}
	if h := hits("q=kopier"); len(h) != 1 {
		t.Fatalf("Präfixsuche im Text: %v", h)
	}
	if h := hits("q=papier+milch"); len(h) != 1 || h[0].(map[string]any)["id"] != b {
		t.Fatalf("UND-Suche: %v", h)
	}
	if h := hits("q=billa&type=rechnung"); len(h) != 0 {
		t.Fatalf("Typfilter: %v", h)
	}
	if h := hits("q="); len(h) != 0 {
		t.Fatalf("leere Suche: %v", h)
	}
	if h := hits("q=" + url.QueryEscape(`"huber" OR (x* AND`)); len(h) != 0 && len(h) != 1 {
		t.Fatalf("Sonderzeichen: %v", h)
	}
	e.must(200, "PATCH", "/v1/documents/"+b, "w", map[string]any{"title": "Einkauf Wochenmarkt"})
	if h := hits("q=wochenmarkt"); len(h) != 1 {
		t.Fatalf("Titeländerung im Index: %v", h)
	}
	if h := hits("q=supermarkt"); len(h) != 0 {
		t.Fatalf("alter Titel noch im Index: %v", h)
	}
}

func TestRenditions(t *testing.T) {
	e := newEnv(t)
	id := e.newDoc("rechnung", "Bild")
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 7, 5))); err != nil {
		t.Fatal(err)
	}
	r := e.must(201, "POST", "/v1/documents/"+id+"/renditions/original", "w", buf.Bytes(),
		"Content-Type", "image/png", "X-Skanu-Meta", url.PathEscape(`{"node":"entzerren"}`))
	sha := r["sha256"].(string)
	if r["version"].(float64) != 1 || r["width"].(float64) != 7 || r["height"].(float64) != 5 || r["mime"] != "image/png" ||
		r["url"] != "/v1/blobs/"+sha || r["meta"].(map[string]any)["node"] != "entzerren" || r["size"].(float64) != float64(buf.Len()) {
		t.Fatalf("Bildfassung: %v", r)
	}
	r2 := e.must(201, "POST", "/v1/documents/"+id+"/renditions/original", "w", buf.Bytes())
	if r2["version"].(float64) != 2 || r2["sha256"] != sha {
		t.Fatalf("zweite Bildfassung: %v", r2)
	}
	if s, out := e.do("POST", "/v1/documents/"+id+"/renditions/thumb", "w", buf.Bytes()); s != 400 || errCode(out) != "invalid_kind" {
		t.Fatalf("falsche Art: %d %v", s, out)
	}
	for _, path := range []string{"/v1/blobs/" + sha, "/v1/documents/" + id + "/renditions/original"} {
		req, _ := http.NewRequest("GET", e.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer r")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !bytes.Equal(got, buf.Bytes()) || res.Header.Get("Content-Type") != "image/png" ||
			!strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
			t.Fatalf("%s: %d %s", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}
	doc := e.must(200, "GET", "/v1/documents/"+id, "r", nil)
	if n := len(doc["renditions"].(map[string]any)["original"].([]any)); n != 2 {
		t.Fatalf("Bildfassungen im Dokument: %d", n)
	}
}

func TestAuditChain(t *testing.T) {
	e := newEnv(t)
	id := e.newDoc("rechnung", "Kette")
	e.must(200, "PUT", "/v1/documents/"+id+"/fields", "w", map[string]any{"data": map[string]string{"brutto": "10.00"}})
	e.must(200, "PUT", "/v1/documents/"+id+"/fields", "w", map[string]any{"data": map[string]string{"brutto": "12.00"}})

	v := e.must(200, "GET", "/v1/audit/verify", "r", nil)
	if v["ok"] != true || v["entries"].(float64) != 7 {
		t.Fatalf("verify vor Manipulation: %v", v)
	}
	head := e.must(200, "GET", "/v1/audit/head", "r", nil)
	if head["seq"].(float64) != 7 || head["hash"] != v["head"] {
		t.Fatalf("head: %v, verify: %v", head, v)
	}
	asc := e.must(200, "GET", "/v1/audit?order=asc&limit=2", "r", nil)["entries"].([]any)
	if len(asc) != 2 || asc[0].(map[string]any)["seq"].(float64) != 1 ||
		asc[0].(map[string]any)["prev_hash"] != zeroHash || asc[1].(map[string]any)["prev_hash"] != asc[0].(map[string]any)["hash"] {
		t.Fatalf("Verkettung: %v", asc)
	}
	desc := e.must(200, "GET", "/v1/audit?q=KETTE", "r", nil)["entries"].([]any)
	_ = desc
	if n := len(e.must(200, "GET", "/v1/audit?after_seq=5", "r", nil)["entries"].([]any)); n != 2 {
		t.Fatalf("after_seq: %d", n)
	}

	db := e.store.DB()
	if _, err := db.Exec(`UPDATE audit_log SET reason = 'gefälscht' WHERE seq = 6`); err == nil {
		t.Fatal("UPDATE auf audit_log hätte am Trigger scheitern müssen")
	}
	if _, err := db.Exec(`DELETE FROM audit_log WHERE seq = 6`); err == nil {
		t.Fatal("DELETE auf audit_log hätte am Trigger scheitern müssen")
	}
	if v := e.must(200, "GET", "/v1/audit/verify", "r", nil); v["ok"] != true {
		t.Fatalf("verify nach abgewiesener Änderung: %v", v)
	}

	// Mit Zugriff auf die Datei lassen sich die Trigger entfernen; die Kette deckt es auf.
	if _, err := db.Exec(`DROP TRIGGER audit_no_update`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE audit_log SET after = '{"version":1,"schema_version":1,"data":{"brutto":"99.00"}}' WHERE seq = 6`); err != nil {
		t.Fatal(err)
	}
	v = e.must(200, "GET", "/v1/audit/verify", "r", nil)
	if v["ok"] != false || v["first_bad_seq"].(float64) != 6 || v["entries"].(float64) != 7 {
		t.Fatalf("verify nach Manipulation: %v", v)
	}

	// Eine gelöschte Zeile fällt ebenfalls auf.
	e2 := newEnv(t)
	e2.newDoc("brief", "a")
	e2.newDoc("brief", "b")
	if _, err := e2.store.DB().Exec(`DROP TRIGGER audit_no_delete`); err != nil {
		t.Fatal(err)
	}
	if _, err := e2.store.DB().Exec(`DELETE FROM audit_log WHERE seq = 5`); err != nil {
		t.Fatal(err)
	}
	v = e2.must(200, "GET", "/v1/audit/verify", "r", nil)
	if v["ok"] != false || v["first_bad_seq"].(float64) != 5 {
		t.Fatalf("verify nach Löschung: %v", v)
	}
}

func TestRawTables(t *testing.T) {
	e := newEnv(t)
	tables := e.must(200, "GET", "/v1/raw/tables", "r", nil)["tables"].([]any)
	if len(tables) != len(RawTables) {
		t.Fatalf("Tabellen: %v", tables)
	}
	out := e.must(200, "GET", "/v1/raw/tables/doc_types?limit=2", "r", nil)
	if len(out["rows"].([]any)) != 2 || out["columns"].([]any)[0] != "id" {
		t.Fatalf("Rohansicht: %v", out)
	}
	if s, _ := e.do("GET", "/v1/raw/tables/sqlite_master", "r", nil); s != 404 {
		t.Fatalf("fremde Tabelle: %d", s)
	}
}

type tokenTransport struct {
	token  string
	header http.Header
}

func (t tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+t.token)
	for k, vs := range t.header {
		for _, v := range vs {
			r.Header.Add(k, v)
		}
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (e *testEnv) mcpSession(headers map[string]string) *mcp.ClientSession {
	e.t.Helper()
	h := make(http.Header)
	for k, v := range headers {
		h.Set(k, v)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   e.srv.URL + "/mcp",
		HTTPClient: &http.Client{Transport: tokenTransport{token: "r", header: h}},
	}, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { session.Close() })
	return session
}

func (e *testEnv) mcpCall(session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	e.t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		e.t.Fatalf("%s: %v", name, err)
	}
	return res
}

func toolText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if res == nil || len(res.Content) == 0 {
		t.Fatal("leeres Werkzeugergebnis")
	}
	c, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("Text erwartet, bekam %T", res.Content[0])
	}
	return c.Text
}

func (e *testEnv) seedRechnung() string {
	e.t.Helper()
	id := e.newDoc("rechnung", "Rechnung Huber")
	e.must(200, "PUT", "/v1/documents/"+id+"/fields", "w", map[string]any{
		"data": map[string]string{
			"lieferant": "Müller; GmbH",
			"brutto":    "148.80",
			"datum":     "2026-12-11",
		},
		"ocr_text": "Rechnungstext",
		"details": map[string]any{
			"_warnungen":  []string{"Summe prüfen"},
			"_sicherheit": map[string]any{"stufe": "niedrig"},
			"_dateihash":  "abc123",
		},
	})
	return id
}

func TestMCP(t *testing.T) {
	e := newEnv(t)
	id := e.newDoc("rechnung", "Rechnung Huber")
	e.must(200, "PUT", "/v1/documents/"+id+"/fields", "w", map[string]any{"data": map[string]string{"lieferant": "Huber"}})

	if s, _ := e.do("POST", "/mcp", "", map[string]any{}); s != 401 {
		t.Fatalf("MCP ohne Token: %d", s)
	}
	if s, _ := e.do("POST", "/mcp", "w", map[string]any{}); s != 403 {
		t.Fatalf("MCP mit Schreib-Token: %d", s)
	}

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   e.srv.URL + "/mcp",
		HTTPClient: &http.Client{Transport: tokenTransport{token: "r"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"search_documents", "get_document", "list_documents", "list_document_types", "get_schema", "get_audit_log", "get_document_image", "review_document_fields", "export_documents"} {
		if !names[want] {
			t.Fatalf("Werkzeug %s fehlt", want)
		}
	}
	if len(names) != 9 {
		t.Fatalf("erwartet genau neun Werkzeuge, bekommen %v", names)
	}

	call := func(name string, args map[string]any) string {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.IsError || len(res.Content) == 0 {
			t.Fatalf("%s: Fehlerergebnis %+v", name, res)
		}
		return res.Content[0].(*mcp.TextContent).Text
	}
	if out := call("search_documents", map[string]any{"query": "huber"}); !strings.Contains(out, id) {
		t.Fatalf("search_documents: %s", out)
	}
	if out := call("get_document", map[string]any{"id": id}); !strings.Contains(out, `"lieferant":"Huber"`) {
		t.Fatalf("get_document: %s", out)
	}
	if out := call("list_documents", map[string]any{"type": "rechnung"}); !strings.Contains(out, id) {
		t.Fatalf("list_documents: %s", out)
	}
	if out := call("list_document_types", map[string]any{}); !strings.Contains(out, "kassenbon") {
		t.Fatalf("list_document_types: %s", out)
	}
	if out := call("get_schema", map[string]any{"type": "brief"}); !strings.Contains(out, "betreff") {
		t.Fatalf("get_schema: %s", out)
	}
	if out := call("get_audit_log", map[string]any{"entity_id": id}); !strings.Contains(out, "fields.write") {
		t.Fatalf("get_audit_log: %s", out)
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_document", Arguments: map[string]any{"id": "doc_fehlt"}})
	if err != nil || !res.IsError {
		t.Fatalf("fehlendes Dokument sollte ein Werkzeugfehler sein: %v %+v", err, res)
	}
}

func TestBadPathsRejected(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{
		"/v1/documents/%2e%2e",
		"/v1/documents/%2E%2E/fields",
		"/v1/documents/doc_1%2f..",
		"/mcp/%2e%2e/v1/documents",
	} {
		req, _ := http.NewRequest("GET", e.srv.URL+p, nil)
		req.Header.Set("Authorization", "Bearer r")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: Status %d, erwartet 400", p, res.StatusCode)
		}
	}
}

func TestBlobSandboxAndNonRaster(t *testing.T) {
	e := newEnv(t)
	id := e.newDoc("rechnung", "XSS-Test")

	// Rasterbild (PNG) bekommt CSP sandbox und bleibt inline.
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	rPNG := e.must(201, "POST", "/v1/documents/"+id+"/renditions/original", "w", pngBuf.Bytes(), "Content-Type", "image/png")
	req, _ := http.NewRequest("GET", e.srv.URL+"/v1/blobs/"+rPNG["sha256"].(string), nil)
	req.Header.Set("Authorization", "Bearer r")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("Content-Type") != "image/png" || res.Header.Get("Content-Security-Policy") != "sandbox" || res.Header.Get("Content-Disposition") != "" {
		t.Fatalf("PNG-Header: ct=%q csp=%q cd=%q", res.Header.Get("Content-Type"), res.Header.Get("Content-Security-Policy"), res.Header.Get("Content-Disposition"))
	}

	// Nicht-Rasterbilder (SVG, HTML) werden als attachment + application/octet-stream + CSP sandbox ausgeliefert.
	for _, tc := range []struct {
		ct   string
		body string
	}{
		{"image/svg+xml", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`},
		{"text/html", `<html><body><script>alert(1)</script></body></html>`},
	} {
		r := e.must(201, "POST", "/v1/documents/"+id+"/renditions/original", "w", []byte(tc.body), "Content-Type", tc.ct)
		req, _ := http.NewRequest("GET", e.srv.URL+"/v1/blobs/"+r["sha256"].(string), nil)
		req.Header.Set("Authorization", "Bearer r")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.Header.Get("Content-Type") != "application/octet-stream" ||
			res.Header.Get("Content-Disposition") != "attachment" ||
			res.Header.Get("Content-Security-Policy") != "sandbox" {
			t.Fatalf("%s: ct=%q cd=%q csp=%q", tc.ct, res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"), res.Header.Get("Content-Security-Policy"))
		}
	}

	// Leerer Body wird mit 400 abgewiesen.
	if s, _ := e.do("POST", "/v1/documents/"+id+"/renditions/original", "w", []byte{}); s != 400 {
		t.Fatalf("leerer Upload: Status %d, erwartet 400", s)
	}
}

func TestMCPScopeCeiling(t *testing.T) {
	s := &Server{}
	t.Setenv("KB_MCP_SCOPE", "")
	t.Setenv("KB_MCP_ALLOW_WRITE", "")
	req, _ := http.NewRequest(http.MethodPost, "/mcp", nil)
	if got := s.mcpScopeFor(req); got != "review" {
		t.Fatalf("Vorgabe: %s", got)
	}
	req.Header.Set("X-Skanu-MCP-Scope", "read")
	if got := s.mcpScopeFor(req); got != "read" {
		t.Fatalf("Kopfzeile senkt: %s", got)
	}
	req.Header.Set("X-Skanu-MCP-Scope", "write")
	if got := s.mcpScopeFor(req); got != "review" {
		t.Fatalf("Kopfzeile hebt nicht an: %s", got)
	}
	req.Header.Set("X-Skanu-MCP-Scope", "admin")
	if got := s.mcpScopeFor(req); got != "review" {
		t.Fatalf("ungültige Kopfzeile: %s", got)
	}

	t.Setenv("KB_MCP_SCOPE", "read")
	req.Header.Del("X-Skanu-MCP-Scope")
	if got := s.mcpScopeFor(req); got != "read" {
		t.Fatalf("Umgebung read: %s", got)
	}
	t.Setenv("KB_MCP_ALLOW_WRITE", "true")
	if got := s.mcpScopeFor(req); got != "write" {
		t.Fatalf("ALLOW_WRITE: %s", got)
	}
	t.Setenv("KB_MCP_ALLOW_WRITE", "1")
	req.Header.Set("X-Skanu-MCP-Scope", "review")
	if got := s.mcpScopeFor(req); got != "review" {
		t.Fatalf("Kopfzeile unter write: %s", got)
	}

	s.MCPScope = "read"
	req.Header.Set("X-Skanu-MCP-Scope", "write")
	if got := s.mcpScopeFor(req); got != "read" {
		t.Fatalf("Server.MCPScope bleibt read: %s", got)
	}
	s.MCPScope = "write"
	if got := s.mcpScopeFor(req); got != "write" {
		t.Fatalf("Server.MCPScope write: %s", got)
	}
	req.Header.Set("X-Skanu-MCP-Scope", "READ")
	if got := s.mcpScopeFor(req); got != "read" {
		t.Fatalf("Kopfzeile groß: %s", got)
	}
}

func TestMCPDocumentImage(t *testing.T) {
	e := newEnv(t)
	id := e.newDoc("rechnung", "Scan")
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	e.must(201, "POST", "/v1/documents/"+id+"/renditions/original", "w", buf.Bytes(), "Content-Type", "image/png")
	session := e.mcpSession(nil)

	res := e.mcpCall(session, "get_document_image", map[string]any{"id": id})
	if res.IsError || len(res.Content) != 2 {
		t.Fatalf("Bild: %+v", res)
	}
	text := toolText(t, res)
	if !strings.Contains(text, id) || !strings.Contains(text, `"kind":"original"`) || !strings.Contains(text, `"mime":"image/png"`) {
		t.Fatalf("Bild-Kurzdaten: %s", text)
	}
	img, ok := res.Content[1].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/png" || !bytes.Equal(img.Data, buf.Bytes()) {
		t.Fatalf("ImageContent: ok=%v mime=%v len=%d", ok, img, len(res.Content))
	}

	missing := e.mcpCall(session, "get_document_image", map[string]any{"id": id, "kind": "cleaned"})
	if !missing.IsError || !strings.Contains(toolText(t, missing), "nicht gefunden") {
		t.Fatalf("fehlende Fassung: %+v", missing)
	}
}

func fieldVersion(t *testing.T, doc map[string]any) float64 {
	t.Helper()
	fields, ok := doc["fields"].(map[string]any)
	if !ok {
		t.Fatalf("keine Felder: %v", doc)
	}
	v, _ := fields["version"].(float64)
	return v
}

func TestMCPReview(t *testing.T) {
	const readDenied = "Keine Schreib- oder Prüfrechte (MCP-Scope ist read)."
	const applyDenied = "Direktes Überschreiben erfordert MCP-Scope write; im Modus review nur apply=false möglich."

	e := newScopedEnv(t, "read")
	id := e.seedRechnung()
	res := e.mcpCall(e.mcpSession(nil), "review_document_fields", map[string]any{
		"id": id, "verdict": "ok", "comment": "Sieht gut aus.",
	})
	if !res.IsError || toolText(t, res) != readDenied {
		t.Fatalf("read: %+v %s", res.IsError, toolText(t, res))
	}
	if v := fieldVersion(t, e.must(200, "GET", "/v1/documents/"+id, "r", nil)); v != 1 {
		t.Fatalf("read hat eine Fassung geschrieben: %v", v)
	}

	e = newScopedEnv(t, "review")
	id = e.seedRechnung()
	res = e.mcpCall(e.mcpSession(nil), "review_document_fields", map[string]any{
		"id": id, "verdict": "korrektur_noetig", "comment": "Lieferant unvollständig",
		"model":            "claude-opus-5-5",
		"suggested_fields": map[string]string{"brutto": "99.50"},
		"apply":            false,
	})
	if res.IsError {
		t.Fatalf("review: %s", toolText(t, res))
	}
	doc := e.must(200, "GET", "/v1/documents/"+id, "r", nil)
	if fieldVersion(t, doc) != 2 {
		t.Fatalf("Prüffassung: %v", doc["fields"])
	}
	fields := doc["fields"].(map[string]any)
	data := fields["data"].(map[string]any)
	if data["brutto"] != "148.80" || data["datum"] != "2026-12-11" || data["lieferant"] != "Müller; GmbH" {
		t.Fatalf("Felder verändert: %v", data)
	}
	if fields["ocr_text"] != "Rechnungstext" {
		t.Fatalf("erkannter Text: %v", fields["ocr_text"])
	}
	details := fields["details"].(map[string]any)
	pr, _ := details["_pruefung"].(map[string]any)
	if pr["verdict"] != "korrektur_noetig" || pr["comment"] != "Lieferant unvollständig" ||
		pr["model"] != "claude-opus-5-5" || pr["applied"] != false {
		t.Fatalf("Prüfung: %v", pr)
	}
	if details["_dateihash"] != "abc123" {
		t.Fatalf("Dateihash verloren: %v", details)
	}
	if sicherheit, _ := details["_sicherheit"].(map[string]any); sicherheit["stufe"] != "niedrig" {
		t.Fatalf("Sicherheit verloren: %v", details["_sicherheit"])
	}
	if warn, _ := details["_warnungen"].([]any); len(warn) != 2 || warn[0] != "Summe prüfen" {
		t.Fatalf("Warnungen unerwartet: %v", details["_warnungen"])
	} else if mw, _ := warn[1].(map[string]any); mw["code"] != "mcp_pruefung" || mw["severity"] != "warnung" {
		t.Fatalf("MCP-Warnung fehlt: %v", warn[1])
	}
	suggested, _ := pr["suggested_fields"].(map[string]any)
	if suggested["brutto"] != "99.50" {
		t.Fatalf("Vorschlag: %v", pr["suggested_fields"])
	}

	res = e.mcpCall(e.mcpSession(nil), "review_document_fields", map[string]any{
		"id": id, "verdict": "ok", "comment": "doch übernehmen", "apply": true,
		"suggested_fields": map[string]string{"brutto": "1.00"},
	})
	if !res.IsError || toolText(t, res) != applyDenied {
		t.Fatalf("apply in review: %+v %s", res.IsError, toolText(t, res))
	}
	if v := fieldVersion(t, e.must(200, "GET", "/v1/documents/"+id, "r", nil)); v != 2 {
		t.Fatalf("abgelehntes apply hat geschrieben: %v", v)
	}

	// Die Kopfzeile darf write nicht über die Obergrenze review heben.
	res = e.mcpCall(e.mcpSession(map[string]string{"X-Skanu-MCP-Scope": "write"}), "review_document_fields", map[string]any{
		"id": id, "verdict": "ok", "comment": "Kopfzeile", "apply": true,
		"suggested_fields": map[string]string{"brutto": "1.00"},
	})
	if !res.IsError || toolText(t, res) != applyDenied {
		t.Fatalf("angehobene Kopfzeile: %s", toolText(t, res))
	}

	e = newScopedEnv(t, "write")
	id = e.seedRechnung()
	res = e.mcpCall(e.mcpSession(map[string]string{"X-Skanu-Actor": "agent:vision"}), "review_document_fields", map[string]any{
		"id": id, "verdict": "korrektur_noetig", "comment": "Betrag korrigiert",
		"model":            "grok-4.7",
		"suggested_fields": map[string]string{"brutto": "99.50"},
		"apply":            true,
	})
	if res.IsError {
		t.Fatalf("write: %s", toolText(t, res))
	}
	doc = e.must(200, "GET", "/v1/documents/"+id, "r", nil)
	fields = doc["fields"].(map[string]any)
	data = fields["data"].(map[string]any)
	if data["brutto"] != "99.50" || data["datum"] != "2026-12-11" || fields["version"].(float64) != 2 {
		t.Fatalf("übernommene Felder: %v", fields)
	}
	pr = fields["details"].(map[string]any)["_pruefung"].(map[string]any)
	if pr["applied"] != true || pr["model"] != "grok-4.7" {
		t.Fatalf("übernommene Prüfung: %v", pr)
	}
	old := e.must(200, "GET", "/v1/documents/"+id+"/fields?version=1", "r", nil)
	if old["data"].(map[string]any)["brutto"] != "148.80" {
		t.Fatalf("alte Fassung: %v", old["data"])
	}
	entries := e.must(200, "GET", "/v1/audit?entity_id="+id, "r", nil)["entries"].([]any)
	newest := entries[0].(map[string]any)
	if newest["actor"] != "agent:mcp-pruefer:grok-4.7" || newest["actor_kind"] != "agent" ||
		newest["reason"] != "Betrag korrigiert" || newest["request_id"] != "agent:vision" ||
		!strings.Contains(newest["actor"].(string), "grok-4.7") {
		t.Fatalf("Protokoll: %v", newest)
	}
	after := newest["after"].(map[string]any)
	if after["data"].(map[string]any)["brutto"] != "99.50" {
		t.Fatalf("Protokoll nachher: %v", after)
	}

	// write-Obergrenze, Kopfzeile senkt auf read.
	res = e.mcpCall(e.mcpSession(map[string]string{"X-Skanu-MCP-Scope": "read"}), "review_document_fields", map[string]any{
		"id": id, "verdict": "ok", "comment": "nur lesen",
	})
	if !res.IsError || toolText(t, res) != readDenied {
		t.Fatalf("gesenkte Kopfzeile: %s", toolText(t, res))
	}
}

func TestMCPExport(t *testing.T) {
	e := newScopedEnv(t, "read")
	id := e.seedRechnung()
	e.must(200, "PUT", "/v1/documents/"+id+"/fields", "w", map[string]any{
		"data": map[string]string{"lieferant": "Müller; GmbH", "brutto": "148.80", "datum": "2026-12-11"},
		"details": map[string]any{
			"_warnungen": []string{"Summe prüfen"},
			"_pruefung":  map[string]any{"verdict": "ok", "comment": "stimmig"},
			"_dateihash": "abc123",
		},
	})
	session := e.mcpSession(nil)

	raw := toolText(t, e.mcpCall(session, "export_documents", map[string]any{"type": "rechnung", "format": "json"}))
	var rows []map[string]any
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		t.Fatalf("JSON: %v %s", err, raw)
	}
	if len(rows) != 1 || rows[0]["id"] != id || rows[0]["type"] != "rechnung" || rows[0]["title"] != "Rechnung Huber" {
		t.Fatalf("Exportzeile: %v", rows)
	}
	fields := rows[0]["fields"].(map[string]any)
	if fields["brutto"] != "148.80" || fields["datum"] != "2026-12-11" {
		t.Fatalf("JSON bleibt maschinenlesbar: %v", fields)
	}
	warn, _ := rows[0]["warnings"].([]any)
	review, _ := rows[0]["review"].(map[string]any)
	if len(warn) != 1 || warn[0] != "Summe prüfen" || review["verdict"] != "ok" {
		t.Fatalf("warnings/review: %v", rows[0])
	}

	csvText := toolText(t, e.mcpCall(session, "export_documents", map[string]any{"type": "rechnung", "format": "csv"}))
	if !strings.HasPrefix(csvText, "\uFEFF") {
		t.Fatal("CSV ohne UTF-8-BOM")
	}
	if !strings.Contains(csvText, ";") || !strings.Contains(csvText, ";148,80;") || !strings.Contains(csvText, ";11.12.2026;") {
		t.Fatalf("CSV: %s", csvText)
	}
	if !strings.Contains(csvText, `"Müller; GmbH"`) {
		t.Fatalf("Semikolon im Feld nicht geschützt: %s", csvText)
	}
	if strings.Contains(csvText, "148.80") {
		t.Fatalf("Betrag noch mit Punkt: %s", csvText)
	}
}

func TestBulkImport(t *testing.T) {
	e := newEnv(t)
	empty := e.must(201, "POST", "/v1/documents/bulk", "w", map[string]any{"documents": []any{}},
		"X-Skanu-Actor", "workflow:demo", "X-Skanu-Reason", "leer")
	if empty["created"].(float64) != 0 || len(empty["doc_ids"].([]any)) != 0 {
		t.Fatalf("leerer Import: %v", empty)
	}
	if s, out := e.do("POST", "/v1/documents/bulk", "r", map[string]any{"documents": []any{}}); s != 403 || errCode(out) != "forbidden" {
		t.Fatalf("Lese-Schlüssel: %d %v", s, out)
	}

	docs := make([]map[string]any, 50)
	for i := 0; i < 50; i++ {
		item := map[string]any{
			"type":        "rechnung",
			"title":       fmt.Sprintf("Demo %02d", i),
			"source_name": "demo.pdf",
			"created_at":  fmt.Sprintf("2024-06-01T12:00:%02dZ", i),
			"data":        map[string]string{"lieferant": "Nordlicht GmbH", "brutto": "12,40"},
			"ocr_text":    "Rechnungskopien im Ordner",
		}
		if i%3 == 1 {
			item["type"] = "kassenbon"
			item["data"] = map[string]string{"haendler": "Markthalle", "brutto": "3,50"}
			item["ocr_text"] = "Bon aus der Markthalle"
		}
		docs[i] = item
	}
	docs[1]["data"] = map[string]string{"haendler": "Quarzlampe7741", "brutto": "3,50"}
	docs[3]["ocr_text"] = "Nebelkammer8832 steht im Text"
	docs[7]["type"] = "gibt-es-nicht"
	docs[7]["data"] = map[string]string{"zusammenfassung": "Ersatztyp Sonstiges"}
	docs[7]["details"] = map[string]any{"herkunft": "demo"}
	docs[8]["created_at"] = ""

	out := e.must(201, "POST", "/v1/documents/bulk", "w", map[string]any{"documents": docs},
		"X-Skanu-Actor", "workflow:demo", "X-Skanu-Reason", "Demodaten", "X-Skanu-Actor-Kind", "workflow")
	if out["created"].(float64) != 50 || len(out["doc_ids"].([]any)) != 50 {
		t.Fatalf("Import: %v", out)
	}
	ids := out["doc_ids"].([]any)
	fallback := e.must(200, "GET", "/v1/documents/"+ids[7].(string), "r", nil)
	if fallback["type"] != "sonstiges" || fallback["fields"].(map[string]any)["data"].(map[string]any)["zusammenfassung"] != "Ersatztyp Sonstiges" {
		t.Fatalf("Ersatztyp: %v", fallback)
	}
	if fallback["fields"].(map[string]any)["details"].(map[string]any)["herkunft"] != "demo" {
		t.Fatalf("details: %v", fallback["fields"])
	}
	if fallback["fields"].(map[string]any)["schema_version"].(float64) < 1 {
		t.Fatalf("Schemafassung: %v", fallback["fields"])
	}

	listed, total, err := e.store.ListDocuments("", 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 50 || len(listed) != 50 {
		t.Fatalf("Liste: %d von %d", len(listed), total)
	}
	fieldHits, err := e.store.Search("Quarzlampe7741", "", 10)
	if err != nil || len(fieldHits) != 1 || fieldHits[0].ID != ids[1].(string) {
		t.Fatalf("Feldsuche: %v %v", err, fieldHits)
	}
	ocrHits, err := e.store.Search("Nebelkammer8832", "", 10)
	if err != nil || len(ocrHits) != 1 || ocrHits[0].ID != ids[3].(string) {
		t.Fatalf("OCR-Suche: %v %v", err, ocrHits)
	}
	v, err := e.store.AuditVerify()
	if err != nil || !v.OK || v.Entries != 5 {
		t.Fatalf("verify: %v %v", err, v)
	}
	audit, err := e.store.AuditList(AuditFilter{Action: "document.bulk_import", Limit: 10})
	if err != nil || len(audit) != 1 || audit[0].Actor != "workflow:demo" || audit[0].EntityID != "bulk" {
		t.Fatalf("Protokolleintrag: %v %v", err, audit)
	}
	var after map[string]any
	if err := json.Unmarshal(audit[0].After, &after); err != nil || after["count"].(float64) != 50 {
		t.Fatalf("Protokoll nachher: %v %v", err, after)
	}
	byType := after["by_type"].(map[string]any)
	if byType["sonstiges"].(float64) != 1 || byType["kassenbon"].(float64) != 16 || byType["rechnung"].(float64) != 33 {
		t.Fatalf("Verteilung: %v", byType)
	}

	if s, out := e.do("POST", "/v1/documents/bulk", "w", map[string]any{
		"documents": []any{map[string]any{"type": "rechnung", "title": "kaputt", "created_at": "gestern"}},
	}); s != 422 || errCode(out) != "invalid_input" {
		t.Fatalf("ungültiges Datum: %d %v", s, out)
	}
	tooMany := make([]BulkDocItem, 5001)
	_, err = e.store.BulkImportDocuments(context.Background(), SystemActor, tooMany)
	var ke *Error
	if !errors.As(err, &ke) || ke.Status != http.StatusUnprocessableEntity || ke.Code != "invalid_input" {
		t.Fatalf("Obergrenze: %v", err)
	}
	again, total, err := e.store.ListDocuments("", 1, 0)
	if err != nil || total != 50 || len(again) != 1 {
		t.Fatalf("nach abgelehntem Import: %d %v", total, err)
	}
}

func TestBulkImportSpeed(t *testing.T) {
	e := newEnv(t)
	items := make([]BulkDocItem, 3000)
	for i := range items {
		items[i] = BulkDocItem{
			TypeID:     "rechnung",
			Title:      "Tempo",
			SourceName: "demo.pdf",
			CreatedAt:  fmt.Sprintf("2024-03-%02dT08:15:00Z", (i%27)+1),
			Data:       map[string]string{"lieferant": "Speed GmbH", "brutto": "1,00", "rechnungsnummer": fmt.Sprintf("R-%d", i)},
			OCRText:    "Schnelltest Beleg Nummer " + fmt.Sprint(i),
		}
	}
	start := time.Now()
	res, err := e.store.BulkImportDocuments(context.Background(), Actor{Name: "workflow:demo", Kind: "workflow", Reason: "Tempo"}, items)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 3000 || len(res.DocIDs) != 3000 {
		t.Fatalf("angelegt %d", res.Created)
	}
	t.Logf("3.000 Dokumente in %s", elapsed)
	if elapsed > time.Second {
		t.Fatalf("zu langsam: %s", elapsed)
	}
	v, err := e.store.AuditVerify()
	if err != nil || !v.OK || v.Entries != 5 {
		t.Fatalf("verify: %v %v", err, v)
	}
	hits, err := e.store.Search("Schnelltest", "rechnung", 5)
	if err != nil || len(hits) == 0 {
		t.Fatalf("Suche: %v %v", err, hits)
	}
}
