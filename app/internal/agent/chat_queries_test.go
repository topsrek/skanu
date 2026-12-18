package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"skanu/app/internal/core"
)

// KMU-Fragen an kb_auswerten: Quartal, Vorsteuer, Lieferanten, Warnungen,
// Positionen, Monate. Die Summen sind centgenau und hängen an doc_id.

func TestPromptChatNenntDatumUndStichwort(t *testing.T) {
	for _, teil := range []string{
		"heute",
		"JJJJ-MM-TT",
		"kb_auswerten",
		"Mittagessen|Lunch|Restaurant|Gastronomie",
		"betrag_feld",
		"nur_mit_warnungen",
		"feld_fehlt",
		"[[doc:ID#feld]]",
	} {
		if !strings.Contains(promptChat, teil) {
			t.Errorf("promptChat enthält %q nicht", teil)
		}
	}
	if strings.Contains(promptAnalyst, "Mittagessen") || strings.Contains(promptAnalyst, "stichwort") {
		t.Fatal("promptAnalyst wurde mitgeschärft")
	}
	if !strings.Contains(promptAnalyst, "ohne API-Kosten") || !strings.Contains(promptAnalyst, "betrag_pruefen") {
		t.Fatal("promptAnalyst nennt die deterministischen Prüf-Bausteine nicht")
	}
	def := (&Service{}).toolKBAuswerten().Def
	if !json.Valid(def.Parameters) {
		t.Fatal("Schema von kb_auswerten ist kein JSON")
	}
	var sc struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(def.Parameters, &sc); err != nil {
		t.Fatal(err)
	}
	if strings.Join(sc.Required, ",") != "aggregat" {
		t.Fatalf("Pflichtfelder: %v", sc.Required)
	}
}

func TestChatCentgenauUndAltvertrag(t *testing.T) {
	docs := []core.KBDocument{
		kmuDoc("a", "rechnung", "A", map[string]string{"brutto": "10.10", "datum": "2026-12-01", "waehrung": "EUR", "lieferant": "A"}),
		kmuDoc("b", "rechnung", "B", map[string]string{"brutto": "0.20", "datum": "2026-12-02", "waehrung": "EUR", "lieferant": "B"}),
	}
	got, rc := kmuRun(t, docs, map[string]any{"typ": "rechnung", "aggregat": "summe", "feld": "brutto"})
	if got["wert"] != "10.30" || got["anzeige"] != "10,30" || got["feld"] != "brutto" {
		t.Fatalf("Summe: %v", got)
	}
	if ids := docIDs(got); strings.Join(ids, ",") != "a,b" {
		t.Fatalf("doc_ids: %v", ids)
	}
	if rc.seen["a"] == nil || rc.seen["a"].Fields["brutto"] != "10.10" {
		t.Fatal("Beleg a wurde nicht für die Quellenangabe gemerkt")
	}
	if got["heute"] != heuteISO() {
		t.Fatalf("heute = %v", got["heute"])
	}
}

func TestChatQuartalMittagessen(t *testing.T) {
	stichwort := "Mittagessen|Lunch|Restaurant|Gastronomie|Bistro|Kantine|Gasthaus|Gasthof|Café|Cafe|Bäckerei|Baeckerei|Menu|Menü"
	got, _ := kmuRun(t, kmuBelege(), map[string]any{
		"aggregat": "summe", "betrag_feld": "brutto",
		"von": "2026-10-01", "bis": "2026-12-31", "stichwort": stichwort,
	})
	if got["wert"] != "76.90" {
		t.Fatalf("Mittagessen-Quartal: wert %v, anzahl %v, ids %v", got["wert"], got["anzahl_dokumente"], docIDs(got))
	}
	if !sameIDs(docIDs(got), "k1", "k2", "k5") {
		t.Fatalf("Belege: %v", docIDs(got))
	}
	eng, _ := kmuRun(t, kmuBelege(), map[string]any{
		"aggregat": "summe", "betrag_feld": "brutto",
		"von": "2026-10-01", "bis": "2026-12-31", "stichwort": stichwort, "mitarbeiter": "Müller",
	})
	if eng["wert"] != "48.50" || !sameIDs(docIDs(eng), "k1") {
		t.Fatalf("nur Müller: %v %v", eng["wert"], docIDs(eng))
	}
}

