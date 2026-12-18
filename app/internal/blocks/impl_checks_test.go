package blocks

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"skanu/app/internal/core"
)

func TestKaufmaennischeRundung(t *testing.T) {
	if got := round2(12.345); got != 12.35 {
		t.Fatalf("round2(12.345) = %v, erwartet 12.35", got)
	}
	if cents(12.345) != 1235 {
		t.Fatalf("cents(12.345) = %d", cents(12.345))
	}
}

func felderVon(docType string, kv ...string) Fields {
	f := Fields{DocType: docType, Confidence: 1, Fields: map[string]Field{}}
	for i := 0; i+1 < len(kv); i += 2 {
		f.Fields[kv[i]] = Field{Value: kv[i+1], Confidence: 1}
	}
	return f
}

func runBlock(t *testing.T, typ string, params map[string]any, f Fields, extra map[string]Value, kb core.KB, answer json.RawMessage) RunOutput {
	t.Helper()
	b := New(core.Deps{KB: kb})[typ]
	if b == nil {
		t.Fatalf("Baustein %s fehlt", typ)
	}
	in := map[string]Value{"felder": {Type: TFelder, Data: JSON(f)}}
	for k, v := range extra {
		in[k] = v
	}
	out, err := b.Run(context.Background(), RunInput{
		Meta:   RunMeta{RunID: "run_check", DocType: f.DocType, WorkflowID: "rechnung", Version: 1},
		Params: params,
		Inputs: in,
		Answer: answer,
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func okWarns(t *testing.T, out RunOutput) []FieldWarning {
	t.Helper()
	v, ok := out.Outputs["ok"]
	if !ok {
		t.Fatalf("kein Ausgang ok, warte=%v abbruch=%v notiz=%q", out.Wait != nil, out.Abort, out.Note)
	}
	return readFields(v).Warnings
}

func hasSeverity(warns []FieldWarning, sev, kind string) bool {
	for _, w := range warns {
		if w.Severity == sev && (kind == "" || w.Kind == kind) {
			return true
		}
	}
	return false
}

func TestBetragPruefen(t *testing.T) {
	klein := felderVon("rechnung", "netto", "8.40", "ust", "1.59", "brutto", "10.00")
	out := runBlock(t, "betrag_pruefen", nil, klein, nil, nil, nil)
	if out.Wait != nil {
		t.Fatalf("1 ct darf nicht pausieren: %s", out.Wait.Text)
	}
	warns := okWarns(t, out)
	if !hasSeverity(warns, sevHinweis, "rundung") {
		t.Fatalf("Hinweis fehlt: %+v", warns)
	}
	if !strings.Contains(warns[0].Text, "0,01 €") || !strings.Contains(warns[0].Text, "Rundungsabweichung") {
		t.Fatalf("Text: %q", warns[0].Text)
	}
	if _, ok := out.Outputs["warnung"]; ok {
		t.Fatal("kleiner Hinweis darf den Ausgang warnung nicht belegen")
	}

	// Jede Abweichung blockiert, wenn blockieren „immer“ ist.
	out = runBlock(t, "betrag_pruefen", map[string]any{"blockieren": "immer"}, klein, nil, nil, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "0,01 €") {
		t.Fatalf("blockieren immer: %+v", out.Wait)
	}

	gross := felderVon("rechnung", "netto", "100.00", "ust", "20.00", "brutto", "107.60")
	out = runBlock(t, "betrag_pruefen", map[string]any{"blockieren": "gross"}, gross, nil, nil, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "Rechenabweichung") || !strings.Contains(out.Wait.Text, "12,40 €") {
		t.Fatalf("große Abweichung pausiert nicht: %+v", out.Wait)
	}
	out = runBlock(t, "betrag_pruefen", map[string]any{"blockieren": "nie"}, gross, nil, nil, nil)
	if out.Wait != nil {
		t.Fatal("blockieren nie darf nicht pausieren")
	}
	if !hasSeverity(okWarns(t, out), sevKritisch, "rundung") {
		t.Fatalf("kritische Abweichung fehlt: %+v", okWarns(t, out))
	}

	// Bestätigung gibt den Ast über ok frei, eine Korrektur rechnet neu, Verwerfen bricht ab.
	weiter := json.RawMessage(`{"action":"weiter"}`)
	out = runBlock(t, "betrag_pruefen", nil, gross, nil, nil, weiter)
	if out.Wait != nil || out.Abort {
		t.Fatalf("nach weiter: wait=%v abort=%v", out.Wait != nil, out.Abort)
	}
	if !hasSeverity(okWarns(t, out), sevKritisch, "rundung") {
		t.Fatal("bestätigte Abweichung muss als Hinweis am ok-Ausgang bleiben")
	}
	if _, ok := out.Outputs["warnung"]; ok {
		t.Fatal("nach der Antwort nur noch ok, sonst entstünde eine Schleife")
	}
	korr := json.RawMessage(`{"action":"weiter","fields":{"brutto":"120.00"}}`)
	out = runBlock(t, "betrag_pruefen", nil, gross, nil, nil, korr)
	if out.Wait != nil || len(okWarns(t, out)) != 0 {
		t.Fatalf("korrigierter Betrag: wait=%v warns=%+v", out.Wait != nil, okWarns(t, out))
	}
	out = runBlock(t, "betrag_pruefen", nil, gross, nil, nil, json.RawMessage(`{"action":"verwerfen"}`))
	if !out.Abort || out.Wait != nil {
		t.Fatalf("verwerfen: %+v", out)
	}

	stimmig := felderVon("rechnung", "netto", "100.00", "ust", "19.00", "brutto", "119.00", "iban", "AT61 1904 3002 3457 3201", "uid", "ATU12345678")
	out = runBlock(t, "betrag_pruefen", nil, stimmig, nil, nil, nil)
	if out.Wait != nil || len(okWarns(t, out)) != 0 {
		t.Fatalf("gültige IBAN und UID: wait=%v warns=%+v", out.Wait != nil, okWarns(t, out))
	}
	if !ibanValid("at61 1904 3002 3457 3201") || ibanValid("AT61 1904 3002 3457 3202") {
		t.Fatal("Mod-97 erkennt gültige oder ungültige IBAN falsch")
	}
	ungueltig := felderVon("rechnung", "netto", "100.00", "ust", "19.00", "brutto", "119.00", "iban", "AT61 1904 3002 3457 3202")
	out = runBlock(t, "betrag_pruefen", nil, ungueltig, nil, nil, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "IBAN-Prüfziffer ungültig") {
		t.Fatalf("ungültige IBAN: %+v", out.Wait)
	}

	if !uidValid("DE123456789") || !uidValid("CHE-123.456.789 MWST") || uidValid("ATU1234567") {
		t.Fatal("UID-Muster")
	}
	uid := felderVon("rechnung", "netto", "100.00", "ust", "19.00", "brutto", "119.00", "uid", "XX123")
	out = runBlock(t, "betrag_pruefen", nil, uid, nil, nil, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "UID-Format ungültig") {
		t.Fatalf("UID bei blockieren gross: %+v", out.Wait)
	}
	out = runBlock(t, "betrag_pruefen", map[string]any{"blockieren": "nie"}, uid, nil, nil, nil)
	if out.Wait != nil || !hasSeverity(okWarns(t, out), sevWarnung, "uid") {
		t.Fatalf("UID ohne Block: %+v", okWarns(t, out))
	}

	steuer := felderVon("rechnung", "netto", "100.00", "ust", "15.00", "brutto", "115.00")
	out = runBlock(t, "betrag_pruefen", nil, steuer, nil, nil, nil)
	if out.Wait != nil || !hasSeverity(okWarns(t, out), sevHinweis, "steuer") {
		t.Fatalf("ungewöhnlicher Steuersatz: wait=%v warns=%+v", out.Wait != nil, okWarns(t, out))
	}
}

type listKB struct {
	stubKB
	docs []core.KBDocument
}

func (k *listKB) ListDocuments(context.Context, string, int, int) ([]core.KBDocument, error) {
	return k.docs, nil
}

func rechnungAlt(id, title string, data map[string]string, sha string) core.KBDocument {
	typ := "rechnung"
	d := core.KBDocument{ID: id, Type: &typ, Title: title, Fields: &core.KBFields{Data: data}}
	if sha != "" {
		d.Renditions = map[string][]core.KBRendition{"original": {{SHA256: sha}}}
	}
	return d
}

func TestDuplikatPruefen(t *testing.T) {
	aktuell := felderVon("rechnung", "lieferant", "Holz GmbH", "rechnungsnummer", "R-9", "datum", "2026-12-01", "brutto", "119.00")
	kb := &listKB{docs: []core.KBDocument{
		rechnungAlt("doc_alt", "Holz GmbH · R-1", map[string]string{
			"lieferant": "Holz GmbH", "rechnungsnummer": "R-1", "datum": "2026-12-01", "brutto": "80.00",
		}, "abc123def456"),
	}}
	out := runBlock(t, "duplikat_pruefen", nil, aktuell, map[string]Value{
		"bild": {Type: TBild, Ref: "blob:abc123def456"},
	}, kb, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "Exaktes Duplikat") || !strings.Contains(out.Wait.Text, "doc_alt") && !strings.Contains(out.Wait.Text, "Holz") {
		t.Fatalf("Dateihash: %+v", out.Wait)
	}

	kb.docs[0].Renditions = nil
	kb.docs[0].Fields.Data["rechnungsnummer"] = "R-9"
	out = runBlock(t, "duplikat_pruefen", map[string]any{"dateihash": false}, aktuell, nil, kb, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "Rechnungsnummer R-9") {
		t.Fatalf("gleiche Rechnungsnummer: %+v", out.Wait)
	}
	weiter := runBlock(t, "duplikat_pruefen", map[string]any{"dateihash": false}, aktuell, nil, kb, json.RawMessage(`{"action":"weiter"}`))
	w := okWarns(t, weiter)
	if weiter.Wait != nil || !hasSeverity(w, sevKritisch, "rechnungsnummer") || w[0].RefDocID != "doc_alt" {
		t.Fatalf("nach weiter: %+v", w)
	}
	weg := runBlock(t, "duplikat_pruefen", nil, aktuell, nil, kb, json.RawMessage(`{"action":"verwerfen"}`))
	if !weg.Abort {
		t.Fatal("verwerfen bricht den Lauf nicht ab")
	}

	kb.docs[0].Fields.Data["rechnungsnummer"] = "R-1"
	kb.docs[0].Fields.Data["brutto"] = "119.00"
	out = runBlock(t, "duplikat_pruefen", map[string]any{"dateihash": false}, aktuell, nil, kb, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "Mögliches Duplikat") {
		t.Fatalf("Inhalt: %+v", out.Wait)
	}

	anders := felderVon("rechnung", "lieferant", "Andere GmbH", "rechnungsnummer", "R-9", "datum", "2026-12-01", "brutto", "119.00")
	out = runBlock(t, "duplikat_pruefen", map[string]any{"dateihash": false}, anders, nil, kb, nil)
	if out.Wait != nil || len(okWarns(t, out)) != 0 {
		t.Fatalf("anderer Lieferant ist kein Duplikat: %+v", okWarns(t, out))
	}
}

func TestPreisPruefen(t *testing.T) {
	alt := rechnungAlt("doc_hist", "Holz früher", map[string]string{
		"lieferant": "Holz GmbH", "iban": "AT611904300234573201", "uid": "ATU12345678", "brutto": "100.00",
	}, "")
	kb := &listKB{docs: []core.KBDocument{alt}}
	wechsel := felderVon("rechnung", "lieferant", "Holz GmbH", "iban", "DE89370400440532013000", "uid", "ATU12345678", "brutto", "100.00")
	out := runBlock(t, "preis_pruefen", nil, wechsel, nil, kb, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "IBAN hat sich gegenüber früherem Beleg geändert") {
		t.Fatalf("IBAN-Wechsel: %+v", out.Wait)
	}
	best := runBlock(t, "preis_pruefen", nil, wechsel, nil, kb, json.RawMessage(`{"action":"weiter"}`))
	if best.Wait != nil || !hasSeverity(okWarns(t, best), sevKritisch, "iban") || okWarns(t, best)[0].RefDocID != "doc_hist" {
		t.Fatalf("IBAN nach weiter: %+v", okWarns(t, best))
	}

	plus10 := felderVon("rechnung", "lieferant", "Holz GmbH", "iban", "AT611904300234573201", "brutto", "110.00")
	out = runBlock(t, "preis_pruefen", nil, plus10, nil, kb, nil)
	if out.Wait != nil {
		t.Fatalf("+10 %% darf nicht pausieren: %s", out.Wait.Text)
	}
	w := okWarns(t, out)
	if !hasSeverity(w, sevHinweis, "preis") || !strings.Contains(w[0].Text, "+10 %") || w[0].RefDocID != "doc_hist" {
		t.Fatalf("+10 %%: %+v", w)
	}

	plus30 := felderVon("rechnung", "lieferant", "Holz GmbH", "iban", "AT611904300234573201", "brutto", "130.00")
	out = runBlock(t, "preis_pruefen", nil, plus30, nil, kb, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "Starker Preisanstieg") || !strings.Contains(out.Wait.Text, "+30 %") {
		t.Fatalf("+30 %%: %+v", out.Wait)
	}
	ohne := runBlock(t, "preis_pruefen", map[string]any{"blockieren": "nie"}, plus30, nil, kb, nil)
	if ohne.Wait != nil || !hasSeverity(okWarns(t, ohne), sevWarnung, "preis") {
		t.Fatalf("+30 %% ohne Block: %+v", okWarns(t, ohne))
	}
}

func TestRegelWeiche(t *testing.T) {
	ueber := felderVon("rechnung", "brutto", "600")
	out := runBlock(t, "regel_weiche", nil, ueber, nil, nil, nil)
	if out.Wait == nil || !strings.Contains(out.Wait.Text, "Betrag über Prüfgrenze") {
		t.Fatalf("brutto > 500: %+v", out.Wait)
	}
	darunter := felderVon("rechnung", "brutto", "500")
	out = runBlock(t, "regel_weiche", nil, darunter, nil, nil, nil)
	if out.Wait != nil || len(okWarns(t, out)) != 0 {
		t.Fatalf("500 ist nicht größer als 500: %+v", out)
	}
	out = runBlock(t, "regel_weiche", map[string]any{"operator": ">="}, darunter, nil, nil, nil)
	if out.Wait == nil {
		t.Fatal(">= 500 muss halten")
	}
	frei := runBlock(t, "regel_weiche", map[string]any{"blockieren": "nie"}, ueber, nil, nil, nil)
	if frei.Wait != nil || !hasSeverity(okWarns(t, frei), sevKritisch, "regel") {
		t.Fatalf("Regel ohne Block: %+v", okWarns(t, frei))
	}
	weiter := runBlock(t, "regel_weiche", nil, ueber, nil, nil, json.RawMessage(`{"action":"weiter"}`))
	if weiter.Wait != nil || weiter.Abort || !hasSeverity(okWarns(t, weiter), sevKritisch, "regel") {
		t.Fatalf("Regel nach weiter: wait=%v abort=%v", weiter.Wait != nil, weiter.Abort)
	}
	weg := runBlock(t, "regel_weiche", nil, ueber, nil, nil, json.RawMessage(`{"action":"verwerfen"}`))
	if !weg.Abort {
		t.Fatal("Regel verwerfen")
	}
}

func TestMergeHinweiseUndAblegen(t *testing.T) {
	a := Fields{DocType: "rechnung", Fields: map[string]Field{"brutto": {Value: "10.00", Confidence: 1}}, Warnings: []FieldWarning{
		{Kind: "rundung", Severity: sevHinweis, Field: "brutto", Text: "Rundungsabweichung 0,01 € zwischen Netto+USt und Brutto"},
	}}
	b := Fields{Warnings: []FieldWarning{
		{Kind: "preis", Severity: sevHinweis, Field: "brutto", Text: "Preiserhöhung erkannt: +10 %", RefDocID: "doc_hist"},
		{Kind: "rundung", Severity: sevHinweis, Field: "brutto", Text: "Rundungsabweichung 0,01 € zwischen Netto+USt und Brutto"},
	}}
	merged := readFields(MergeHinweise([]Value{{Type: TFelder, Data: JSON(a)}, {Type: TFelder, Data: JSON(b)}}))
	if merged.Fields["brutto"].Value != "10.00" || len(merged.Warnings) != 2 {
		t.Fatalf("Zusammenführung: %+v", merged)
	}

	blobs := &memBlobs{}
	ref, err := blobs.Put(context.Background(), makeTestJPEG(t), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	kb := &captureKB{stubKB: &stubKB{}}
	env := &Env{Deps: core.Deps{Blobs: blobs, KB: kb}}
	out, err := runAblegen(context.Background(), env, RunInput{
		Meta:   RunMeta{RunID: "run_h", WorkflowID: "rechnung", Version: 1, FileName: "r.jpg"},
		NodeID: "ablegen",
		Inputs: map[string]Value{
			"felder":   {Type: TFelder, Data: JSON(Fields{DocType: "rechnung", SchemaVersion: 1, Fields: map[string]Field{"lieferant": {Value: "Holz GmbH", Confidence: 1}}})},
			"original": {Type: TBild, Ref: ref},
			"hinweise": {Type: TFelder, Data: JSON(merged)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.DocID == "" || !strings.Contains(out.Note, "Hinweise:") {
		t.Fatalf("Ablage: %+v", out)
	}
	var details map[string]json.RawMessage
	if err := json.Unmarshal(kb.last.Details, &details); err != nil {
		t.Fatal(err)
	}
	var hints []FieldWarning
	if err := json.Unmarshal(details["_hinweise"], &hints); err != nil {
		t.Fatalf("details: %s", kb.last.Details)
	}
	if len(hints) != 2 || hints[0].Severity != sevHinweis {
		t.Fatalf("_hinweise: %+v", hints)
	}
}

type captureKB struct {
	*stubKB
	last core.KBFieldsWrite
}

func (k *captureKB) PutFields(ctx context.Context, id string, in core.KBFieldsWrite) (int, error) {
	k.last = in
	return k.stubKB.PutFields(ctx, id, in)
}

func TestPruefSpecs(t *testing.T) {
	for _, typ := range []string{"betrag_pruefen", "duplikat_pruefen", "preis_pruefen", "regel_weiche"} {
		s := Specs[typ]
		if s.Category != "pruefung" || s.Output("ok") == nil || s.Output("ok").Type != TFelder || s.Output("warnung") == nil {
			t.Fatalf("%s: %+v", typ, s)
		}
		if New(core.Deps{})[typ] == nil {
			t.Fatalf("%s nicht registriert", typ)
		}
	}
	if Specs["ablegen"].Input("hinweise") == nil || Specs["ablegen"].Input("hinweise").Required {
		t.Fatal("ablegen.hinweise muss ein optionaler Felder-Eingang sein")
	}
}
