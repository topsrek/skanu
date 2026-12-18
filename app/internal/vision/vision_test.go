package vision

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var jpg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3}

// fake bildet die Liquid-API nach: answers je Fragename, ocr als Folge von Antworten.
type fake struct {
	t       *testing.T
	calls   atomic.Int32
	status  []int // Status je Aufruf, danach 200
	answers map[string]string
	ocr     []string
	lastReq map[string]any
}

func (f *fake) client(t *testing.T) *Client {
	f.t = t
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(f.calls.Add(1))
		if r.Header.Get("Authorization") != "Bearer liquid_test" {
			t.Errorf("Authorization: %q", r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		f.lastReq = nil
		if err := json.Unmarshal(body, &f.lastReq); err != nil {
			t.Errorf("Anfrage kein JSON: %v", err)
		}
		if n <= len(f.status) && f.status[n-1] != 200 {
			w.WriteHeader(f.status[n-1])
			io.WriteString(w, `{"error":{"message":"nachgebildeter Fehler"}}`)
			return
		}
		switch r.URL.Path {
		case "/decisions/v1/systemone":
			var parts []string
			for name := range f.lastReq["questions"].(map[string]any) {
				if a, ok := f.answers[name]; ok {
					parts = append(parts, `"`+name+`":`+a)
				}
			}
			io.WriteString(w, `{"answers":{`+strings.Join(parts, ",")+`},"usage":{"input_tokens":3100,"output_tokens":0},"neu":true}`)
		case "/openai/v1/chat/completions":
			i := min(n-1, len(f.ocr)-1)
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": f.ocr[i]}}}})
			w.Write(b)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, Key: "liquid_test", RetryWait: func(int) time.Duration { return time.Millisecond }}
}

func TestNoKey(t *testing.T) {
	c := &Client{}
	ctx := context.Background()
	if _, err := c.Locate(ctx, jpg); !errors.Is(err, ErrNoKey) {
		t.Error("Locate", err)
	}
	if _, err := c.OCR(ctx, jpg, "de"); !errors.Is(err, ErrNoKey) {
		t.Error("OCR", err)
	}
	if _, _, _, err := c.Classify(ctx, "x", nil, map[string]string{"a": "b"}); !errors.Is(err, ErrNoKey) {
		t.Error("Classify", err)
	}
	if _, err := c.Extract(ctx, "x", nil, []FieldSpec{{Key: "a"}}); !errors.Is(err, ErrNoKey) {
		t.Error("Extract", err)
	}
	if _, err := c.FieldBoxes(ctx, jpg, []FieldSpec{{Key: "a"}}); !errors.Is(err, ErrNoKey) {
		t.Error("FieldBoxes", err)
	}
	if _, err := c.Decide(ctx, "kurz", map[string]string{"workflow_analyst": "Ja oder nein?"}); !errors.Is(err, ErrNoKey) {
		t.Error("Decide", err)
	}
}

func TestLocate(t *testing.T) {
	f := &fake{answers: map[string]string{
		"dokument":     `{"type":"box","box":{"top":0.08,"bottom":0.93,"left":0.12,"right":0.88},"found":0.97,"confidence":0.81}`,
		"ist_dokument": `{"type":"noul","noul":0.99}`,
		"unscharf":     `{"type":"noul","noul":0.07}`,
		"vollstaendig": `{"type":"noul","noul":0.94}`,
	}}
	c := f.client(t)
	c.DumpDir = t.TempDir()
	l, err := c.Locate(context.Background(), jpg)
	if err != nil {
		t.Fatal(err)
	}
	if l.Box == nil || l.Box.Top != 0.08 || l.Box.Right != 0.88 || l.Found != 0.97 || l.Confidence != 0.81 ||
		l.IsDocument != 0.99 || l.Blurry != 0.07 || l.Complete != 0.94 {
		t.Errorf("%+v %+v", l, l.Box)
	}
	if f.lastReq["model"] != "d1.3-ultra" || !strings.HasPrefix(f.lastReq["images"].([]any)[0].(string), "data:image/jpeg;base64,/9j/") {
		t.Errorf("Anfrage: %v", f.lastReq)
	}
	files, _ := filepath.Glob(filepath.Join(c.DumpDir, "liquid_locate_*.json"))
	if len(files) != 1 {
		t.Fatalf("Dump-Dateien: %v", files)
	}
	raw, _ := os.ReadFile(files[0])
	if strings.Contains(string(raw), "base64") || !strings.Contains(string(raw), `"input_tokens": 3100`) || !strings.Contains(string(raw), "7 Bytes") {
		t.Errorf("Dump: %s", raw)
	}
}

func TestLocateSchwach(t *testing.T) {
	for name, a := range map[string]string{
		"nicht gefunden": `{"type":"box","box":null,"found":0.2,"confidence":0.1}`,
		"zu klein":       `{"type":"box","box":{"top":0.1,"bottom":0.2,"left":0.1,"right":0.2},"found":0.9}`,
		"verdreht":       `{"type":"box","box":{"top":0.9,"bottom":0.2,"left":0.1,"right":0.8},"found":0.9}`,
	} {
		f := &fake{answers: map[string]string{"dokument": a, "ist_dokument": `{"noul":null}`, "unscharf": `{}`, "vollstaendig": `{"noul":0.5}`}}
		l, err := f.client(t).Locate(context.Background(), jpg)
		if err != nil || l.Box != nil || l.IsDocument != -1 || l.Blurry != -1 || l.Complete != 0.5 {
			t.Errorf("%s: %+v %v", name, l, err)
		}
	}
}

func TestWiederholung(t *testing.T) {
	ok := map[string]string{"typ": `{"type":"choice","choice":"rechnung","probabilities":{"rechnung":0.9,"brief":0.1},"confidence":0.9}`}
	types := map[string]string{"rechnung": "Rechnung", "brief": "Brief"}

	f := &fake{answers: ok, status: []int{500, 429}}
	typ, conf, probs, err := f.client(t).Classify(context.Background(), "RECHNUNG Nr. 1", nil, types)
	if err != nil || typ != "rechnung" || conf != 0.9 || probs["brief"] != 0.1 || f.calls.Load() != 3 {
		t.Errorf("nach 500/429: %v %v %v %v, Aufrufe %d", typ, conf, probs, err, f.calls.Load())
	}
	if _, has := f.lastReq["images"]; has || f.lastReq["state"] != "RECHNUNG Nr. 1" {
		t.Errorf("Anfrage: %v", f.lastReq)
	}

	f = &fake{answers: ok, status: []int{503, 503, 503}}
	if _, _, _, err = f.client(t).Classify(context.Background(), "x", nil, types); err == nil || !strings.Contains(err.Error(), "Serverfehler (503)") || f.calls.Load() != 3 {
		t.Errorf("dauerhaft 503: %v, Aufrufe %d", err, f.calls.Load())
	}

	f = &fake{answers: ok, status: []int{401}}
	if _, _, _, err = f.client(t).Classify(context.Background(), "x", nil, types); err == nil || !strings.Contains(err.Error(), "Schlüssel") || f.calls.Load() != 1 {
		t.Errorf("401: %v, Aufrufe %d", err, f.calls.Load())
	}

	f = &fake{answers: ok, status: []int{400}}
	if _, _, _, err = f.client(t).Classify(context.Background(), "x", nil, types); err == nil || !strings.Contains(err.Error(), "(400)") || f.calls.Load() != 1 {
		t.Errorf("400: %v, Aufrufe %d", err, f.calls.Load())
	}

	f = &fake{answers: map[string]string{}} // Antwort fehlt: dreimal versucht
	if _, _, _, err = f.client(t).Classify(context.Background(), "x", nil, types); err == nil || !strings.Contains(err.Error(), `fehlt "typ"`) || f.calls.Load() != 3 {
		t.Errorf("fehlende Antwort: %v, Aufrufe %d", err, f.calls.Load())
	}

	f = &fake{answers: map[string]string{"typ": `{"choice":"gedicht","confidence":0.9}`}}
	if _, conf, _, err = f.client(t).Classify(context.Background(), "x", nil, types); err == nil || conf != 0 {
		t.Errorf("unbekannter Typ: %v %v", conf, err)
	}
}

func TestOCR(t *testing.T) {
	long := "RECHNUNG\nTischlerei Holzmann GmbH\nGesamtbetrag 1.737,60 EUR"
	f := &fake{ocr: []string{"<think>kurz überlegen</think>  ", long}}
	text, err := f.client(t).OCR(context.Background(), jpg, "de")
	if err != nil || text != long || f.calls.Load() != 2 {
		t.Errorf("%q %v, Aufrufe %d", text, err, f.calls.Load())
	}
	msg := f.lastReq["messages"].([]any)[0].(map[string]any)["content"].([]any)
	if f.lastReq["model"] != "lfm3-vl-2b" || f.lastReq["max_tokens"].(float64) != 4096 ||
		!strings.Contains(msg[0].(map[string]any)["text"].(string), "auf Deutsch") ||
		!strings.Contains(msg[0].(map[string]any)["text"].(string), "Seitenleisten") ||
		msg[1].(map[string]any)["type"] != "image_url" {
		t.Errorf("Anfrage: %v", f.lastReq)
	}

	f = &fake{ocr: []string{"nix"}}
	text, err = f.client(t).OCR(context.Background(), jpg, "")
	if !errors.Is(err, ErrNoText) || text != "nix" || f.calls.Load() != 2 {
		t.Errorf("%q %v, Aufrufe %d", text, err, f.calls.Load())
	}
}

func TestExtract(t *testing.T) {
	f := &fake{answers: map[string]string{
		"betrag":   `{"type":"number","number":1234.5,"unit":"EUR","text":"1 234,50 EUR","span":[42,54],"found":0.96}`,
		"anzahl":   `{"type":"number","number":3,"text":"3","span":[1,2],"found":0.7}`,
		"datum":    `{"type":"date","date":"2026-12-11","text":"11.12.2026","span":[10,20],"found":0.91}`,
		"absender": `{"type":"text","text":" Tischlerei Holzmann GmbH ","span":[0,24],"found":0.88}`,
		"iban":     `{"type":"text","text":null,"span":null,"found":0.12}`,
	}}
	fields := []FieldSpec{
		{Key: "betrag", Label: "Gesamtbetrag brutto", Datatype: "betrag"},
		{Key: "anzahl", Label: "Anzahl Positionen", Datatype: "zahl"},
		{Key: "datum", Label: "Rechnungsdatum", Datatype: "datum", Hint: "nicht das Lieferdatum"},
		{Key: "absender", Label: "Absender", Datatype: "text"},
		{Key: "iban", Label: "IBAN", Datatype: "text"},
	}
	got, err := f.client(t).Extract(context.Background(), "ocr text", nil, fields)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"betrag": "1234.50", "anzahl": "3", "datum": "2026-12-11", "absender": "Tischlerei Holzmann GmbH", "iban": ""}
	for k, v := range want {
		if got[k].Value != v {
			t.Errorf("%s: %q statt %q", k, got[k].Value, v)
		}
	}
	if b := got["betrag"]; b.Confidence != 0.96 || len(b.Span) != 2 || b.Span[1] != 54 || b.Raw != "1 234,50 EUR" || b.Unit != "EUR" {
		t.Errorf("betrag: %+v", b)
	}
	if i := got["iban"]; i.Confidence != 0.12 || i.Span != nil {
		t.Errorf("iban: %+v", i)
	}
	qs := f.lastReq["questions"].(map[string]any)
	if q := qs["datum"].(map[string]any); q["type"] != "date" || q["instructions"] != "Rechnungsdatum (nicht das Lieferdatum)" {
		t.Errorf("Frage datum: %v", q)
	}
	if qs["betrag"].(map[string]any)["type"] != "number" || qs["absender"].(map[string]any)["type"] != "text" {
		t.Errorf("Fragen: %v", qs)
	}
	if instr, _ := qs["betrag"].(map[string]any)["instructions"].(string); !strings.Contains(instr, "0.00") || !strings.Contains(instr, "null") {
		t.Errorf("Betragsanweisung muss 0.00 und null nennen: %q", instr)
	}
	if _, err := f.client(t).Extract(context.Background(), "x", nil, []FieldSpec{{Key: "a"}, {Key: "a"}}); err == nil {
		t.Error("doppeltes Feld ohne Fehler")
	}
	fEmpty := &fake{answers: map[string]string{"a": `{"type":"text","text":"x","found":1}`}}
	if _, err := fEmpty.client(t).Extract(context.Background(), "   ", nil, []FieldSpec{{Key: "a"}}); err == nil {
		t.Error("Extract ohne Text und Bild muss fehlschlagen")
	}
	if fEmpty.calls.Load() != 0 {
		t.Errorf("Extract ohne Text und Bild darf Liquid nicht aufrufen (Aufrufe: %d)", fEmpty.calls.Load())
	}
}

func TestExtractZero(t *testing.T) {
	f := &fake{answers: map[string]string{
		"brutto": `{"type":"number","number":0,"text":"0,00","found":0.93}`,
		"netto":  `{"type":"number","number":0,"text":"0,00","found":0.1}`,
		"ust":    `{"type":"number","number":null,"text":"0.00 EUR","found":0.2}`,
		"anzahl": `{"type":"number","number":"0","text":"0","found":0.8}`,
		"leer":   `{"type":"number","number":null,"text":null,"found":0.9}`,
		"nichts": `{"type":"number","number":null,"text":"","found":0.4}`,
		"fremd":  `{"type":"number","number":12.5,"text":"12,50","found":0.2}`,
	}}
	fields := []FieldSpec{
		{Key: "brutto", Label: "Brutto", Datatype: "betrag"},
		{Key: "netto", Label: "Netto", Datatype: "betrag"},
		{Key: "ust", Label: "Umsatzsteuer", Datatype: "betrag"},
		{Key: "anzahl", Label: "Anzahl", Datatype: "zahl"},
		{Key: "leer", Label: "Leer", Datatype: "betrag"},
		{Key: "nichts", Label: "Nichts", Datatype: "zahl"},
		{Key: "fremd", Label: "Fremd", Datatype: "betrag"},
	}
	got, err := f.client(t).Extract(context.Background(), "Brutto 0,00", nil, fields)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"brutto": "0.00", "netto": "0.00", "ust": "0.00", "anzahl": "0",
		"leer": "", "nichts": "", "fremd": "",
	}
	for k, v := range want {
		if got[k].Value != v {
			t.Errorf("%s: %q statt %q (Sicherheit %.2f)", k, got[k].Value, v, got[k].Confidence)
		}
	}
	if got["brutto"].SureAbsent() || got["netto"].SureAbsent() || (FieldAnswer{Value: "0.00", Confidence: 0.93}).SureAbsent() {
		t.Fatal("0.00 darf nicht als nicht vorhanden gelten")
	}
	if !got["leer"].SureAbsent() {
		t.Fatalf("null bei hoher Sicherheit muss fehlen: %+v", got["leer"])
	}
	instr, _ := f.lastReq["questions"].(map[string]any)["brutto"].(map[string]any)["instructions"].(string)
	if !strings.Contains(instr, "0.00") || !strings.Contains(instr, "null") {
		t.Fatalf("Anweisung: %q", instr)
	}
}