func TestChatVorsteuerNachWaehrung(t *testing.T) {
	got, _ := kmuRun(t, kmuBelege(), map[string]any{
		"aggregat": "summe", "betrag_feld": "ust",
		"von": "2026-10-01", "bis": "2026-12-31", "gruppieren_nach": "waehrung",
	})
	if g := gruppe(t, got, "EUR"); g["wert"] != "670.38" {
		t.Fatalf("EUR-Vorsteuer: %v", g)
	}
	if g := gruppe(t, got, "CHF"); g["wert"] != "6.93" {
		t.Fatalf("CHF-Vorsteuer: %v", g)
	}
	if _, ok := got["wert"]; ok {
		t.Fatal("Währungen wurden zu einem Betrag vermischt")
	}
}

func TestChatWaehrungenNichtVermischt(t *testing.T) {
	got, _ := kmuRun(t, kmuBelege(), map[string]any{"aggregat": "summe", "betrag_feld": "brutto"})
	if got["anzahl_dokumente"] != float64(12) {
		t.Fatalf("Briefe dürfen nicht in die Bruttosumme: %v", got["anzahl_dokumente"])
	}
	if g := gruppe(t, got, "EUR"); g["wert"] != "4277.70" {
		t.Fatalf("EUR: %v", g)
	}
	if g := gruppe(t, got, "CHF"); g["wert"] != "90.00" {
		t.Fatalf("CHF: %v", g)
	}
}

func TestChatTopLieferanten(t *testing.T) {
	got, _ := kmuRun(t, kmuBelege(), map[string]any{
		"aggregat": "summe", "betrag_feld": "brutto", "gruppieren_nach": "lieferant",
	})
	gs := gruppen(t, got)
	want := []struct{ name, wert, waehrung string }{
		{"Stahlhandel Nord", "2500.00", "EUR"},
		{"Beratung Süd", "640.00", "EUR"},
		{"Klein GmbH", "520.00", "EUR"},
		{"Huber Bürobedarf GmbH", "428.80", "EUR"},
		{"Tankstelle Süd", "100.00", "EUR"},
	}
	if len(gs) < len(want) {
		t.Fatalf("zu wenige Gruppen: %d", len(gs))
	}
	for i, w := range want {
		if gs[i]["gruppe"] != w.name || gs[i]["wert"] != w.wert || gs[i]["waehrung"] != w.waehrung {
			t.Fatalf("Platz %d: %v", i+1, gs[i])
		}
	}
	ids, _ := gs[0]["doc_ids"].([]any)
	if len(ids) != 1 || ids[0] != "r3" {
		t.Fatalf("Stahlhandel-Beleg: %v", ids)
	}
	alp := gruppe(t, got, "Alpina AG")
	if alp["wert"] != "90.00" || alp["waehrung"] != "CHF" {
		t.Fatalf("Alpina: %v", alp)
	}
	linde := gruppe(t, got, "Gasthaus zur Linde")
	if linde["wert"] != "48.50" {
		t.Fatalf("Händler fehlt in der Lieferantenliste: %v", linde)
	}
}

func TestChatWarnungen(t *testing.T) {
	got, _ := kmuRun(t, kmuBelege(), map[string]any{"aggregat": "anzahl", "nur_mit_warnungen": true})
	if got["wert"] != "2" || !sameIDs(docIDs(got), "r3", "r7") {
		t.Fatalf("Warnungen: %v %v", got["wert"], docIDs(got))
	}
	var preis, dup bool
	for _, item := range got["dokumente"].([]any) {
		m := item.(map[string]any)
		for _, h := range m["hinweise"].([]any) {
			s := h.(string)
			if strings.Contains(s, "Preiserhöhung") {
				preis = true
			}
			if strings.Contains(s, "Duplikat") {
				dup = true
			}
		}
	}
	if !preis || !dup {
		t.Fatal("Hinweistexte fehlen")
	}
}

