package blocks

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"skanu/app/internal/core"
)

func TestRoundCommercial(t *testing.T) {
	cases := []struct {
		in, want float64
	}{
		{1.2, 1.2},
		{1.225, 1.23},
		{1.224, 1.22},
		{-1.225, -1.23},
		{-1.2, -1.2},
		{0, 0},
	}
	for _, tc := range cases {
		if got := roundCommercial(tc.in); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("roundCommercial(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestIBANUndUID(t *testing.T) {
	if !ibanValid("DE89 3704 0044 0532 0130 00") || !ibanValid("DE89370400440532013000") {
		t.Fatal("gültige IBAN abgelehnt")
	}
	if ibanValid("DE89370400440532013001") || ibanValid("DE12") || ibanValid("") {
		t.Fatal("ungültige IBAN akzeptiert")
	}
	for _, ok := range []string{"DE123456789", "ATU12345678", "CHE-123.456.789", "CHE123456789", "FRXX1234567"} {
		if !uidValid(ok) {
			t.Errorf("UID %s sollte gelten", ok)
		}
	}
	for _, bad := range []string{"DE12", "AT12345678", "XX1234", "123456789"} {
		if uidValid(bad) {
			t.Errorf("UID %s sollte auffallen", bad)
		}
	}
}

func flds(docType string, kv ...string) Fields {
	f := Fields{DocType: docType, Confidence: 1, Fields: map[string]Field{}}
	for i := 0; i < len(kv); i += 2 {
		f.Fields[kv[i]] = Field{Value: kv[i+1], Confidence: 1}
	}
	return f
}

func runChk(t *testing.T, fn runFunc, params map[string]any, f Fields, kb core.KB, answer json.RawMessage, meta RunMeta, inputs map[string]Value) RunOutput {
	t.Helper()
	if inputs == nil {
		inputs = map[string]Value{}
	}
	inputs["felder"] = Value{Type: TFelder, Data: JSON(f)}
	out, err := fn(context.Background(), &Env{Deps: core.Deps{KB: kb}}, RunInput{
		Meta: meta, Params: params, Inputs: inputs, Answer: answer,
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func portFields(t *testing.T, out RunOutput, port string) Fields {
	t.Helper()
	v, ok := out.Outputs[port]
	if !ok {
		t.Fatalf("Ausgang %s fehlt, vorhanden %v, warte %v", port, out.Outputs, out.Wait)
	}
	return readFields(v)
}

func hasCode(ws []Warning, code, sev string) bool {
	for _, w := range ws {
		if w.Code == code && (sev == "" || w.Severity == sev) {
			return true
		}
	}
	return false
}

func TestBetragPruefen(t *testing.T) {
	base := func(brutto, extraK, extraV string) Fields {
		kv := []string{"netto", "100.00", "ust", "20.00", "brutto", brutto}
		if extraK != "" {
			kv = append(kv, extraK, extraV)
		}
		return flds("rechnung", kv...)
	}
	out := runChk(t, runBetragPruefen, nil, base("120.00", "", ""), nil, nil, RunMeta{}, nil)
	if _, ok := out.Outputs["ok"]; !ok || len(out.Warnings) != 0 {
		t.Fatalf("passende Beträge: %+v", out)
	}
	nullBetrag := flds("rechnung", "netto", "0.00", "ust", "0.00", "brutto", "0.00")
	out = runChk(t, runBetragPruefen, nil, nullBetrag, nil, nil, RunMeta{}, nil)
	if _, ok := out.Outputs["ok"]; !ok || len(out.Warnings) != 0 || out.Wait != nil {
		t.Fatalf("0,00 + 0,00 = 0,00 darf nicht warnen: %+v", out)
	}
	nullSatz := flds("rechnung", "netto", "100.00", "ust", "0,00", "brutto", "100")
	out = runChk(t, runBetragPruefen, nil, nullSatz, nil, nil, RunMeta{}, nil)
	if _, ok := out.Outputs["ok"]; !ok || len(out.Warnings) != 0 || out.Wait != nil {
		t.Fatalf("0 %% Umsatzsteuer darf nicht warnen: %+v", out)
	}

	out = runChk(t, runBetragPruefen, nil, base("120.01", "", ""), nil, nil, RunMeta{}, nil)
	if out.Wait != nil || !hasCode(out.Warnings, "rundung_abweichung", sevWarnung) {
		t.Fatalf("1 Cent muss warnen ohne anzuhalten: %+v", out.Warnings)
	}
	if _, ok := out.Outputs["hinweis"]; !ok {
		t.Fatal("Hinweis-Ausgang fehlt")
	}

	out = runChk(t, runBetragPruefen, map[string]any{"blockierend": true}, base("120.01", "", ""), nil, nil, RunMeta{}, nil)
	if out.Wait == nil || out.Wait.Reason == "" {
		t.Fatal("blockierend muss auch die kleine Rundung anhalten")
	}

	out = runChk(t, runBetragPruefen, nil, base("120.06", "", ""), nil, nil, RunMeta{}, nil)
	if out.Wait == nil || !hasCode(out.Warnings, "betrag_abweichung", sevKritisch) {
		t.Fatalf("> 5 Cent muss blockieren: wait=%v warns=%+v", out.Wait, out.Warnings)
	}
	weiter := runChk(t, runBetragPruefen, nil, base("120.06", "", ""), nil, json.RawMessage(`{"action":"weiter"}`), RunMeta{}, nil)
	if weiter.Wait != nil || weiter.Abort || !hasCode(weiter.Warnings, "betrag_abweichung", sevKritisch) {
		t.Fatalf("weiter muss mit Warnung durch: %+v", weiter)
	}
	weg := runChk(t, runBetragPruefen, nil, base("120.06", "", ""), nil, json.RawMessage(`{"action":"verwerfen"}`), RunMeta{}, nil)
	if !weg.Abort {
		t.Fatal("verwerfen muss abbrechen")
	}

	// 5 Cent auf einen kleinen Bruttobetrag: Cent-Schwelle noch nicht überschritten, 0,5 % schon.
	klein := flds("rechnung", "netto", "6.67", "ust", "1.33", "brutto", "8.05")
	out = runChk(t, runBetragPruefen, nil, klein, nil, nil, RunMeta{}, nil)
	if out.Wait == nil || !hasCode(out.Warnings, "betrag_abweichung", sevKritisch) {
		t.Fatalf("> 0,5 %% muss blockieren: %+v", out.Warnings)
	}

	ust := flds("rechnung", "netto", "100.00", "ust", "25.00", "brutto", "125.00")
	out = runChk(t, runBetragPruefen, nil, ust, nil, nil, RunMeta{}, nil)
	if out.Wait != nil || !hasCode(out.Warnings, "ust_unplausibel", sevWarnung) {
		t.Fatalf("Steuersatz 25: %+v wait=%v", out.Warnings, out.Wait)
	}
	misch := flds("kassenbon", "netto", "100.00", "ust", "11.05", "brutto", "111.05")
	out = runChk(t, runBetragPruefen, nil, misch, nil, nil, RunMeta{}, nil)
	if hasCode(out.Warnings, "ust_unplausibel", "") || out.Wait != nil {
		t.Fatalf("AT-Mischsatz 11,05 %%: %+v", out.Warnings)
	}
	bar := flds("kassenbon", "netto", "100.00", "ust", "20.00", "brutto", "120.00", "gegeben", "150.00", "rueckgeld", "30.00")
	out = runChk(t, runBetragPruefen, nil, bar, nil, nil, RunMeta{}, nil)
	if len(out.Warnings) != 0 {
		t.Fatalf("Wechselgeld passt: %+v", out.Warnings)
	}
	bar = flds("kassenbon", "netto", "100.00", "ust", "20.00", "brutto", "120.00", "gegeben", "150.00", "rueckgeld", "20.00")
	out = runChk(t, runBetragPruefen, nil, bar, nil, nil, RunMeta{}, nil)
	if out.Wait != nil || !hasCode(out.Warnings, "wechselgeld_abweichung", sevWarnung) {
		t.Fatalf("Wechselgeld: %+v wait=%v", out.Warnings, out.Wait)
	}

	iban := base("120.00", "iban", "DE89370400440532013001")
	out = runChk(t, runBetragPruefen, map[string]any{"blockierend": false}, iban, nil, nil, RunMeta{}, nil)
	if out.Wait == nil || !hasCode(out.Warnings, "iban_ungueltig", sevKritisch) {
		t.Fatalf("ungültige IBAN: %+v", out)
	}
	gut := base("120.00", "iban", "DE89 3704 0044 0532 0130 00")
	out = runChk(t, runBetragPruefen, nil, gut, nil, nil, RunMeta{}, nil)
	if len(out.Warnings) != 0 {
		t.Fatalf("gültige IBAN: %+v", out.Warnings)
	}

	uid := base("120.00", "uid", "DE12")
	out = runChk(t, runBetragPruefen, nil, uid, nil, nil, RunMeta{}, nil)
	if out.Wait != nil || !hasCode(out.Warnings, "uid_ungueltig", sevWarnung) {
		t.Fatalf("UID: %+v", out.Warnings)
	}

	korr := runChk(t, runBetragPruefen, nil, base("120.06", "", ""), nil, json.RawMessage(`{"fields":{"brutto":"120.00"}}`), RunMeta{}, nil)
	if korr.Wait != nil || len(korr.Warnings) != 0 {
		t.Fatalf("korrigiertes Brutto: wait=%v %+v", korr.Wait, korr.Warnings)
	}
}

func TestSeitenPruefen(t *testing.T) {
	f := flds("rechnung", "brutto", "10.00")
	text := func(s string) map[string]Value {
		return map[string]Value{"text": {Type: TText, Data: JSON(TextData{Text: s})}}
	}
	out := runChk(t, runSeitenPruefen, nil, f, nil, nil, RunMeta{}, text("Seite 1 von 3"))
	if len(out.Warnings) != 1 || out.Warnings[0].Code != "seiten_fehlen" || out.Wait != nil {
		t.Fatalf("Seite 1 von 3: %+v", out)
	}
	if out.Warnings[0].Detail == "" || out.Warnings[0].Title != "Fehlende Seiten erkannt" {
		t.Fatalf("Detail: %+v", out.Warnings[0])
	}
	out = runChk(t, runSeitenPruefen, map[string]any{"blockierend": true}, f, nil, nil, RunMeta{}, text("Page 2 of 4"))
	if out.Wait == nil || out.Wait.Reason != "seiten_fehlen" {
		t.Fatalf("blockierend: %+v", out.Wait)
	}
	out = runChk(t, runSeitenPruefen, nil, f, nil, nil, RunMeta{}, text("Rechnung 12/2025 und Seite 12/2025"))
	if len(out.Warnings) != 0 {
		t.Fatalf("Jahreszahl darf nicht als Seitenzahl gelten: %+v", out.Warnings)
	}
	out = runChk(t, runSeitenPruefen, nil, f, nil, nil, RunMeta{}, text("Fortsetzung auf Seite 2"))
	if len(out.Warnings) != 1 || out.Warnings[0].Code != "seiten_fehlen" {
		t.Fatalf("Fortsetzung: %+v", out.Warnings)
	}
	out = runChk(t, runSeitenPruefen, nil, f, nil, nil, RunMeta{}, text("Blatt 1 von 1"))
	if len(out.Warnings) != 0 {
		t.Fatalf("vollständiges Blatt: %+v", out.Warnings)
	}
}

type checkKB struct {
	docs []core.KBDocument
}

func (k checkKB) CreateDocument(context.Context, *string, string, string) (core.KBDocument, error) {
	return core.KBDocument{}, nil
}
func (k checkKB) PatchDocument(context.Context, string, *string, *string) error { return nil }
func (k checkKB) PutRendition(context.Context, string, string, []byte, string, any) (core.KBRendition, error) {
	return core.KBRendition{}, nil
}
func (k checkKB) PutFields(context.Context, string, core.KBFieldsWrite) (int, error) { return 1, nil }
func (k checkKB) GetDocument(_ context.Context, id string) (core.KBDocument, error) {
	for _, d := range k.docs {
		if d.ID == id {
			return d, nil
		}
	}
	return core.KBDocument{}, errMissing
}
func (k checkKB) ListDocuments(_ context.Context, typeID string, limit, offset int) ([]core.KBDocument, error) {
	var all []core.KBDocument
	for _, d := range k.docs {
		if typeID == "" || (d.Type != nil && *d.Type == typeID) {
			all = append(all, d)
		}
	}
	if offset >= len(all) {
		return nil, nil
	}
	all = all[offset:]
	if limit > 0 && limit < len(all) {
		all = all[:limit]
	}
	return all, nil
}
func (k checkKB) ListTypes(context.Context) ([]core.KBType, error) { return nil, nil }
func (k checkKB) CreateType(context.Context, string, string, []core.KBSchemaField, string) error {
	return nil
}
func (k checkKB) GetSchema(context.Context, string, int) (core.KBSchema, error) {
	return core.KBSchema{}, errMissing
}
func (k checkKB) PutSchema(context.Context, string, core.KBSchemaChange) (int, error) { return 0, nil }
func (k checkKB) BulkImportDocuments(context.Context, []core.KBBulkDocument) (core.KBBulkResult, error) {
	return core.KBBulkResult{}, nil
}
func (k checkKB) Search(context.Context, string, string, int) ([]core.KBSearchHit, error) {
	return nil, nil
}

var errMissing = errString("fehlt")

type errString string

func (e errString) Error() string { return string(e) }

func kbDoc(id, typ, created string, data map[string]string, details map[string]any) core.KBDocument {
	raw, _ := json.Marshal(details)
	tp := typ
	return core.KBDocument{
		ID: id, Type: &tp, Title: "Beleg " + id, CreatedAt: created,
		Fields: &core.KBFields{Data: data, Details: raw},
	}
}

func TestDuplikatPruefen(t *testing.T) {
	alt := kbDoc("doc_alt", "rechnung", "2026-01-01T00:00:00Z", map[string]string{
		"lieferant": "Holz GmbH", "rechnungsnummer": "R-1", "datum": "2026-01-01", "brutto": "10.00",
	}, map[string]any{"_dateihash": "abc123"})
	kb := checkKB{docs: []core.KBDocument{alt}}
	aktuell := flds("rechnung", "lieferant", "Holz GmbH", "rechnungsnummer", "R-9", "datum", "2026-02-01", "brutto", "11.00")
	out := runChk(t, runDuplikatPruefen, nil, aktuell, kb, nil, RunMeta{FileRef: "blob:abc123", DocID: "doc_neu"}, nil)
	if out.Wait == nil || out.Wait.Reason != "duplikat" || !hasCode(out.Warnings, "duplikat_exakt", sevKritisch) || out.Warnings[0].RefDocID != "doc_alt" {
		t.Fatalf("Dateihash: %+v", out)
	}
	weiter := runChk(t, runDuplikatPruefen, nil, aktuell, kb, json.RawMessage(`{"action":"weiter"}`), RunMeta{FileRef: "blob:abc123"}, nil)
	if weiter.Wait != nil || weiter.Outputs["hinweis"].Type != TFelder {
		t.Fatalf("weiter: %+v", weiter)
	}
	weg := runChk(t, runDuplikatPruefen, nil, aktuell, kb, json.RawMessage(`{"action":"verwerfen"}`), RunMeta{FileRef: "blob:abc123"}, nil)
	if !weg.Abort {
		t.Fatal("verwerfen")
	}

	gleich := flds("rechnung", "lieferant", "holz gmbh", "rechnungsnummer", "R-1", "datum", "2026-03-01", "brutto", "99.00")
	out = runChk(t, runDuplikatPruefen, map[string]any{"dateihash": false}, gleich, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if out.Wait == nil || out.Warnings[0].RefDocID != "doc_alt" {
		t.Fatalf("Rechnungsnummer: %+v", out)
	}
	inhalt := flds("rechnung", "lieferant", "Holz GmbH", "rechnungsnummer", "", "datum", "2026-01-01", "brutto", "10.00")
	out = runChk(t, runDuplikatPruefen, map[string]any{"dateihash": false}, inhalt, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if out.Wait == nil {
		t.Fatalf("Datum und Brutto: %+v", out.Warnings)
	}
	anders := flds("rechnung", "lieferant", "Andere GmbH", "rechnungsnummer", "R-1", "datum", "2026-01-01", "brutto", "10.00")
	out = runChk(t, runDuplikatPruefen, map[string]any{"dateihash": false}, anders, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if len(out.Warnings) != 0 || out.Wait != nil {
		t.Fatalf("anderer Lieferant: %+v", out.Warnings)
	}
	out = runChk(t, runDuplikatPruefen, map[string]any{"dateihash": false, "blockierend": false}, gleich, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if out.Wait != nil || out.Outputs["hinweis"].Type == "" {
		t.Fatalf("nicht blockierend: %+v", out)
	}
}

func TestAenderungPruefen(t *testing.T) {
	alt := kbDoc("doc_alt", "rechnung", "2026-06-01T00:00:00Z", map[string]string{
		"lieferant": "Holz GmbH", "iban": "DE89370400440532013000", "uid": "DE123456789",
		"brutto": "100.00", "netto": "84.03", "ust": "15.97", "waehrung": "EUR",
	}, nil)
	kb := checkKB{docs: []core.KBDocument{alt}}
	wechsel := flds("rechnung", "lieferant", "Holz GmbH", "iban", "AT611904300234573201", "uid", "DE123456789", "brutto", "100.00", "netto", "84.03", "ust", "15.97", "waehrung", "EUR")
	out := runChk(t, runAenderungPruefen, nil, wechsel, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if out.Wait == nil || out.Wait.Reason != "daten_aenderung" || !hasCode(out.Warnings, "iban_geaendert", sevKritisch) {
		t.Fatalf("IBAN-Wechsel: %+v", out)
	}
	frei := runChk(t, runAenderungPruefen, map[string]any{"stammdaten_blockieren": false}, wechsel, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if frei.Wait != nil || !hasCode(frei.Warnings, "iban_geaendert", sevKritisch) {
		t.Fatalf("IBAN ohne Block: %+v", frei)
	}

	plus3 := flds("rechnung", "lieferant", "Holz GmbH", "iban", "DE89370400440532013000", "uid", "DE123456789", "brutto", "103.00", "netto", "84.03", "ust", "15.97", "waehrung", "EUR")
	out = runChk(t, runAenderungPruefen, nil, plus3, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if out.Wait != nil || !hasCode(out.Warnings, "preiserhoehung", sevWarnung) {
		t.Fatalf("+3 %%: %+v", out.Warnings)
	}
	if !strings.Contains(out.Warnings[0].Title, "Preiserhöhung") {
		t.Fatalf("Titel: %s", out.Warnings[0].Title)
	}

	plus30 := flds("rechnung", "lieferant", "Holz GmbH", "iban", "DE89370400440532013000", "uid", "DE123456789", "brutto", "130.00", "netto", "84.03", "ust", "15.97", "waehrung", "EUR")
	out = runChk(t, runAenderungPruefen, nil, plus30, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if out.Wait == nil || !hasCode(out.Warnings, "preis_sprung", sevKritisch) {
		t.Fatalf("+30 %%: %+v", out)
	}

	steuer := flds("rechnung", "lieferant", "Holz GmbH", "iban", "DE89370400440532013000", "uid", "DE123456789", "brutto", "100.00", "netto", "93.46", "ust", "6.54", "waehrung", "EUR")
	out = runChk(t, runAenderungPruefen, nil, steuer, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if out.Wait != nil || !hasCode(out.Warnings, "steuersatz_geaendert", sevWarnung) {
		t.Fatalf("Steuersatz: %+v", out.Warnings)
	}

	uid := flds("rechnung", "lieferant", "Holz GmbH", "iban", "DE89370400440532013000", "uid", "ATU12345678", "brutto", "100.00", "netto", "84.03", "ust", "15.97", "waehrung", "EUR")
	out = runChk(t, runAenderungPruefen, nil, uid, kb, nil, RunMeta{DocID: "doc_neu"}, nil)
	if out.Wait == nil || !hasCode(out.Warnings, "uid_geaendert", sevKritisch) {
		t.Fatalf("UID-Wechsel: %+v", out)
	}
}

func TestTypWeiche(t *testing.T) {
	env := &Env{}
	out, err := runTypWeiche(context.Background(), env, RunInput{Meta: RunMeta{DocType: "rechnung"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.DocType != "rechnung" || out.Outputs["rechnung"].Type != TTyp || len(out.Outputs) != 1 {
		t.Fatalf("Vorgabe Rechnung: %+v", out.Outputs)
	}
	out, err = runTypWeiche(context.Background(), env, RunInput{Meta: RunMeta{DocType: "Angebot"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.DocType != "sonstiges" || out.Outputs["sonstiges"].Type != TTyp {
		t.Fatalf("unbekannter Typ: %+v", out)
	}
	out, err = runTypWeiche(context.Background(), env, RunInput{})
	if err != nil {
		t.Fatal(err)
	}
	if out.DocType != "" || out.Outputs["unsicher"].Type != TTyp || len(out.Outputs) != 1 {
		t.Fatalf("ohne Schlüssel: %+v doc=%q", out.Outputs, out.DocType)
	}
}

func TestWarnungenWerdenAbgelegt(t *testing.T) {
	kb := &stubKB{}
	env := &Env{Deps: core.Deps{KB: kb, Blobs: &memBlobs{}}}
	ref, err := env.Deps.Blobs.Put(context.Background(), []byte("datei"), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	f := flds("rechnung", "brutto", "10.00")
	f.Warnings = []Warning{{Code: "rundung_abweichung", Severity: sevWarnung, Title: "Rundung", Detail: "eins"}}
	_, err = runAblegen(context.Background(), env, RunInput{
		Meta:   RunMeta{RunID: "run_1", WorkflowID: "standard", Version: 1, FileName: "a.jpg", FileRef: ref, Warnings: []Warning{{Code: "duplikat_exakt", Severity: sevKritisch, Title: "Duplikat", Detail: "zwei"}}},
		Inputs: map[string]Value{"felder": {Type: TFelder, Data: JSON(f)}, "original": {Type: TBild, Ref: ref}},
	})
	if err != nil {
		t.Fatal(err)
	}
	stored := kb.docs["doc_1"]
	// PutFields is stubbed without keeping the body. Re-run through a capturing KB.
	cap := &captureKB{stubKB: *kb}
	env.Deps.KB = cap
	_, err = runAblegen(context.Background(), env, RunInput{
		Meta:   RunMeta{RunID: "run_1", WorkflowID: "standard", Version: 1, FileName: "a.jpg", FileRef: ref, Warnings: f.Warnings},
		Inputs: map[string]Value{"felder": {Type: TFelder, Data: JSON(f)}, "original": {Type: TBild, Ref: ref}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var details map[string]any
	if err := json.Unmarshal(cap.details, &details); err != nil {
		t.Fatal(err)
	}
	warns, _ := details["_warnungen"].([]any)
	if len(warns) != 1 {
		t.Fatalf("Warnungen: %#v", details["_warnungen"])
	}
	hash, _ := details["_dateihash"].(string)
	if hash == "" || hash != strings.TrimPrefix(ref, "blob:") {
		t.Fatalf("Hash: %q ref %s", hash, ref)
	}
	_ = stored
}

type captureKB struct {
	stubKB
	details json.RawMessage
}

func (k *captureKB) PutFields(_ context.Context, _ string, in core.KBFieldsWrite) (int, error) {
	k.details = in.Details
	return 1, nil
}

func runRegion(t *testing.T, region string, f Fields) RunOutput {
	t.Helper()
	out, err := runBetragPruefen(context.Background(), &Env{Deps: core.Deps{Settings: mapSettings{core.SettingInvoiceRegion: region}}}, RunInput{
		Inputs: map[string]Value{"felder": {Type: TFelder, Data: JSON(f)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBetragRegionen(t *testing.T) {
	at := flds("rechnung", "netto", "100.00", "ust", "20.00", "brutto", "120.00", "uid", "ATU12345678", "rechnungsnummer", "R-1")
	if out := runRegion(t, "AT", at); len(out.Warnings) != 0 || out.Wait != nil {
		t.Fatalf("AT 20 %%: %+v", out.Warnings)
	}
	deSatz := flds("rechnung", "netto", "100.00", "ust", "19.00", "brutto", "119.00", "uid", "ATU12345678", "rechnungsnummer", "R-1")
	if out := runRegion(t, "AT", deSatz); hasCode(out.Warnings, "ust_unplausibel", "") {
		t.Fatalf("AT 19 %% mit passender Summe ist ein Mischsatz: %+v", out.Warnings)
	}
	ausserhalb := flds("rechnung", "netto", "100.00", "ust", "25.00", "brutto", "125.00", "uid", "ATU12345678", "rechnungsnummer", "R-1")
	if out := runRegion(t, "AT", ausserhalb); out.Wait != nil || !hasCode(out.Warnings, "ust_unplausibel", sevWarnung) {
		t.Fatalf("AT lehnt 25 %% ab: %+v", out.Warnings)
	}
	deMisch := flds("kassenbon", "netto", "100.00", "ust", "12.40", "brutto", "112.40")
	if out := runRegion(t, "DE", deMisch); hasCode(out.Warnings, "ust_unplausibel", "") {
		t.Fatalf("DE-Mischsatz 12,4 %%: %+v", out.Warnings)
	}
	chMisch := flds("kassenbon", "netto", "100.00", "ust", "5.00", "brutto", "105.00")
	if out := runRegion(t, "CH", chMisch); hasCode(out.Warnings, "ust_unplausibel", "") {
		t.Fatalf("CH-Mischsatz 5 %%: %+v", out.Warnings)
	}
	ohneBrutto := flds("rechnung", "netto", "100.00", "ust", "11.05")
	if out := runRegion(t, "AT", ohneBrutto); !hasCode(out.Warnings, "ust_unplausibel", sevWarnung) {
		t.Fatalf("Mischsatz ohne passendes Brutto: %+v", out.Warnings)
	}
	pflicht := flds("rechnung", "netto", "400.00", "ust", "80.00", "brutto", "480.00", "rechnungsnummer", "R-9")
	out := runRegion(t, "AT", pflicht)
	if out.Wait != nil || !hasCode(out.Warnings, "pflichtangabe_fehlt", sevWarnung) || out.Warnings[0].Title != "AT § 11 UStG: Pflichtangabe fehlt" {
		t.Fatalf("AT Pflicht: %+v wait=%v", out.Warnings, out.Wait)
	}
	knapp := flds("rechnung", "netto", "333.33", "ust", "66.67", "brutto", "400.00")
	if out := runRegion(t, "AT", knapp); hasCode(out.Warnings, "pflichtangabe_fehlt", "") {
		t.Fatalf("400 € ist noch Kleinbetrag: %+v", out.Warnings)
	}

	de := flds("rechnung", "netto", "100.00", "ust", "19.00", "brutto", "119.00", "uid", "DE123456789", "rechnungsnummer", "R-2", "leistungszeitraum", "Dezember 2026")
	if out := runRegion(t, "DE", de); len(out.Warnings) != 0 {
		t.Fatalf("DE 19 %%: %+v", out.Warnings)
	}
	ohneZeit := flds("rechnung", "netto", "250.00", "ust", "47.50", "brutto", "297.50", "uid", "DE123456789", "rechnungsnummer", "R-3")
	out = runRegion(t, "DE", ohneZeit)
	if out.Wait != nil || !hasCode(out.Warnings, "pflichtangabe_fehlt", sevWarnung) || out.Warnings[0].Title != "DE § 14 UStG: Pflichtangabe fehlt" {
		t.Fatalf("DE Pflicht: %+v", out.Warnings)
	}
	grenze := flds("rechnung", "netto", "210.08", "ust", "39.92", "brutto", "250.00")
	if out := runRegion(t, "DE", grenze); hasCode(out.Warnings, "pflichtangabe_fehlt", "") {
		t.Fatalf("250 € ist noch Kleinbetrag: %+v", out.Warnings)
	}

	us := flds("rechnung", "netto", "100.00", "ust", "8.50", "brutto", "108.50", "iban", "keine-iban", "uid", "12-3456789")
	if out := runRegion(t, "US", us); len(out.Warnings) != 0 || out.Wait != nil {
		t.Fatalf("US Sales Tax und ohne EU-Pflicht: %+v wait=%v", out.Warnings, out.Wait)
	}
	usHoch := flds("rechnung", "netto", "100.00", "ust", "18.00", "brutto", "118.00")
	if out := runRegion(t, "US", usHoch); !hasCode(out.Warnings, "ust_unplausibel", sevWarnung) {
		t.Fatalf("US über 15 %%: %+v", out.Warnings)
	}

	ch := flds("rechnung", "netto", "100.00", "ust", "8.10", "brutto", "108.10", "uid", "CHE-123.456.789 MWST")
	if out := runRegion(t, "CH", ch); len(out.Warnings) != 0 {
		t.Fatalf("CH 8,1 %%: %+v", out.Warnings)
	}
	eu := flds("rechnung", "netto", "100.00", "ust", "21.00", "brutto", "121.00", "uid", "FRXX1234567")
	if out := runRegion(t, "EU", eu); len(out.Warnings) != 0 {
		t.Fatalf("EU 21 %%: %+v", out.Warnings)
	}
}

func TestPositionenNachrechnen(t *testing.T) {
	passend := flds("rechnung", "netto", "100.00", "ust", "20.00", "brutto", "120.00", "uid", "ATU12345678", "rechnungsnummer", "R-1",
		"positionen", "1 x Beratung = 70,00\n1 x Spesen = 50,00 €")
	if out := runRegion(t, "AT", passend); hasCode(out.Warnings, "positionen_abweichung", "") {
		t.Fatalf("passende Positionen: %+v", out.Warnings)
	}
	ende := flds("kassenbon", "brutto", "25.00", "positionen", "Milch 12,50\nBrot 12.50")
	if out := runRegion(t, "AT", ende); hasCode(out.Warnings, "positionen_abweichung", "") {
		t.Fatalf("Zeilenende: %+v", out.Warnings)
	}
	cent := flds("rechnung", "netto", "100.00", "ust", "20.00", "brutto", "120.00", "uid", "ATU12345678", "rechnungsnummer", "R-1",
		"positionen", "1 x A = 70,00\n1 x B = 50,01")
	out := runRegion(t, "AT", cent)
	if out.Wait != nil || !hasCode(out.Warnings, "positionen_abweichung", sevWarnung) {
		t.Fatalf("1 Cent Position: wait=%v %+v", out.Wait, out.Warnings)
	}
	kritisch := flds("rechnung", "netto", "8.33", "ust", "1.67", "brutto", "10.00", "uid", "ATU12345678", "rechnungsnummer", "R-1",
		"positionen", "1 x A = 6,00\n1 x B = 5,00")
	out = runRegion(t, "AT", kritisch)
	if out.Wait == nil || out.Wait.Reason != "betrag_abweichung" || !hasCode(out.Warnings, "positionen_abweichung", sevKritisch) {
		t.Fatalf("große Positionssumme: wait=%v %+v", out.Wait, out.Warnings)
	}
	eine := flds("rechnung", "brutto", "10.00", "positionen", "1 x nur eine Zeile = 10,00")
	if out := runRegion(t, "AT", eine); hasCode(out.Warnings, "positionen_abweichung", "") {
		t.Fatalf("eine Zeile zählt nicht: %+v", out.Warnings)
	}
}

func TestRegelWeiche(t *testing.T) {
	hoch := flds("rechnung", "brutto", "600.00")
	out := runChk(t, runRegelWeiche, nil, hoch, nil, nil, RunMeta{}, nil)
	if out.Wait == nil || out.Wait.Reason != "regel_pruefung" || !hasCode(out.Warnings, "regel_treffer", sevKritisch) {
		t.Fatalf("über 500: %+v", out)
	}
	if out.Warnings[0].Title != "Vier-Augen-Freigabe erforderlich." {
		t.Fatalf("Titel: %q", out.Warnings[0].Title)
	}
	gleich := flds("rechnung", "brutto", "500")
	out = runChk(t, runRegelWeiche, nil, gleich, nil, nil, RunMeta{}, nil)
	if out.Wait != nil || len(out.Warnings) != 0 {
		t.Fatalf("genau 500 mit > darf nicht treffen: %+v", out)
	}
	mind := runChk(t, runRegelWeiche, map[string]any{"operator": ">=", "blockierend": false}, gleich, nil, nil, RunMeta{}, nil)
	if mind.Wait != nil || !hasCode(mind.Warnings, "regel_treffer", sevWarnung) {
		t.Fatalf(">= ohne Halt: %+v", mind)
	}
	if _, ok := mind.Outputs["hinweis"]; !ok {
		t.Fatal("Hinweis-Ausgang fehlt")
	}
	text := flds("brief", "betreff", "Mahnung Miete")
	enth := runChk(t, runRegelWeiche, map[string]any{"feld": "betreff", "operator": "enthaelt", "wert": "mahnung"}, text, nil, nil, RunMeta{}, nil)
	if enth.Wait == nil || !hasCode(enth.Warnings, "regel_treffer", sevKritisch) {
		t.Fatalf("enthält: %+v", enth)
	}
	leer := flds("rechnung", "brutto", "10")
	fehlt := runChk(t, runRegelWeiche, map[string]any{"feld": "iban", "operator": "fehlt"}, leer, nil, nil, RunMeta{}, nil)
	if fehlt.Wait == nil || fehlt.Wait.Reason != "regel_pruefung" {
		t.Fatalf("fehlt: %+v", fehlt.Wait)
	}
	klein := runChk(t, runRegelWeiche, map[string]any{"operator": "<", "wert": "20", "blockierend": false}, leer, nil, nil, RunMeta{}, nil)
	if klein.Wait != nil || !hasCode(klein.Warnings, "regel_treffer", sevWarnung) {
		t.Fatalf("kleiner: %+v", klein)
	}
	weiter := runChk(t, runRegelWeiche, nil, hoch, nil, json.RawMessage(`{"action":"weiter"}`), RunMeta{}, nil)
	if weiter.Wait != nil || !hasCode(weiter.Warnings, "regel_treffer", sevKritisch) {
		t.Fatalf("weiter: %+v", weiter)
	}
	weg := runChk(t, runRegelWeiche, nil, hoch, nil, json.RawMessage(`{"action":"verwerfen"}`), RunMeta{}, nil)
	if !weg.Abort {
		t.Fatal("verwerfen muss abbrechen")
	}
}