func TestDecide(t *testing.T) {
	f := &fake{answers: map[string]string{
		"workflow_analyst": `{"type":"binary","probability":0.81}`,
		"schema_kurator":   `{"type":"binary","probability":0.22}`,
	}}
	c := f.client(t)
	got, err := c.Decide(context.Background(), "Typ: kassenbon\nTextauszug: Espresso 2,40", map[string]string{
		"workflow_analyst": "Zeigt dieser Scan-Lauf ein strukturelles Qualitäts- oder Prüfproblem, bei dem der Workflow-Analyst den Workflow prüfen sollte?",
		"schema_kurator":   "Enthält der Dokumenttext wiederkehrende wichtige Geschäftsdaten, die noch nicht im Datenschema stehen?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["workflow_analyst"] != 0.81 || got["schema_kurator"] != 0.22 {
		t.Fatalf("Scores: %+v", got)
	}
	qs := f.lastReq["questions"].(map[string]any)
	if qs["workflow_analyst"].(map[string]any)["type"] != "noul" {
		t.Fatalf("Fragetyp: %v", qs)
	}
	if state, _ := f.lastReq["state"].(string); !strings.Contains(state, "kassenbon") {
		t.Fatalf("Zustand: %q", state)
	}
	if imgs, ok := f.lastReq["images"].([]any); ok && len(imgs) != 0 {
		t.Fatalf("Decide schickt kein Bild: %v", imgs)
	}
	absent := FieldAnswer{Confidence: 0.12}
	if absent.SureAbsent() {
		t.Fatal("unsicherer Nicht-Fund")
	}
	sure := FieldAnswer{HasFound: true, Found: 0.08, HasAnswerConfidence: true, AnswerConfidence: 0.93}
	if !sure.SureAbsent() {
		t.Fatal("hohe Sicherheit bei leerem Wert")
	}
	foundEmpty := FieldAnswer{Value: "", Confidence: 0.91, HasFound: true, Found: 0.91}
	if !foundEmpty.SureAbsent() {
		t.Fatal("leerer Wert mit Sicherheit 0,91")
	}
	if (FieldAnswer{Value: "4,20", Confidence: 0.96}).SureAbsent() {
		t.Fatal("gefülltes Feld")
	}
}

func TestFieldBoxes(t *testing.T) {
	f := &fake{answers: map[string]string{
		"betrag": `{"type":"box","box":{"top":0.71,"bottom":0.75,"left":0.55,"right":0.93},"found":0.9,"confidence":0.7}`,
		"datum":  `{"type":"box","box":null,"found":0.1,"confidence":0.3}`,
	}}
	got, err := f.client(t).FieldBoxes(context.Background(), jpg, []FieldSpec{{Key: "betrag", Label: "Der Gesamtbetrag"}, {Key: "datum", Label: "Das Datum"}})
	if err != nil {
		t.Fatal(err)
	}
	if b := got["betrag"]; b.Box == nil || b.Box.Left != 0.55 || b.Found != 0.9 || b.Confidence != 0.7 {
		t.Errorf("betrag: %+v", b)
	}
	if d := got["datum"]; d.Box != nil || d.Found != 0.1 {
		t.Errorf("datum: %+v", d)
	}
	if len(f.lastReq["images"].([]any)) != 1 {
		t.Error("genau ein Bild erwartet")
	}
}

func TestParseDate(t *testing.T) {
	cases := []struct{ in, want string }{
		{"11.12.2026", "2026-12-11"},
		{"09.03.92", "1992-03-09"},
		{"10/23/83", "1983-10-23"},
		{"11.12.26", "2026-12-11"},
		{"10/23/1983", "1983-10-23"},
		{"2026-12-11", "2026-12-11"},
		{"01.02.35", "2035-02-01"},
		{"01.02.36", "1936-02-01"},
		{"23/10/83", "1983-10-23"},
		{"kein Datum", "kein Datum"},
		{"13/32/83", "13/32/83"},
	}
	for _, tc := range cases {
		if got := ParseDate(tc.in); got != tc.want {
			t.Errorf("ParseDate(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAbbruch(t *testing.T) {
	f := &fake{status: []int{500, 500, 500}}
	c := f.client(t)
	c.RetryWait = func(int) time.Duration { return time.Minute }
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Locate(ctx, jpg); err == nil || !strings.Contains(err.Error(), "abgebrochen") {
		t.Errorf("%v", err)
	}
}

func TestGrokOCR(t *testing.T) {
	if _, err := (&GrokOCRClient{}).OCR(context.Background(), jpg, "de"); !errors.Is(err, ErrNoGrokKey) {
		t.Fatalf("ohne Schlüssel: %v", err)
	}

	long := "RECHNUNG\nTischlerei Holzmann GmbH\nGesamtbetrag 1.737,60 EUR"
	var calls atomic.Int32
	var lastReq map[string]any
	var lastPath, lastAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		lastPath = r.URL.Path
		lastAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		lastReq = nil
		if err := json.Unmarshal(body, &lastReq); err != nil {
			t.Errorf("Anfrage kein JSON: %v", err)
		}
		reply := long
		if n == 1 {
			reply = "<think>kurz</think> "
		}
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": reply}}}})
		w.Write(b)
	}))
	defer srv.Close()

	c := &GrokOCRClient{
		BaseURL:   srv.URL + "/v1",
		Key:       "xai_test",
		RetryWait: func(int) time.Duration { return time.Millisecond },
	}
	text, err := c.OCR(context.Background(), jpg, "de")
	if err != nil || text != long || calls.Load() != 2 {
		t.Fatalf("got %q err=%v calls=%d", text, err, calls.Load())
	}
	if lastPath != "/v1/chat/completions" || lastAuth != "Bearer xai_test" {
		t.Errorf("path=%q auth=%q", lastPath, lastAuth)
	}
	msg := lastReq["messages"].([]any)[0].(map[string]any)["content"].([]any)
	imgURL := msg[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	if lastReq["model"] != DefaultGrokOCRModel ||
		lastReq["temperature"].(float64) != 0 ||
		lastReq["max_tokens"].(float64) != 2048 ||
		msg[0].(map[string]any)["text"].(string) != OCRPrompt("de") ||
		!strings.HasPrefix(imgURL, "data:image/jpeg;base64,/9j/") {
		t.Errorf("unerwartete Anfrage: %v", lastReq)
	}

	var calls401 atomic.Int32
	srv401 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls401.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"invalid key"}`)
	}))
	defer srv401.Close()
	c401 := &GrokOCRClient{BaseURL: srv401.URL, Key: "bad", RetryWait: func(int) time.Duration { return time.Millisecond }}
	if _, err := c401.OCR(context.Background(), jpg, "de"); err == nil || !strings.Contains(err.Error(), "Schlüssel") || calls401.Load() != 1 {
		t.Errorf("401: err=%v calls=%d", err, calls401.Load())
	}
}