func TestChatKategorieUndMonat(t *testing.T) {
	kat, _ := kmuRun(t, kmuBelege(), map[string]any{
		"aggregat": "summe", "betrag_feld": "brutto", "gruppieren_nach": "kategorie", "filter": []any{
			map[string]any{"feld": "waehrung", "op": "=", "wert": "EUR"},
		},
	})
	if g := gruppe(t, kat, "Gastronomie"); g["wert"] != "67.40" {
		t.Fatalf("Gastronomie: %v", g)
	}
	if g := gruppe(t, kat, "Material"); g["wert"] != "2700.00" {
		t.Fatalf("Material: %v", g)
	}
	mon, _ := kmuRun(t, kmuBelege(), map[string]any{
		"aggregat": "summe", "betrag_feld": "brutto", "gruppieren_nach": "monat", "filter": []any{
			map[string]any{"feld": "waehrung", "op": "=", "wert": "EUR"},
		},
	})
	gs := gruppen(t, mon)
	want := [][2]string{
		{"2026-10", "2518.90"},
		{"2026-12", "1330.30"},
		{"2026-11", "248.50"},
		{"2026-07", "100.00"},
		{"2026-09", "80.00"},
	}
	if len(gs) != len(want) {
		t.Fatalf("Monate: %d", len(gs))
	}
	for i, w := range want {
		if gs[i]["gruppe"] != w[0] || gs[i]["wert"] != w[1] {
			t.Fatalf("Monat %d: %v", i, gs[i])
		}
	}
	alt, _ := kmuRun(t, kmuBelege(), map[string]any{
		"typ": "rechnung", "aggregat": "summe", "feld": "brutto", "gruppieren_nach": "datum:monat",
		"filter": []any{map[string]any{"feld": "waehrung", "op": "=", "wert": "EUR"}},
	})
	if g := gruppe(t, alt, "2026-10"); g["wert"] != "2500.00" {
		t.Fatalf("datum:monat: %v", g)
	}
}

func TestChatPositionenUndTrinkgeld(t *testing.T) {
	kaffee, _ := kmuRun(t, kmuBelege(), map[string]any{"aggregat": "anzahl", "stichwort": []string{"Kaffee", "Milch"}})
	if !sameIDs(docIDs(kaffee), "k2") {
		t.Fatalf("Kaffee/Milch: %v", docIDs(kaffee))
	}
	if !strings.Contains(kaffee["dokumente"].([]any)[0].(map[string]any)["ausschnitt"].(string), "Kaffee") {
		t.Fatalf("Ausschnitt: %v", kaffee["dokumente"])
	}
	toner, _ := kmuRun(t, kmuBelege(), map[string]any{"aggregat": "anzahl", "suche": "Toner|Arbeitszeit"})
	if !sameIDs(docIDs(toner), "k4", "r2", "r6") {
		t.Fatalf("Toner/Arbeitszeit: %v", docIDs(toner))
	}
	tip, _ := kmuRun(t, kmuBelege(), map[string]any{"typ": "kassenbon", "aggregat": "summe", "betrag_feld": "trinkgeld"})
	if tip["wert"] != "6.50" {
		t.Fatalf("Trinkgeld: %v (ohne Wert %v)", tip["wert"], tip["ohne_lesbaren_wert"])
	}
	bar, _ := kmuRun(t, kmuBelege(), map[string]any{
		"typ": "kassenbon", "aggregat": "summe", "betrag_feld": "brutto",
		"filter": []any{map[string]any{"feld": "zahlungsart", "op": "enthaelt", "wert": "bar"}},
	})
	if bar["wert"] != "58.00" || !sameIDs(docIDs(bar), "k1", "k5") {
		t.Fatalf("Bar: %v %v", bar["wert"], docIDs(bar))
	}
}

