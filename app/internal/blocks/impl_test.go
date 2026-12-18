package blocks

import (
	"context"
	"encoding/json"
	"errors"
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
}

func (b *memBlobs) Put(_ context.Context, data []byte, _ string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string][]byte{}
	}
	ref := "blob:test"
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
}

func (k *stubKB) CreateDocument(_ context.Context, typeID *string, title, sourceName string) (core.KBDocument, error) {
	k.creates++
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
func (k *stubKB) PutFields(context.Context, string, core.KBFieldsWrite) (int, error) {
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
	}
	return core.KBSchema{}, errors.New("unknown")
}
func (k *stubKB) PutSchema(context.Context, string, core.KBSchemaChange) (int, error) { return 0, nil }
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
