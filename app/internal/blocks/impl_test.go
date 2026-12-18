package blocks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"skanu/app/internal/core"
	"skanu/app/internal/imaging"
	"skanu/app/internal/vision"
)

func TestTidyValueAndCurrency(t *testing.T) {
	cases := []struct {
		key, in, want string
	}{
		{"waehrung", "EUR 1 Esstisch Eiche 1.240,00 2 Lieferung 120,00 Gesamtbetrag 1.737,60 EUR", "EUR"},
		{"waehrung", "1.737,60EUR", "EUR"},
		{"waehrung", "€", "EUR"},
		{"waehrung", "Euro", "EUR"},
		{"waehrung", "CHF 42.00", "CHF"},
		{"waehrung", "SFr 12,50", "CHF"},
		{"waehrung", "$ 19.99", "USD"},
		{"waehrung", "£10", "GBP"},
		{"waehrung", "ron", "RON"},
		{"waehrung", "EUROPE", ""},
		{"lieferant", "Tischlerei Holzmann GmbH\nWerkstattgasse 12", "Tischlerei Holzmann GmbH"},
	}
	for _, tc := range cases {
		if got := tidyValue(tc.key, tc.in); got != tc.want {
			t.Errorf("tidyValue(%q, %q) = %q, want %q", tc.key, tc.in, got, tc.want)
		}
	}
	long := strings.Repeat("a", 600)
	if len([]rune(tidyValue("betreff", long))) != 200 {
		t.Errorf("betreff nicht auf 200 Zeichen begrenzt")
	}
	if len([]rune(tidyValue("zusammenfassung", long))) != 500 {
		t.Errorf("zusammenfassung nicht auf 500 Zeichen begrenzt")
	}
	if len([]rune(tidyValue("lieferant", long))) != 120 {
		t.Errorf("lieferant nicht auf 120 Zeichen begrenzt")
	}
}

func TestNormalizeAmountAndDate(t *testing.T) {
	cases := []struct {
		dt, in, want string
	}{
		{"betrag", "1,234.56", "1234.56"},
		{"betrag", "1.234,56", "1234.56"},
		{"betrag", "1.737,60 EUR", "1737.60"},
		{"betrag", "1,234,567.89", "1234567.89"},
		{"betrag", "1.234.567,89", "1234567.89"},
		{"betrag", "148,80", "148.80"},
		{"betrag", "148.80", "148.80"},
		{"betrag", "0", "0.00"},
		{"betrag", "0,00", "0.00"},
		{"betrag", "0.00", "0.00"},
		{"betrag", "0.0", "0.00"},
		{"zahl", "0", "0"},
		{"zahl", "0,00", "0"},
		{"zahl", "0.00", "0"},
		{"betrag", "", ""},
		{"betrag", "-42,50 €", "-42.50"},
		{"betrag", "1,234,567", "1234567"},
		{"betrag", "1.234.567", "1234567"},
		{"datum", "11.12.2026", "2026-12-11"},
		{"datum", "11.12.26", "2026-12-11"},
		{"datum", "2026-12-11", "2026-12-11"},
	}
	for _, tc := range cases {
		if got := normalize(tc.dt, tc.in); got != tc.want {
			t.Errorf("normalize(%q, %q) = %q, want %q", tc.dt, tc.in, got, tc.want)
		}
	}
}

type memBlobs struct {
	mu sync.Mutex
	m  map[string][]byte
	n  int
}

func (b *memBlobs) Put(_ context.Context, data []byte, _ string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string][]byte{}
	}
	b.n++
	ref := fmt.Sprintf("blob:test-%d", b.n)
	b.m[ref] = data
	return ref, nil
}
func (b *memBlobs) Get(_ context.Context, ref string) ([]byte, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok := b.m[ref]
	if !ok {
		return nil, "", errors.New("not found")
	}
	return d, "image/jpeg", nil
}

type mapSettings map[string]string

func (s mapSettings) Get(k string) string { return s[k] }

type stubKB struct {
	creates    int
	renditions int
	failFields bool
	docs       map[string]core.KBDocument
	lastTitle  string
	lastFields core.KBFieldsWrite
	schemas    map[string]core.KBSchema
}

func (k *stubKB) CreateDocument(_ context.Context, typeID *string, title, sourceName string) (core.KBDocument, error) {
	k.creates++
	k.lastTitle = title
	id := "doc_1"
	d := core.KBDocument{ID: id, Type: typeID, Title: title, SourceName: sourceName, Renditions: map[string][]core.KBRendition{}}
	if k.docs == nil {
		k.docs = map[string]core.KBDocument{}
	}
	k.docs[id] = d
	return d, nil
}
func (k *stubKB) PatchDocument(context.Context, string, *string, *string) error { return nil }
func (k *stubKB) PutRendition(_ context.Context, docID, kind string, data []byte, mime string, _ any) (core.KBRendition, error) {
	k.renditions++
	d := k.docs[docID]
	r := core.KBRendition{Version: 1, Mime: mime, Size: int64(len(data))}
	d.Renditions[kind] = append(d.Renditions[kind], r)
	k.docs[docID] = d
	return r, nil
}
func (k *stubKB) PutFields(_ context.Context, _ string, in core.KBFieldsWrite) (int, error) {
	k.lastFields = in
	if k.failFields {
		return 0, errors.New("kb busy")
	}
	return 1, nil
}
func (k *stubKB) GetDocument(_ context.Context, id string) (core.KBDocument, error) {
	d, ok := k.docs[id]
	if !ok {
		return core.KBDocument{}, errors.New("missing")
	}
	return d, nil
}
func (k *stubKB) ListDocuments(context.Context, string, int, int) ([]core.KBDocument, error) {
	return nil, nil
}
func (k *stubKB) ListTypes(context.Context) ([]core.KBType, error) {
	return []core.KBType{{ID: "rechnung", Label: "Rechnung"}, {ID: "sonstiges", Label: "Sonstiges"}}, nil
}
func (k *stubKB) CreateType(context.Context, string, string, []core.KBSchemaField, string) error {
	return nil
}
func (k *stubKB) GetSchema(_ context.Context, typeID string, _ int) (core.KBSchema, error) {
	if sc, ok := k.schemas[typeID]; ok {
		return sc, nil
	}
	switch typeID {
	case "rechnung":
		return core.KBSchema{TypeID: "rechnung", Version: 1, Fields: []core.KBSchemaField{
			{Key: "lieferant", Label: "Lieferant", Datatype: "text", Required: true},
			{Key: "waehrung", Label: "Währung", Datatype: "text"},
		}}, nil
	case "sonstiges":
		return core.KBSchema{TypeID: "sonstiges", Version: 1, Fields: []core.KBSchemaField{
			{Key: "titel", Label: "Titel", Datatype: "text"},
		}}, nil
	case "brief":
		return core.KBSchema{TypeID: "brief", Version: 1, Fields: []core.KBSchemaField{
			{Key: "absender", Label: "Absender", Datatype: "text"},
			{Key: "datum", Label: "Datum", Datatype: "datum"},
			{Key: "betreff", Label: "Betreff", Datatype: "text"},
			{Key: "frist", Label: "Frist", Datatype: "text"},
		}}, nil
	}
	return core.KBSchema{}, errors.New("unknown")
}
func (k *stubKB) PutSchema(context.Context, string, core.KBSchemaChange) (int, error) { return 0, nil }
func (k *stubKB) BulkImportDocuments(context.Context, []core.KBBulkDocument) (core.KBBulkResult, error) {
	return core.KBBulkResult{}, nil
}
func (k *stubKB) Search(context.Context, string, string, int) ([]core.KBSearchHit, error) {
	return nil, nil
}

func makeTestJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 80, 80))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{240, 240, 240, 255}), image.Point{}, draw.Src)
	b, err := imaging.EncodeJPEG(img, 85)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestKontrastUndSchaerfen(t *testing.T) {
	for _, typ := range []string{"eingang", "eingang_kamera", "eingang_ordner"} {
		if Specs[typ].Category != "eingang" {
			t.Fatalf("%s.category = %q", typ, Specs[typ].Category)
		}
	}
	if Specs["kontrast"].Category != "nachbearbeitung" || Specs["schaerfen"].Category != "nachbearbeitung" || Specs["bereinigen"].Category != "nachbearbeitung" {
		t.Fatal("Nachbearbeitung ohne category")
	}
	cam := Specs["eingang_kamera"]
	if cam.Label != "Kamera-Feed" || len(cam.Inputs) != 0 || cam.Outputs[0].Label != "Aufnahme" {
		t.Fatalf("eingang_kamera: %+v", cam)
	}
	if cam.Param("trigger").Default != "rahmen_stabil" || cam.Param("intervall_s").Default != 3.0 || cam.Param("aktiv").Default != false {
		t.Fatalf("kamera-params: %+v", cam.Params)
	}
	ord := Specs["eingang_ordner"]
	if ord.Label != "Ordner / Webhook" || ord.Outputs[0].Label != "Datei" || ord.Param("trigger").Default != "neue_datei" || ord.Param("pfad").Default != "/inbox" {
		t.Fatalf("eingang_ordner: %+v", ord)
	}
	if _, ok := Specs["entzerren"]; !ok {
		t.Fatal("entzerren fehlt")
	}
	if _, ok := Specs["bereinigen"]; !ok {
		t.Fatal("bereinigen fehlt")
	}

	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			img.Set(x, y, color.RGBA{uint8(40 + x*4), uint8(20 + y*3), 180, 255})
		}
	}
	raw, err := imaging.EncodeJPEG(img, 90)
	if err != nil {
		t.Fatal(err)
	}
	blobs := &memBlobs{}
	ref, _ := blobs.Put(context.Background(), raw, "image/jpeg")
	env := &Env{Deps: core.Deps{Blobs: blobs}}
	in := RunInput{Inputs: map[string]Value{"bild": {Type: TBild, Ref: ref}}, Params: map[string]any{"graustufen": true, "kontrast": 1.6, "schwarzweiss": false}}
	out, err := runKontrast(context.Background(), env, in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Outputs["bild"].Type != TBild || out.Outputs["bild"].Ref == "" || !strings.Contains(out.Note, "Kontrast") {
		t.Fatalf("kontrast: %+v", out)
	}
	jpg, _, err := blobs.Get(context.Background(), out.Outputs["bild"].Ref)
	if err != nil {
		t.Fatal(err)
	}
	got, err := imaging.Decode(jpg, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	rr, gg, bb, _ := got.At(8, 8).RGBA()
	delta := func(a, b uint32) uint32 {
		if a > b {
			return a - b
		}
		return b - a
	}
	if delta(rr, gg) > 800 || delta(gg, bb) > 800 {
		t.Fatalf("kontrast liefert kein Graustufenbild: %d %d %d", rr, gg, bb)
	}
	in.Inputs["bild"] = out.Outputs["bild"]
	in.Params = map[string]any{"schaerfen": true, "schatten": false}
	sharp, err := runSchaerfen(context.Background(), env, in)
	if err != nil {
		t.Fatal(err)
	}
	if sharp.Outputs["bild"].Ref == "" || sharp.Note != "Geschärft." {
		t.Fatalf("schaerfen: %+v", sharp)
	}
	passive, err := runPassiverEingang(context.Background(), env, RunInput{Params: map[string]any{"aktiv": false}})
	if err != nil || passive.Note != "Passiver Trigger-Eingang" || len(passive.Outputs) != 0 {
		t.Fatalf("passiver Eingang: %+v %v", passive, err)
	}
	reg := New(core.Deps{Blobs: blobs})
	for _, typ := range []string{"eingang_kamera", "eingang_ordner", "kontrast", "schaerfen", "bereinigen"} {
		if reg[typ] == nil {
			t.Fatalf("Registry ohne %s", typ)
		}
	}
}

func TestRunFelderShortOCRSendsImage(t *testing.T) {
	var sawImageOnExtract bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		qs := req["questions"].(map[string]any)
		if _, hasLieferant := qs["lieferant"]; hasLieferant {
			if q := qs["lieferant"].(map[string]any); q["type"] != "box" {
				if imgs, ok := req["images"].([]any); ok && len(imgs) == 1 {
					sawImageOnExtract = true
				}
				io.WriteString(w, `{"answers":{"lieferant":{"type":"text","text":"Holzmann GmbH","found":0.95},"waehrung":{"type":"text","text":"EUR 1 Esstisch 1.737,60 EUR","found":0.9}}}`)
				return
			}
			io.WriteString(w, `{"answers":{"lieferant":{"type":"box","box":null,"found":0.1},"waehrung":{"type":"box","box":null,"found":0.1}}}`)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()

	blobs := &memBlobs{}
	ref, _ := blobs.Put(context.Background(), makeTestJPEG(t), "image/jpeg")
	env := &Env{Deps: core.Deps{
		Blobs: blobs,
		KB:    &stubKB{},
		Settings: mapSettings{
			core.SettingLiquidAPIKey:  "test-key",
			core.SettingLiquidBaseURL: srv.URL,
		},
	}}
	out, err := runFelder(context.Background(), env, RunInput{
		Meta:   RunMeta{RunID: "run_1", DocType: "rechnung"},
		Params: map[string]any{"schema": "auto", "schwelle": 0.8},
		Inputs: map[string]Value{
			"bild": {Type: TBild, Ref: ref},
			"text": {Type: TText, Data: JSON(TextData{Text: "kurz 123"})}, // < 20 Zeichen!
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawImageOnExtract {
		t.Fatal("bei OCR-Text < 20 Zeichen muss das Bild an Extract mitgesendet werden")
	}
	v, ok := out.Outputs["sicher"]
	if !ok {
		t.Fatalf("erwartet Ausgang sicher, erhalten %+v", out)
	}
	f := readFields(v)
	if f.Fields["waehrung"].Value != "EUR" {
		t.Fatalf("waehrung nicht normalisiert: %q", f.Fields["waehrung"].Value)
	}
}

func TestRunAblegenIdempotent(t *testing.T) {
	blobs := &memBlobs{}
	ref, _ := blobs.Put(context.Background(), makeTestJPEG(t), "image/jpeg")
	kb := &stubKB{failFields: true}
	env := &Env{Deps: core.Deps{Blobs: blobs, KB: kb}}
	savedDocID := ""
	meta := RunMeta{
		RunID: "run_idem", WorkflowID: "rechnung", Version: 1, DocType: "rechnung", FileName: "r.jpg",
		SaveDocID: func(_ context.Context, id string) error {
			savedDocID = id
			return nil
		},
	}
	inputs := map[string]Value{
		"felder":   {Type: TFelder, Data: JSON(Fields{DocType: "rechnung", SchemaVersion: 1, Fields: map[string]Field{"lieferant": {Value: "Test", Confidence: 1}}})},
		"original": {Type: TBild, Ref: ref},
	}
	if _, err := runAblegen(context.Background(), env, RunInput{Meta: meta, NodeID: "ablegen", Inputs: inputs}); err == nil {
		t.Fatal("erster Aufruf mit kaputtem PutFields hätte fehlschlagen müssen")
	}
	if savedDocID != "doc_1" || kb.creates != 1 {
		t.Fatalf("docID nach CreateDocument nicht gesichert: id=%q creates=%d", savedDocID, kb.creates)
	}
	// Wiederanlauf mit gesicherter DocID: kein zweites CreateDocument und keine doppelte Rendition!
	kb.failFields = false
	meta.DocID = savedDocID
	out, err := runAblegen(context.Background(), env, RunInput{Meta: meta, NodeID: "ablegen", Inputs: inputs})
	if err != nil {
		t.Fatalf("Wiederanlauf fehlgeschlagen: %v", err)
	}
	if out.DocID != "doc_1" || kb.creates != 1 || kb.renditions != 1 {
		t.Fatalf("Doppelanlage beim Wiederanlauf: docID=%q creates=%d renditions=%d", out.DocID, kb.creates, kb.renditions)
	}
}

func TestAblegenTitelSlugAbteilung(t *testing.T) {
	blobs := &memBlobs{}
	ref, _ := blobs.Put(context.Background(), makeTestJPEG(t), "image/jpeg")
	kb := &stubKB{}
	env := &Env{Deps: core.Deps{Blobs: blobs, KB: kb}}
	f := Fields{DocType: "rechnung", SchemaVersion: 1, Fields: map[string]Field{
		"lieferant":       {Value: "Wienfluss Spedition OG", Confidence: 1},
		"rechnungsnummer": {Value: "2026-0412", Confidence: 1},
		"datum":           {Value: "2026-11-12", Confidence: 1},
		"brutto":          {Value: "7931.82", Confidence: 1},
		"waehrung":        {Value: "EUR", Confidence: 1},
	}}
	_, err := runAblegen(context.Background(), env, RunInput{
		Meta:   RunMeta{RunID: "run_slug", WorkflowID: "standard", Version: 1, FileName: "scan.jpg", FileRef: ref, Abteilung: "Buchhaltung", Mitarbeiter: "Anna Klein (AK)"},
		NodeID: "ablegen",
		Inputs: map[string]Value{
			"felder":   {Type: TFelder, Data: JSON(f)},
			"original": {Type: TBild, Ref: ref},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if kb.lastTitle != "Wienfluss Spedition OG · RE-2026-0412 (7.931,82 €)" {
		t.Fatalf("titel %q", kb.lastTitle)
	}
	var det map[string]any
	if err := json.Unmarshal(kb.lastFields.Details, &det); err != nil {
		t.Fatal(err)
	}
	if det["_slug"] != "2026-11-12_wienfluss-spedition_re-2026-0412" {
		t.Fatalf("slug %v", det["_slug"])
	}
	if det["_abteilung"] != "Buchhaltung" || det["_mitarbeiter"] != "Anna Klein (AK)" {
		t.Fatalf("meta %v", det)
	}
}

func TestRunTextGrokOCR(t *testing.T) {
	wantText := "RECHNUNG Nr. 2026-042\nTischlerei Holzmann GmbH\nGesamtbetrag 1.737,60 EUR"

	var gotPath, gotAuth string
	var gotReq map[string]any
	grokSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		gotReq = nil
		if err := json.Unmarshal(body, &gotReq); err != nil {
			t.Errorf("Anfrage kein JSON: %v", err)
		}
		b, _ := json.Marshal(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"role": "assistant", "content": wantText},
			}},
		})
		w.Write(b)
	}))
	defer grokSrv.Close()

	blobs := &memBlobs{}
	ref, _ := blobs.Put(context.Background(), makeTestJPEG(t), "image/jpeg")

	t.Run("provider grok mit Vorgabemodell", func(t *testing.T) {
		env := &Env{Deps: core.Deps{
			Blobs: blobs,
			Settings: mapSettings{
				core.SettingLLMBaseURL: grokSrv.URL + "/v1",
				core.SettingLLMAPIKey:  "xai-test-key",
				core.SettingOCRModel:   "lfm3-vl-2b", // kein grok-* -> Fallback auf grok-4.20-non-reasoning
			},
		}}
		out, err := runText(context.Background(), env, RunInput{
			Meta:   RunMeta{RunID: "run_grok_1", FileRef: ref},
			Params: map[string]any{"provider": "grok", "sprache": "de"},
			Inputs: map[string]Value{"bild": {Type: TBild, Ref: ref}},
		})
		if err != nil {
			t.Fatal(err)
		}
		td := readText(out.Outputs["text"])
		if td.Provider != "grok" || td.Text != wantText {
			t.Fatalf("TextData=%+v, erwartet provider=grok und Text %q", td, wantText)
		}
		if gotPath != "/v1/chat/completions" || gotAuth != "Bearer xai-test-key" {
			t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
		}
		if gotReq["model"] != vision.DefaultGrokOCRModel {
			t.Errorf("model=%v, erwartet %q", gotReq["model"], vision.DefaultGrokOCRModel)
		}
		if gotReq["temperature"].(float64) != 0 || gotReq["max_tokens"].(float64) != 2048 {
			t.Errorf("temperature=%v max_tokens=%v", gotReq["temperature"], gotReq["max_tokens"])
		}
		content := gotReq["messages"].([]any)[0].(map[string]any)["content"].([]any)
		if content[0].(map[string]any)["text"].(string) != vision.OCRPrompt("de") {
			t.Errorf("Prompt=%q, erwartet %q", content[0].(map[string]any)["text"], vision.OCRPrompt("de"))
		}
		imgURL := content[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
		if !strings.HasPrefix(imgURL, "data:image/jpeg;base64,") {
			t.Errorf("image_url ohne JPEG-Data-URL: %q", imgURL[:min(40, len(imgURL))])
		}
	})

	t.Run("provider grok nutzt ocrModel wenn es mit grok- beginnt", func(t *testing.T) {
		env := &Env{Deps: core.Deps{
			Blobs: blobs,
			Settings: mapSettings{
				core.SettingLLMBaseURL: grokSrv.URL + "/v1",
				core.SettingLLMAPIKey:  "xai-test-key",
				core.SettingOCRModel:   "grok-4.20-vision",
			},
		}}
		out, err := runText(context.Background(), env, RunInput{
			Meta:   RunMeta{RunID: "run_grok_2", FileRef: ref},
			Params: map[string]any{"provider": "grok", "sprache": "de"},
			Inputs: map[string]Value{"bild": {Type: TBild, Ref: ref}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if readText(out.Outputs["text"]).Provider != "grok" || gotReq["model"] != "grok-4.20-vision" {
			t.Fatalf("model=%v provider=%q", gotReq["model"], readText(out.Outputs["text"]).Provider)
		}
	})

	t.Run("provider grok ohne Schlüssel", func(t *testing.T) {
		env := &Env{Deps: core.Deps{Blobs: blobs, Settings: mapSettings{}}}
		out, err := runText(context.Background(), env, RunInput{
			Meta:   RunMeta{RunID: "run_grok_nokey", FileRef: ref},
			Params: map[string]any{"provider": "grok"},
			Inputs: map[string]Value{"bild": {Type: TBild, Ref: ref}},
		})
		if err != nil {
			t.Fatal(err)
		}
		td := readText(out.Outputs["text"])
		if td.Provider != "keiner" || td.Text != "" {
			t.Fatalf("erwartet provider=keiner ohne Schlüssel, bekam %+v", td)
		}
	})

	t.Run("provider auto fällt auf grok zurück", func(t *testing.T) {
		failLiquid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"bad key"}`)
		}))
		defer failLiquid.Close()

		env := &Env{Deps: core.Deps{
			Blobs: blobs,
			Settings: mapSettings{
				core.SettingLiquidBaseURL: failLiquid.URL,
				core.SettingLiquidAPIKey:  "bad-liquid",
				core.SettingLLMBaseURL:    grokSrv.URL + "/v1",
				core.SettingLLMAPIKey:     "xai-test-key",
			},
		}}
		out, err := runText(context.Background(), env, RunInput{
			Meta:   RunMeta{RunID: "run_auto", FileRef: ref},
			Params: map[string]any{"provider": "auto", "sprache": "de"},
			Inputs: map[string]Value{"bild": {Type: TBild, Ref: ref}},
		})
		if err != nil {
			t.Fatal(err)
		}
		td := readText(out.Outputs["text"])
		if td.Provider != "grok" || td.Text != wantText {
			t.Fatalf("auto-Fallback auf grok fehlgeschlagen: %+v", td)
		}
	})

	t.Run("provider liquid Standard bleibt intakt", func(t *testing.T) {
		var liqModel, liqPath string
		liqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			liqPath = r.URL.Path
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			liqModel, _ = req["model"].(string)
			b, _ := json.Marshal(map[string]any{
				"choices": []any{map[string]any{
					"message": map[string]any{"role": "assistant", "content": wantText},
				}},
			})
			w.Write(b)
		}))
		defer liqSrv.Close()

		env := &Env{Deps: core.Deps{
			Blobs: blobs,
			Settings: mapSettings{
				core.SettingLiquidBaseURL: liqSrv.URL,
				core.SettingLiquidAPIKey:  "liq-key",
			},
		}}
		out, err := runText(context.Background(), env, RunInput{
			Meta:   RunMeta{RunID: "run_liq", FileRef: ref},
			Params: map[string]any{"sprache": "de"},
			Inputs: map[string]Value{"bild": {Type: TBild, Ref: ref}},
		})
		if err != nil {
			t.Fatal(err)
		}
		td := readText(out.Outputs["text"])
		if td.Provider != "liquid" || td.Text != wantText || liqModel != "lfm3-vl-2b" || liqPath != "/openai/v1/chat/completions" {
			t.Fatalf("liquid-Standard kaputt: td=%+v model=%q path=%q", td, liqModel, liqPath)
		}
	})
}

// writeFieldAnswers antwortet auf eine d1-Anfrage. Box-Fragen bleiben leer.
func writeFieldAnswers(w http.ResponseWriter, req map[string]any, fields map[string]struct {
	text  string
	found float64
}) {
	qs, _ := req["questions"].(map[string]any)
	var parts []string
	for name, raw := range qs {
		q, _ := raw.(map[string]any)
		if q["type"] == "box" {
			parts = append(parts, fmt.Sprintf(`%q:{"type":"box","box":null,"found":0.1}`, name))
			continue
		}
		a := fields[name]
		text, _ := json.Marshal(a.text)
		if a.text == "" {
			text = []byte("null")
		}
		parts = append(parts, fmt.Sprintf(`%q:{"type":"text","text":%s,"found":%g}`, name, text, a.found))
	}
	io.WriteString(w, `{"answers":{`+strings.Join(parts, ",")+`}}`)
}

func TestRunFelderOhnePflichtfelder(t *testing.T) {
	type ans struct {
		text  string
		found float64
	}
	run := func(t *testing.T, fields map[string]ans, schwelle float64) RunOutput {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			flat := map[string]struct {
				text  string
				found float64
			}{}
			for k, v := range fields {
				flat[k] = struct {
					text  string
					found float64
				}{v.text, v.found}
			}
			writeFieldAnswers(w, req, flat)
		}))
		defer srv.Close()
		blobs := &memBlobs{}
		ref, _ := blobs.Put(context.Background(), makeTestJPEG(t), "image/jpeg")
		env := &Env{Deps: core.Deps{
			Blobs: blobs,
			KB:    &stubKB{},
			Settings: mapSettings{
				core.SettingLiquidAPIKey:  "test-key",
				core.SettingLiquidBaseURL: srv.URL,
			},
		}}
		out, err := runFelder(context.Background(), env, RunInput{
			Meta:   RunMeta{RunID: "run_brief", DocType: "brief"},
			Params: map[string]any{"schema": "auto", "schwelle": schwelle},
			Inputs: map[string]Value{
				"bild": {Type: TBild, Ref: ref},
				"text": {Type: TText, Data: JSON(TextData{Text: "Absender Müller, Datum 11.12.2026, der Rest des Briefes."})},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	t.Run("nur gefundene Felder", func(t *testing.T) {
		out := run(t, map[string]ans{
			"absender": {"Müller GmbH", 0.98},
			"datum":    {"11.12.2026", 1},
			"betreff":  {"", 0},
			"frist":    {"", 0},
		}, 0.70)
		v, ok := out.Outputs["sicher"]
		if !ok {
			t.Fatalf("fehlende optionale Felder dürfen nicht zur Rückfrage führen: %+v", out)
		}
		f := readFields(v)
		if f.Confidence < 0.98 || f.Confidence > 0.991 {
			t.Fatalf("Sicherheit = %.3f, erwartet Schnitt aus 0,98 und 1,00", f.Confidence)
		}
	})
	t.Run("nichts gefunden", func(t *testing.T) {
		out := run(t, map[string]ans{
			"absender": {"", 0.1},
			"datum":    {"", 0.2},
			"betreff":  {"", 0},
			"frist":    {"", 0},
		}, 0.70)
		v, ok := out.Outputs["unsicher"]
		if !ok || readFields(v).Reason != "feld_unsicher" {
			t.Fatalf("ohne jedes Fundstück muss unsicher kommen: %+v", out)
		}
	})
	t.Run("schnitt unter schwelle", func(t *testing.T) {
		out := run(t, map[string]ans{
			"absender": {"Müller", 0.55},
			"datum":    {"", 0.1},
			"betreff":  {"", 0},
			"frist":    {"", 0},
		}, 0.70)
		v, ok := out.Outputs["unsicher"]
		if !ok || readFields(v).Reason != "feld_unsicher" || readFields(v).Confidence != 0.55 {
			t.Fatalf("Schnitt 0,55 unter 0,70: %+v", out)
		}
	})
	t.Run("nicht vorhanden nur bei hoher Sicherheit", func(t *testing.T) {
		out := run(t, map[string]ans{
			"absender": {"Müller", 0.9},
			"datum":    {"11.12.2026", 0.9},
			"betreff":  {"", 0.40},
			"frist":    {"", 0.92},
		}, 0.70)
		f := readFields(out.Outputs["sicher"])
		if !f.NotPresent["frist"] || f.NotPresent["betreff"] || f.NotPresent["absender"] {
			t.Fatalf("nicht vorhanden: %v", f.NotPresent)
		}
	})
}

func TestRunFelderBildFallbackPflichtfeld(t *testing.T) {
	var imageCalls int
	var imageKeys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		qs, _ := req["questions"].(map[string]any)
		imgs, _ := req["images"].([]any)
		fields := map[string]struct {
			text  string
			found float64
		}{
			"lieferant": {"", 0.1},
			"waehrung":  {"EUR", 0.9},
		}
		if len(imgs) > 0 {
			var keys []string
			for k, raw := range qs {
				q, _ := raw.(map[string]any)
				if q["type"] != "box" {
					keys = append(keys, k)
				}
			}
			if len(keys) > 0 {
				imageCalls++
				imageKeys = keys
				fields = map[string]struct {
					text  string
					found float64
				}{
					"lieferant": {"Seitenleiste GmbH", 0.96},
				}
			}
		}
		writeFieldAnswers(w, req, fields)
	}))
	defer srv.Close()

	blobs := &memBlobs{}
	ref, _ := blobs.Put(context.Background(), makeTestJPEG(t), "image/jpeg")
	env := &Env{Deps: core.Deps{
		Blobs: blobs,
		KB:    &stubKB{},
		Settings: mapSettings{
			core.SettingLiquidAPIKey:  "test-key",
			core.SettingLiquidBaseURL: srv.URL,
		},
	}}
	text := "Rechnung ohne sichtbaren Absender im Fließtext, Betrag 1.234,00 EUR."
	out, err := runFelder(context.Background(), env, RunInput{
		Meta:   RunMeta{RunID: "run_seite", DocType: "rechnung"},
		Params: map[string]any{"schema": "auto", "schwelle": 0.8},
		Inputs: map[string]Value{
			"bild": {Type: TBild, Ref: ref},
			"text": {Type: TText, Data: JSON(TextData{Text: text})},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if imageCalls != 1 || len(imageKeys) != 1 || imageKeys[0] != "lieferant" {
		t.Fatalf("Nachfass mit Bild: aufrufe=%d felder=%v", imageCalls, imageKeys)
	}
	v, ok := out.Outputs["sicher"]
	if !ok {
		t.Fatalf("erwartet sicher nach Bild-Nachfass: %+v", out)
	}
	if got := readFields(v).Fields["lieferant"].Value; got != "Seitenleiste GmbH" {
		t.Fatalf("lieferant = %q", got)
	}

	imageCalls = 0
	srvFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if imgs, _ := req["images"].([]any); len(imgs) > 0 {
			if qs, _ := req["questions"].(map[string]any); len(qs) > 0 {
				for _, raw := range qs {
					q, _ := raw.(map[string]any)
					if q["type"] != "box" {
						imageCalls++
						break
					}
				}
			}
		}
		writeFieldAnswers(w, req, map[string]struct {
			text  string
			found float64
		}{
			"lieferant": {"Holzmann GmbH", 0.95},
			"waehrung":  {"EUR", 0.9},
		})
	}))
	defer srvFound.Close()
	env.Deps.Settings = mapSettings{
		core.SettingLiquidAPIKey:  "test-key",
		core.SettingLiquidBaseURL: srvFound.URL,
	}
	out, err = runFelder(context.Background(), env, RunInput{
		Meta:   RunMeta{RunID: "run_ok", DocType: "rechnung"},
		Params: map[string]any{"schema": "auto", "schwelle": 0.8},
		Inputs: map[string]Value{
			"bild": {Type: TBild, Ref: ref},
			"text": {Type: TText, Data: JSON(TextData{Text: text})},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if imageCalls != 0 {
		t.Fatalf("vollständiges Pflichtfeld darf keinen Bild-Nachfass auslösen, aufrufe=%d", imageCalls)
	}
	if _, ok := out.Outputs["sicher"]; !ok {
		t.Fatalf("erwartet sicher: %+v", out)
	}
}

func TestSegmentierenSchwellen(t *testing.T) {
	blobs := &memBlobs{}
	pdfRef, _ := blobs.Put(context.Background(), []byte("%PDF-1.4\n"), "application/pdf")
	imgRef, _ := blobs.Put(context.Background(), makeTestJPEG(t), "image/jpeg")

	run := func(t *testing.T, isDoc, blurry, complete float64, docType string) RunOutput {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"answers":{"dokument":{"type":"box","box":null,"found":0.2,"confidence":0.2},"ist_dokument":{"type":"noul","noul":%g},"unscharf":{"type":"noul","noul":%g},"vollstaendig":{"type":"noul","noul":%g}}}`, isDoc, blurry, complete)
		}))
		defer srv.Close()
		env := &Env{Deps: core.Deps{
			Blobs: blobs,
			Settings: mapSettings{
				core.SettingLiquidAPIKey:  "test-key",
				core.SettingLiquidBaseURL: srv.URL,
			},
		}}
		out, err := runSegmentieren(context.Background(), env, RunInput{
			Meta:   RunMeta{FileRef: pdfRef, DocType: docType},
			Params: map[string]any{"modell": "auto", "min_sicherheit": 0.5},
			Inputs: map[string]Value{"bild": {Type: TBild, Ref: imgRef}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	reason := func(out RunOutput) string {
		if out.Wait == nil {
			return ""
		}
		return out.Wait.Reason
	}

	if got := reason(run(t, 0.99, 0.78, 0.94, "")); got != "" {
		t.Fatalf("unscharf 0,78 muss durch: %q", got)
	}
	if got := reason(run(t, 0.99, 0.86, 0.94, "")); got != "unscharf" {
		t.Fatalf("unscharf 0,86: %q", got)
	}
	if got := reason(run(t, 0.99, 0.85, 0.94, "")); got != "" {
		t.Fatalf("unscharf genau 0,85 muss durch: %q", got)
	}
	if got := reason(run(t, 0.29, 0.1, 0.9, "")); got != "kein_dokument" {
		t.Fatalf("kein Dokument 0,29: %q", got)
	}
	if got := reason(run(t, 0.30, 0.1, 0.9, "")); got != "" {
		t.Fatalf("ist Dokument 0,30 muss durch: %q", got)
	}
	if got := reason(run(t, 0.43, 0.1, 0.9, "")); got != "" {
		t.Fatalf("ist Dokument 0,43 muss durch: %q", got)
	}
	if got := reason(run(t, 0.29, 0.1, 0.9, "kassenbon")); got != "" {
		t.Fatalf("Vorstufe kassenbon überspringt kein_dokument: %q", got)
	}
	if got := reason(run(t, 0.9, 0.1, 0.33, "")); got != "" {
		t.Fatalf("vollständig 0,33 muss durch: %q", got)
	}
	if got := reason(run(t, 0.9, 0.1, 0.25, "")); got != "" {
		t.Fatalf("vollständig genau 0,25 muss durch: %q", got)
	}
	cut := run(t, 0.9, 0.1, 0.24, "")
	if got := reason(cut); got != "" {
		t.Fatalf("abgeschnitten 0,24 darf nicht anhalten: %q", got)
	}
	if _, ok := cut.Outputs["umriss"]; !ok || len(cut.Warnings) != 1 || cut.Warnings[0].Code != "rand_abgeschnitten" {
		t.Fatalf("knapper Rand nur als Hinweis: %+v", cut)
	}
	if cut.Warnings[0].Title != "Rand möglicherweise angeschnitten" {
		t.Fatalf("Titel: %+v", cut.Warnings[0])
	}
}

func TestRunFelderSicherNichtVorhanden(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		qs, _ := req["questions"].(map[string]any)
		var parts []string
		for name, raw := range qs {
			q, _ := raw.(map[string]any)
			if q["type"] == "box" {
				parts = append(parts, fmt.Sprintf(`%q:{"type":"box","box":null,"found":0.1}`, name))
				continue
			}
			switch name {
			case "lieferant":
				parts = append(parts, `"lieferant":{"type":"text","text":"ACME","found":0.95}`)
			case "waehrung":
				parts = append(parts, `"waehrung":{"type":"text","text":null,"found":0.08,"confidence":0.93}`)
			default:
				parts = append(parts, fmt.Sprintf(`%q:{"type":"text","text":null,"found":0.1}`, name))
			}
		}
		io.WriteString(w, `{"answers":{`+strings.Join(parts, ",")+`}}`)
	}))
	defer srv.Close()
	blobs := &memBlobs{}
	ref, _ := blobs.Put(context.Background(), makeTestJPEG(t), "image/jpeg")
	env := &Env{Deps: core.Deps{Blobs: blobs, KB: &stubKB{}, Settings: mapSettings{
		core.SettingLiquidAPIKey: "test-key", core.SettingLiquidBaseURL: srv.URL,
	}}}
	out, err := runFelder(context.Background(), env, RunInput{
		Meta:   RunMeta{RunID: "run_np", DocType: "rechnung"},
		Params: map[string]any{"schema": "auto", "schwelle": 0.8},
		Inputs: map[string]Value{
			"bild": {Type: TBild, Ref: ref},
			"text": {Type: TText, Data: JSON(TextData{Text: "Rechnung ACME, Betrag in Euro, ohne weitere Währungsangabe."})},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := readFields(out.Outputs["sicher"])
	if f.Fields["lieferant"].Value != "ACME" || f.NotPresent["lieferant"] || !f.NotPresent["waehrung"] {
		t.Fatalf("Felder %+v nicht vorhanden %v", f.Fields, f.NotPresent)
	}
}

func TestSchemaPruefenBehaeltNichtVorhanden(t *testing.T) {
	env := &Env{Deps: core.Deps{KB: &stubKB{}}}
	f := Fields{
		DocType: "rechnung",
		Fields: map[string]Field{
			"lieferant": {Confidence: 0.9},
			"waehrung":  {Confidence: 0.93},
		},
		NotPresent: map[string]bool{"waehrung": true, "lieferant": true, "fremd": true},
	}
	out, err := runPruefen(context.Background(), env, RunInput{
		Meta:   RunMeta{DocType: "rechnung"},
		Inputs: map[string]Value{"felder": {Type: TFelder, Data: JSON(f)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := readFields(out.Outputs["felder"])
	if !got.NotPresent["waehrung"] || got.NotPresent["lieferant"] || got.NotPresent["fremd"] {
		t.Fatalf("nach Schema: %v fehlt %v", got.NotPresent, got.Missing)
	}
	if len(got.Missing) != 1 || got.Missing[0] != "lieferant" {
		t.Fatalf("Pflichtfeld: %v", got.Missing)
	}
}

func TestAblegenQuelleUndNichtVorhanden(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 5, 3))
	raw, err := imaging.EncodeJPEG(img, 40)
	if err != nil {
		t.Fatal(err)
	}
	tiff := []byte{
		0x49, 0x49, 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00,
		0x01, 0x00,
		0x0F, 0x01, 0x02, 0x00, 0x06, 0x00, 0x00, 0x00, 0x1A, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
		'A', 'p', 'p', 'l', 'e', 0,
	}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := make([]byte, 4+len(payload))
	seg[0], seg[1] = 0xFF, 0xE1
	n := len(seg) - 2
	seg[2], seg[3] = byte(n>>8), byte(n)
	copy(seg[4:], payload)
	jpg := append(append(append([]byte{}, raw[:2]...), seg...), raw[2:]...)

	blobs := &memBlobs{}
	ref, _ := blobs.Put(context.Background(), jpg, "image/jpeg")
	kb := &stubKB{}
	env := &Env{Deps: core.Deps{Blobs: blobs, KB: kb}}
	f := Fields{
		DocType: "rechnung", SchemaVersion: 1,
		NotPresent: map[string]bool{"trinkgeld": true},
		Fields:     map[string]Field{"lieferant": {Value: "Bäckerei", Confidence: 1}},
	}
	_, err = runAblegen(context.Background(), env, RunInput{
		Meta: RunMeta{
			RunID: "run_quelle", WorkflowID: "standard", Version: 1, FileName: "bon.jpg", FileRef: ref, FileMime: "image/jpeg",
			Quelle: "ordner", OriginalPfad: `C:\inbox\bon.jpg`, GeraetOS: "Windows 10", DateiGeaendert: "2026-12-18T10:00:00",
		},
		NodeID: "ablegen",
		Inputs: map[string]Value{
			"felder":   {Type: TFelder, Data: JSON(f)},
			"original": {Type: TBild, Ref: ref},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var det map[string]any
	if err := json.Unmarshal(kb.lastFields.Details, &det); err != nil {
		t.Fatal(err)
	}
	np, _ := det["_nicht_vorhanden"].(map[string]any)
	if np["trinkgeld"] != true {
		t.Fatalf("nicht vorhanden: %v", det["_nicht_vorhanden"])
	}
	q, _ := det["_quelle"].(map[string]any)
	if q["eingang"] != "ordner" || q["originalPfad"] != `C:\inbox\bon.jpg` || q["geraet"] != "Apple" || q["os"] != "Windows 10" ||
		q["dateiGeaendert"] != "2026-12-18T10:00:00" || q["abmessungen"] != "5×3" || q["mime"] != "image/jpeg" {
		t.Fatalf("Quelle: %#v", q)
	}
	if int(q["dateigroesse"].(float64)) != len(jpg) {
		t.Fatalf("Größe %v, Datei %d", q["dateigroesse"], len(jpg))
	}
}

func TestTypeHintsMehrsprachig(t *testing.T) {
	for key, needle := range map[string]string{
		"rechnung":  "Invoice",
		"kassenbon": "Receipt",
		"brief":     "Letter",
		"sonstiges": "Contract",
	} {
		if !strings.Contains(typeHints[key], needle) {
			t.Fatalf("%s: %s", key, typeHints[key])
		}
	}
}

func TestSchemaPruefenNullIstGefunden(t *testing.T) {
	env := &Env{Deps: core.Deps{KB: &stubKB{schemas: map[string]core.KBSchema{
		"rechnung": {TypeID: "rechnung", Version: 1, Fields: []core.KBSchemaField{
			{Key: "lieferant", Label: "Lieferant", Datatype: "text", Required: true},
			{Key: "brutto", Label: "Brutto", Datatype: "betrag", Required: true},
			{Key: "anzahl", Label: "Anzahl", Datatype: "zahl"},
			{Key: "trinkgeld", Label: "Trinkgeld", Datatype: "betrag"},
		}},
	}}}}
	run := func(raw string) Fields {
		t.Helper()
		out, err := runPruefen(context.Background(), env, RunInput{
			Meta:   RunMeta{DocType: "rechnung"},
			Inputs: map[string]Value{"felder": {Type: TFelder, Data: json.RawMessage(raw)}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return readFields(out.Outputs["felder"])
	}
	contains := func(list []string, want string) bool {
		for _, s := range list {
			if s == want {
				return true
			}
		}
		return false
	}
	got := run(`{"docType":"rechnung","fields":{"lieferant":{"value":"ACME","confidence":1},"brutto":{"value":"0.00","confidence":0.95},"anzahl":{"value":"0","confidence":0.9},"trinkgeld":{"value":"0,00","confidence":0.8}},"notPresent":{"brutto":true,"trinkgeld":true,"anzahl":true}}`)
	if contains(got.Missing, "brutto") || got.Fields["brutto"].Value != "0.00" || got.Fields["anzahl"].Value != "0" || got.Fields["trinkgeld"].Value != "0.00" {
		t.Fatalf("Null als Wert: fehlt %v felder %+v", got.Missing, got.Fields)
	}
	if got.NotPresent["brutto"] || got.NotPresent["trinkgeld"] || got.NotPresent["anzahl"] {
		t.Fatalf("Null darf nicht als nicht vorhanden gelten: %v", got.NotPresent)
	}
	got = run(`{"docType":"rechnung","fields":{"lieferant":{"value":"ACME","confidence":1},"brutto":{"value":0,"confidence":1}}}`)
	if contains(got.Missing, "brutto") || got.Fields["brutto"].Value != "0.00" {
		t.Fatalf("JSON-Zahl 0: fehlt %v wert %q", got.Missing, got.Fields["brutto"].Value)
	}
	for _, raw := range []string{
		`{"docType":"rechnung","fields":{"lieferant":{"value":"ACME","confidence":1},"brutto":{"value":"","confidence":1}}}`,
		`{"docType":"rechnung","fields":{"lieferant":{"value":"ACME","confidence":1},"brutto":{"value":null,"confidence":1}}}`,
		`{"docType":"rechnung","fields":{"lieferant":{"value":"ACME","confidence":1}}}`,
	} {
		got = run(raw)
		if !contains(got.Missing, "brutto") {
			t.Fatalf("echtes Fehlen von brutto nicht gemeldet: %s → %v", raw, got.Missing)
		}
	}
}

type fakeOrient struct {
	typ  string
	conf float64
	err  error
	got  map[string]string
}

func (f *fakeOrient) Classify(_ context.Context, _ string, jpg []byte, types map[string]string) (string, float64, map[string]float64, error) {
	f.got = types
	if len(jpg) == 0 {
		return "", 0, nil, errors.New("kein Bild")
	}
	if f.err != nil {
		return "", 0, nil, f.err
	}
	return f.typ, f.conf, map[string]float64{f.typ: f.conf}, nil
}

func TestAutoDrehen(t *testing.T) {
	spec := Specs["auto_drehen"]
	if spec.Category != "bild" || spec.Label != "Auto-Drehen" || spec.Inputs[0].Name != "bild" || spec.Outputs[0].Name != "bild" {
		t.Fatalf("Spec: %+v", spec)
	}
	if spec.Param("min_sicherheit").Default != 0.70 {
		t.Fatalf("min_sicherheit: %v", spec.Param("min_sicherheit").Default)
	}
	img := image.NewRGBA(image.Rect(0, 0, 60, 30))
	for y := 0; y < 30; y++ {
		for x := 0; x < 60; x++ {
			if x < 30 {
				img.SetRGBA(x, y, color.RGBA{220, 20, 20, 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{20, 20, 220, 255})
			}
		}
	}
	raw, err := imaging.EncodeJPEG(img, 95)
	if err != nil {
		t.Fatal(err)
	}
	blobs := &memBlobs{}
	ref, _ := blobs.Put(context.Background(), raw, "image/jpeg")
	src := Value{Type: TBild, Ref: ref, Data: JSON(map[string]any{"width": 60, "height": 30})}
	readMeta := func(v Value) (grad int, ausrichtung, model string, sicherheit float64, w, h int) {
		t.Helper()
		var meta struct {
			Grad        int     `json:"gedreht_grad"`
			Ausrichtung string  `json:"ausrichtung"`
			Sicherheit  float64 `json:"sicherheit"`
			Model       string  `json:"model"`
			Width       int     `json:"width"`
			Height      int     `json:"height"`
		}
		if err := json.Unmarshal(v.Data, &meta); err != nil {
			t.Fatal(err)
		}
		return meta.Grad, meta.Ausrichtung, meta.Model, meta.Sicherheit, meta.Width, meta.Height
	}
	run := func(env *Env, params map[string]any) RunOutput {
		t.Helper()
		out, err := runAutoDrehen(context.Background(), env, RunInput{
			Inputs: map[string]Value{"bild": src},
			Params: params,
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	plain := run(&Env{Deps: core.Deps{Blobs: blobs}}, nil)
	v := plain.Outputs["bild"]
	if v.Ref != ref {
		t.Fatal("ohne Vision muss dasselbe Bild weitergehen")
	}
	grad, aus, model, conf, w, h := readMeta(v)
	if grad != 0 || aus != "aufrecht" || model != "klassisch" || conf != 0 || w != 60 || h != 30 {
		t.Fatalf("ohne Vision: %d %s %s %.2f %dx%d", grad, aus, model, conf, w, h)
	}

	vis := &fakeOrient{typ: "gedreht_90_links", conf: 0.91}
	turned := run(&Env{Deps: core.Deps{Blobs: blobs}, Vision: vis}, nil)
	v = turned.Outputs["bild"]
	if v.Ref == ref {
		t.Fatal("Drehung muss ein neues Bild schreiben")
	}
	grad, aus, model, conf, w, h = readMeta(v)
	if grad != 90 || aus != "gedreht_90_links" || model != "d1.3-ultra" || conf != 0.91 || w != 30 || h != 60 {
		t.Fatalf("90°: %d %s %s %.2f %dx%d", grad, aus, model, conf, w, h)
	}
	if !strings.Contains(vis.got["aufrecht"], "aufrecht") || !strings.Contains(vis.got["gedreht_90_links"], "gegen den Uhrzeigersinn") || !strings.Contains(vis.got["gedreht_180"], "unten") || !strings.Contains(vis.got["gedreht_90_rechts"], "rechten") {
		t.Fatalf("Beschreibungen: %#v", vis.got)
	}
	jpg, _, err := blobs.Get(context.Background(), v.Ref)
	if err != nil {
		t.Fatal(err)
	}
	got, err := imaging.Decode(jpg, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	r, _, _, _ := got.At(4, 4).RGBA()
	_, _, b, _ := got.At(4, 50).RGBA()
	if r>>8 < 150 || b>>8 < 150 {
		t.Fatalf("Pixel nach 90°: oben links R=%d, unten B=%d", r>>8, b>>8)
	}

	low := run(&Env{Deps: core.Deps{Blobs: blobs}, Vision: &fakeOrient{typ: "gedreht_180", conf: 0.4}}, nil)
	v = low.Outputs["bild"]
	grad, aus, model, conf, _, _ = readMeta(v)
	if v.Ref != ref || grad != 0 || aus != "gedreht_180" || model != "d1.3-ultra" || conf != 0.4 {
		t.Fatalf("geringe Sicherheit: ref %s %d %s %s %.2f", v.Ref, grad, aus, model, conf)
	}
	up := run(&Env{Deps: core.Deps{Blobs: blobs}, Vision: &fakeOrient{typ: "aufrecht", conf: 0.99}}, nil)
	grad, aus, _, _, _, _ = readMeta(up.Outputs["bild"])
	if up.Outputs["bild"].Ref != ref || grad != 0 || aus != "aufrecht" {
		t.Fatalf("aufrecht: %+v", up.Outputs["bild"])
	}
	bad := run(&Env{Deps: core.Deps{Blobs: blobs}, Vision: &fakeOrient{err: errors.New("nicht erreichbar")}}, nil)
	grad, aus, model, conf, _, _ = readMeta(bad.Outputs["bild"])
	if bad.Outputs["bild"].Ref != ref || grad != 0 || aus != "" || model != "d1.3-ultra" || conf != 0 {
		t.Fatalf("Fehler: %d %q %s %.2f", grad, aus, model, conf)
	}
}