func TestChatFristUndKleinbetrag(t *testing.T) {
	frist, _ := kmuRun(t, kmuBelege(), map[string]any{
		"typ": "brief", "aggregat": "anzahl",
		"filter": []any{map[string]any{"feld": "frist", "op": "gefuellt"}},
	})
	if frist["wert"] != "1" || !sameIDs(docIDs(frist), "b1") {
		t.Fatalf("Frist: %v %v", frist["wert"], docIDs(frist))
	}
	grenze, _ := kmuRun(t, kmuBelege(), map[string]any{
		"typ": "rechnung", "aggregat": "summe", "betrag_feld": "brutto",
		"min_betrag": 500, "feld_fehlt": "uid",
	})
	if grenze["wert"] != "3020.00" || !sameIDs(docIDs(grenze), "r3", "r4") {
		t.Fatalf("ohne UID ab 500: %v %v", grenze["wert"], docIDs(grenze))
	}
	at, _ := kmuRun(t, kmuBelege(), map[string]any{
		"typ": "rechnung", "aggregat": "anzahl", "betrag_feld": "brutto",
		"min_betrag": "400", "feld_fehlt": []string{"uid"},
	})
	if at["wert"] != "2" {
		t.Fatalf("AT-Grenze 400: %v %v", at["wert"], docIDs(at))
	}
}

func TestChatZeitraumInklusivUndFeldfehler(t *testing.T) {
	docs := []core.KBDocument{
		kmuDoc("rand", "rechnung", "Rand", map[string]string{"brutto": "1.00", "datum": "2026-10-01", "waehrung": "EUR"}),
		kmuDoc("ende", "rechnung", "Ende", map[string]string{"brutto": "2.00", "datum": "2026-12-31", "waehrung": "EUR"}),
		kmuDoc("davor", "rechnung", "Davor", map[string]string{"brutto": "4.00", "datum": "2026-09-30", "waehrung": "EUR"}),
	}
	got, _ := kmuRun(t, docs, map[string]any{"aggregat": "summe", "von": "2026-10-01", "bis": "2026-12-31"})
	if got["wert"] != "3.00" || !sameIDs(docIDs(got), "ende", "rand") {
		t.Fatalf("Grenzen: %v %v", got["wert"], docIDs(got))
	}
	s := kmuService(docs)
	_, _, err := s.toolKBAuswerten().Run(context.Background(), &RunCtx{}, []byte(`{"aggregat":"summe","von":"18.12.2026"}`))
	if err == nil || !strings.Contains(err.Error(), "JJJJ-MM-TT") {
		t.Fatalf("Datumsfehler: %v", err)
	}
	_, _, err = s.toolKBAuswerten().Run(context.Background(), &RunCtx{}, []byte(`{"typ":"rechnung","aggregat":"summe","feld":"phantom"}`))
	if err == nil || !strings.Contains(err.Error(), "phantom") {
		t.Fatalf("unbekanntes Feld: %v", err)
	}
}

func kmuService(docs []core.KBDocument) *Service {
	return &Service{deps: core.Deps{KB: &memKB{docs: docs, schemas: kmuSchemas()}}}
}

func kmuRun(t *testing.T, docs []core.KBDocument, args map[string]any) (map[string]any, *RunCtx) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	rc := &RunCtx{}
	res, _, err := kmuService(docs).toolKBAuswerten().Run(context.Background(), rc, raw)
	if err != nil {
		t.Fatalf("kb_auswerten %s: %v", raw, err)
	}
	b, _ := json.Marshal(res)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, item := range m["dokumente"].([]any) {
		if item.(map[string]any)["doc_id"] == "" {
			t.Fatal("Dokument ohne doc_id")
		}
	}
	return m, rc
}

func kmuSchemas() map[string]core.KBSchema {
	fields := func(keys ...string) []core.KBSchemaField {
		out := make([]core.KBSchemaField, 0, len(keys))
		for _, k := range keys {
			out = append(out, core.KBSchemaField{Key: k, Label: k, Datatype: "text"})
		}
		return out
	}
	return map[string]core.KBSchema{
		"rechnung": {TypeID: "rechnung", Version: 1, Fields: fields(
			"lieferant", "datum", "brutto", "netto", "ust", "waehrung", "kategorie", "positionen", "uid", "zahlungsart")},
		"kassenbon": {TypeID: "kassenbon", Version: 1, Fields: fields(
			"haendler", "datum", "brutto", "ust", "waehrung", "zahlungsart", "trinkgeld", "kategorie", "positionen", "uid")},
		"brief": {TypeID: "brief", Version: 1, Fields: fields(
			"absender", "datum", "betreff", "frist", "zusammenfassung")},
	}
}

func kmuDoc(id, typ, title string, data map[string]string) core.KBDocument {
	return kmuDocExtra(id, typ, title, data, "", nil)
}

func kmuDocExtra(id, typ, title string, data map[string]string, ocr string, details any) core.KBDocument {
	ty := typ
	f := &core.KBFields{Version: 1, SchemaVersion: 1, Data: data, OCRText: ocr}
	if details != nil {
		f.Details = mustJSON(details)
	}
	return core.KBDocument{ID: id, Type: &ty, Title: title, Fields: f}
}

func kmuBelege() []core.KBDocument {
	return []core.KBDocument{
		kmuDoc("r1", "rechnung", "Huber November", map[string]string{
			"lieferant": "Huber Bürobedarf GmbH", "datum": "2026-11-02", "brutto": "200.00", "ust": "33.33",
			"waehrung": "EUR", "kategorie": "Material", "uid": "ATU111",
		}),
		kmuDoc("r2", "rechnung", "Huber Dezember", map[string]string{
			"lieferant": "Huber Bürobedarf GmbH", "datum": "2026-12-11", "brutto": "148.80", "ust": "24.80",
			"waehrung": "EUR", "kategorie": "Büro", "uid": "ATU111", "positionen": "10 x Toner = 120.00",
		}),
		kmuDocExtra("r3", "rechnung", "Stahlhandel", map[string]string{
			"lieferant": "Stahlhandel Nord", "datum": "2026-10-15", "brutto": "2500.00", "ust": "416.67",
			"waehrung": "EUR", "kategorie": "Material",
		}, "", map[string]any{"_warnungen": []any{map[string]string{"title": "Mögliche Preiserhöhung / Indizierung (+12 %)", "code": "preis"}}}),
		kmuDoc("r4", "rechnung", "Klein ohne UID", map[string]string{
			"lieferant": "Klein GmbH", "datum": "2026-12-05", "brutto": "520.00", "ust": "80.00",
			"waehrung": "EUR", "kategorie": "IT",
		}),
		kmuDoc("r5", "rechnung", "Alpina", map[string]string{
			"lieferant": "Alpina AG", "datum": "2026-12-01", "brutto": "90.00", "ust": "6.93",
			"waehrung": "CHF", "kategorie": "Material", "uid": "CHE999",
		}),
		kmuDoc("r6", "rechnung", "Beratung", map[string]string{
			"lieferant": "Beratung Süd", "datum": "2026-12-18", "brutto": "640.00", "ust": "106.67",
			"waehrung": "EUR", "kategorie": "Dienstleistung", "uid": "ATU222", "positionen": "8 x Arbeitszeit = 640.00",
		}),
		kmuDocExtra("r7", "rechnung", "Huber September", map[string]string{
			"lieferant": "Huber Bürobedarf GmbH", "datum": "2026-09-01", "brutto": "80.00", "ust": "13.33",
			"waehrung": "EUR", "kategorie": "Büro", "uid": "ATU111",
		}, "", map[string]any{"_warnungen": []any{map[string]string{"title": "Möglicher Duplikatbeleg", "code": "duplikat"}}}),
		kmuDocExtra("k1", "kassenbon", "Gasthaus zur Linde", map[string]string{
			"haendler": "Gasthaus zur Linde", "datum": "2026-11-12", "brutto": "48.50", "ust": "4.41",
			"waehrung": "EUR", "kategorie": "Gastronomie", "zahlungsart": "Bar", "trinkgeld": "5.00",
			"positionen": "2 x Mittagessen = 24.00",
		}, "Mittagessen Mitarbeiter Müller", nil),
		kmuDoc("k2", "kassenbon", "Café Central", map[string]string{
			"haendler": "Café Central", "datum": "2026-10-02", "brutto": "18.90", "ust": "1.72",
			"waehrung": "EUR", "kategorie": "Gastronomie", "zahlungsart": "Karte",
			"positionen": "1 x Kaffee = 3.80\n1 x Milch = 1.20",
		}),
		kmuDoc("k3", "kassenbon", "Tankstelle Süd", map[string]string{
			"haendler": "Tankstelle Süd", "datum": "2026-07-01", "brutto": "100.00", "ust": "16.67",
			"waehrung": "EUR", "kategorie": "Tanken", "zahlungsart": "Karte",
		}),
		kmuDoc("k4", "kassenbon", "Büroshop", map[string]string{
			"haendler": "Büroshop", "datum": "2026-12-01", "brutto": "12.00", "ust": "1.92",
			"waehrung": "EUR", "kategorie": "Büro", "zahlungsart": "Karte", "positionen": "1 x Toner = 12.00",
		}),
		kmuDocExtra("k5", "kassenbon", "Bäckerei Holm", map[string]string{
			"haendler": "Bäckerei Holm", "datum": "2026-12-20", "brutto": "9.50", "ust": "0.86",
			"waehrung": "EUR", "zahlungsart": "Bar", "trinkgeld": "1.50",
		}, "Lunch Menü", nil),
		kmuDoc("b1", "brief", "Mahnung", map[string]string{
			"absender": "Kammer", "datum": "2026-12-01", "frist": "2026-12-31",
			"zusammenfassung": "Offener Betrag 80,00 EUR",
		}),
		kmuDoc("b2", "brief", "Newsletter", map[string]string{
			"absender": "Verlag", "datum": "2026-11-01", "betreff": "Newsletter",
		}),
	}
}

func docIDs(m map[string]any) []string {
	raw, _ := m["dokumente"].([]any)
	ids := make([]string, 0, len(raw))
	for _, item := range raw {
		ids = append(ids, item.(map[string]any)["doc_id"].(string))
	}
	return ids
}

func sameIDs(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	have := map[string]bool{}
	for _, id := range got {
		have[id] = true
	}
	for _, id := range want {
		if !have[id] {
			return false
		}
	}
	return true
}

func gruppen(t *testing.T, m map[string]any) []map[string]any {
	t.Helper()
	raw, _ := m["gruppen"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		out = append(out, item.(map[string]any))
	}
	return out
}

func TestAuswertenAbteilungMitarbeiter(t *testing.T) {
	docs := []core.KBDocument{
		kmuDocExtra("a", "rechnung", "Lagerbeleg", map[string]string{
			"lieferant": "A", "datum": "2026-12-01", "brutto": "10.00", "waehrung": "EUR",
		}, "", map[string]any{"_abteilung": "Lager", "_mitarbeiter": "Anna Klein (AK)"}),
		kmuDocExtra("b", "rechnung", "Textbeleg", map[string]string{
			"lieferant": "B", "datum": "2026-12-02", "brutto": "5.00", "waehrung": "EUR",
		}, "Buchhaltung Peter Müller (PM)", nil),
	}
	got, _ := kmuRun(t, docs, map[string]any{"typ": "rechnung", "aggregat": "summe", "betrag_feld": "brutto", "abteilung": "Lager"})
	if got["wert"] != "10.00" || !sameIDs(docIDs(got), "a") {
		t.Fatalf("Filter Abteilung: %v", got)
	}
	grouped, _ := kmuRun(t, docs, map[string]any{"typ": "rechnung", "aggregat": "summe", "betrag_feld": "brutto", "gruppieren_nach": "abteilung"})
	if gruppe(t, grouped, "Lager")["wert"] != "10.00" || gruppe(t, grouped, "Buchhaltung")["wert"] != "5.00" {
		t.Fatalf("Gruppen Abteilung: %v", grouped["gruppen"])
	}
	staff, _ := kmuRun(t, docs, map[string]any{"typ": "rechnung", "aggregat": "anzahl", "gruppieren_nach": "mitarbeiter"})
	if gruppe(t, staff, "Anna Klein (AK)")["wert"] != "1" || gruppe(t, staff, "Peter Müller (PM)")["wert"] != "1" {
		t.Fatalf("Gruppen Mitarbeiter: %v", staff["gruppen"])
	}
}

func gruppe(t *testing.T, m map[string]any, name string) map[string]any {
	t.Helper()
	for _, g := range gruppen(t, m) {
		if g["gruppe"] == name {
			return g
		}
	}
	t.Fatalf("Gruppe %q fehlt in %v", name, m["gruppen"])
	return nil
}
