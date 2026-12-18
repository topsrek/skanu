// Package vision bindet die Liquid-Modelle an (R6 Abschnitt 3):
// d1.3-ultra für Rahmen, Typ, Qualitätsprüfung und Felder, lfm3-vl-2b für den Text.
package vision

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"skanu/app/internal/imaging"
)

type Client struct {
	BaseURL     string // Vorgabe https://api.liquid.ai
	Key         string
	VisionModel string       // Vorgabe d1.3-ultra
	OCRModel    string       // Vorgabe lfm3-vl-2b
	HTTP        *http.Client // Vorgabe mit 60 s Zeitlimit
	DumpDir     string       // wenn gesetzt: jede rohe Antwort (Anfrage ohne Bilddaten + Antwort) als JSON-Datei dorthin
	// RetryWait: Wartezeit vor Versuch n (1, 2). Vorgabe n² Sekunden.
	RetryWait func(try int) time.Duration
}

var (
	ErrNoKey = errors.New("kein Liquid-Schlüssel hinterlegt")
	// ErrNoText: Das Textmodell hat auch beim zweiten Versuch weniger als 20 Zeichen geliefert.
	ErrNoText = errors.New("im Dokument wurde kein Text erkannt")
)

const defaultState = "Handyfoto eines Papierdokuments (Beleg, Rechnung, Brief)."

var defaultHTTP = &http.Client{Timeout: 60 * time.Second}

type d1Req struct {
	Model     string         `json:"model"`
	State     string         `json:"state"`
	Images    []string       `json:"images,omitempty"`
	Questions map[string]d1Q `json:"questions"`
}

type d1Q struct {
	Type         string            `json:"type"` // binary|noul|choice|box|boxes|text|number|date
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria,omitempty"`
	Max          int               `json:"max,omitempty"`
}

type d1Box struct {
	Top    *float64 `json:"top"`
	Bottom *float64 `json:"bottom"`
	Left   *float64 `json:"left"`
	Right  *float64 `json:"right"`
}

type d1A struct {
	Type          string             `json:"type"`
	Noul          *float64           `json:"noul"`
	Choice        *string            `json:"choice"`
	Probabilities map[string]float64 `json:"probabilities"`
	Confidence    *float64           `json:"confidence"`
	Found         *float64           `json:"found"`
	Probability   *float64           `json:"probability"`
	Binary        *float64           `json:"binary"`
	Answer        *bool              `json:"answer"`
	Box           *d1Box             `json:"box"`
	Text          *string            `json:"text"`
	Number        d1Number           `json:"number"`
	Date          *string            `json:"date"`
	Unit          *string            `json:"unit"`
	Span          []int              `json:"span"`
}

type d1Resp struct {
	Answers map[string]d1A `json:"answers"`
}

// d1Number unterscheidet eine gelieferte Zahl, auch 0, von null und einem fehlenden Feld.
type d1Number struct {
	set bool
	v   float64
}

func (n *d1Number) UnmarshalJSON(b []byte) error {
	n.set, n.v = false, 0
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return nil
		}
		if f, ok := parseLooseNumber(s); ok {
			n.set, n.v = true, f
		}
		return nil
	}
	var f float64
	if err := json.Unmarshal(b, &f); err != nil {
		return nil
	}
	n.set, n.v = true, f
	return nil
}

func (n d1Number) MarshalJSON() ([]byte, error) {
	if !n.set {
		return []byte("null"), nil
	}
	return json.Marshal(n.v)
}

// parseLooseNumber liest "0", "0.00", "0,00" und "0,00 EUR".
// Leerer Text und null sind kein Wert. Ein Wort ohne Ziffern auch nicht.
func parseLooseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "€$£ \t\u00a0")
	s = strings.TrimSpace(strings.NewReplacer("EUR", "", "USD", "", "CHF", "", "GBP", "").Replace(s))
	s = strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "\u00a0", "")
	if s == "" || strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZäöüÄÖÜß") {
		return 0, false
	}
	if strings.Count(s, ",") > 1 || strings.Count(s, ".") > 1 {
		return 0, false
	}
	if strings.Contains(s, ",") && strings.Contains(s, ".") {
		return 0, false
	}
	s = strings.ReplaceAll(s, ",", ".")
	if !rePlainNumber.MatchString(s) {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

var rePlainNumber = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

func formatExtractedNumber(datatype string, n float64) string {
	if strings.EqualFold(datatype, "betrag") {
		return strconv.FormatFloat(n, 'f', 2, 64)
	}
	if n == 0 {
		return "0"
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

func zeroNumber(s string) bool {
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && f == 0
}

func val(p *float64, def float64) float64 {
	if p == nil {
		return def
	}
	return *p
}

func dataURL(jpg []byte) string {
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg)
}

var dumpSeq atomic.Int64

func (c *Client) dump(kind string, req any, status int, raw []byte, callErr error) {
	if c.DumpDir == "" {
		return
	}
	entry := map[string]any{"art": kind, "zeit": time.Now().Format(time.RFC3339), "anfrage": req, "status": status}
	if json.Valid(raw) {
		entry["antwort"] = json.RawMessage(raw)
	} else {
		entry["antwort"] = string(raw)
	}
	if callErr != nil {
		entry["fehler"] = callErr.Error()
	}
	b, err := json.MarshalIndent(entry, "", "  ")
	if err != nil || os.MkdirAll(c.DumpDir, 0o755) != nil {
		return
	}
	name := fmt.Sprintf("liquid_%s_%s_%03d.json", kind, time.Now().Format("20060102_150405.000"), dumpSeq.Add(1)%1000)
	_ = os.WriteFile(filepath.Join(c.DumpDir, name), b, 0o644)
}

// post schickt body an path. Wiederholt bei Netzfehler, 429 und 5xx (höchstens 3 Versuche), nicht bei 4xx.
// check prüft die Antwort inhaltlich; ein Fehler dort wird ebenfalls wiederholt.
func (c *Client) post(ctx context.Context, kind, path string, body, dumpReq any, check func([]byte) error) error {
	if strings.TrimSpace(c.Key) == "" {
		return ErrNoKey
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("Anfrage an Liquid kann nicht erstellt werden: %w", err)
	}
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = "https://api.liquid.ai"
	}
	hc := c.HTTP
	if hc == nil {
		hc = defaultHTTP
	}
	var last error
	for try := 0; try < 3; try++ {
		if try > 0 {
			wait := time.Duration(try*try) * time.Second
			if c.RetryWait != nil {
				wait = c.RetryWait(try)
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("Anfrage an Liquid abgebrochen: %w", ctx.Err())
			case <-time.After(wait):
			}
		}
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("Anfrage an Liquid kann nicht erstellt werden: %w", err)
		}
		r.Header.Set("Authorization", "Bearer "+c.Key)
		r.Header.Set("Content-Type", "application/json")
		res, err := hc.Do(r)
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("Anfrage an Liquid abgebrochen: %w", ctx.Err())
			}
			last = fmt.Errorf("Liquid ist nicht erreichbar: %w", err)
			c.dump(kind, dumpReq, 0, nil, last)
			continue
		}
		raw, rerr := io.ReadAll(io.LimitReader(res.Body, 16<<20))
		res.Body.Close()
		switch {
		case rerr != nil:
			last = fmt.Errorf("Antwort von Liquid kann nicht gelesen werden: %w", rerr)
		case res.StatusCode == 429:
			last = errors.New("Liquid meldet zu viele Anfragen (429)")
		case res.StatusCode >= 500:
			last = fmt.Errorf("Liquid meldet einen Serverfehler (%d)", res.StatusCode)
		case res.StatusCode == 401 || res.StatusCode == 403:
			err := fmt.Errorf("Liquid lehnt den Schlüssel ab (%d): %.300s", res.StatusCode, raw)
			c.dump(kind, dumpReq, res.StatusCode, raw, err)
			return err
		case res.StatusCode != 200:
			err := fmt.Errorf("Liquid lehnt die Anfrage ab (%d): %.300s", res.StatusCode, raw)
			c.dump(kind, dumpReq, res.StatusCode, raw, err)
			return err
		default:
			last = check(raw)
		}
		c.dump(kind, dumpReq, res.StatusCode, raw, last)
		if last == nil {
			return nil
		}
	}
	return last
}

func (c *Client) askD1(ctx context.Context, kind, state string, jpg []byte, qs map[string]d1Q) (map[string]d1A, error) {
	if strings.TrimSpace(c.Key) == "" {
		return nil, ErrNoKey
	}
	if len(qs) == 0 {
		return map[string]d1A{}, nil
	}
	if len(qs) > 128 {
		return nil, fmt.Errorf("zu viele Fragen in einer Anfrage (%d, erlaubt 128)", len(qs))
	}
	model := c.VisionModel
	if model == "" {
		model = "d1.3-ultra"
	}
	if strings.TrimSpace(state) == "" {
		state = defaultState
	}
	req := d1Req{Model: model, State: state, Questions: qs}
	dumpReq := req
	if len(jpg) > 0 {
		req.Images = []string{dataURL(jpg)}
		dumpReq.Images = []string{fmt.Sprintf("<JPEG, %d Bytes>", len(jpg))}
	}
	var out d1Resp
	err := c.post(ctx, kind, "/decisions/v1/systemone", req, dumpReq, func(raw []byte) error {
		out = d1Resp{}
		if err := json.Unmarshal(raw, &out); err != nil {
			return fmt.Errorf("Antwort von Liquid ist kein gültiges JSON: %w", err)
		}
		for name := range qs {
			if _, ok := out.Answers[name]; !ok {
				return fmt.Errorf("in der Antwort von Liquid fehlt %q", name)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out.Answers, nil
}

// Decide stellt binäre Fragen an d1 (type "binary") und liefert je Kennung die
// Wahrscheinlichkeit 0..1. text ist der Zustand (Zusammenfassung), ohne Bild.
func (c *Client) Decide(ctx context.Context, text string, questions map[string]string) (map[string]float64, error) {
	if strings.TrimSpace(c.Key) == "" {
		return nil, ErrNoKey
	}
	if len(questions) == 0 {
		return map[string]float64{}, nil
	}
	qs := make(map[string]d1Q, len(questions))
	for name, instr := range questions {
		name = strings.TrimSpace(name)
		instr = strings.TrimSpace(instr)
		if name == "" || instr == "" {
			return nil, errors.New("binäre Frage ohne Kennung oder Text")
		}
		qs[name] = d1Q{Type: "noul", Instructions: instr}
	}
	ans, err := c.askD1(ctx, "decide", text, nil, qs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(qs))
	for name := range qs {
		out[name] = binaryScore(ans[name])
	}
	return out, nil
}

func binaryScore(a d1A) float64 {
	switch {
	case a.Probability != nil:
		return clamp01(*a.Probability)
	case a.Binary != nil:
		return clamp01(*a.Binary)
	case a.Noul != nil:
		return clamp01(*a.Noul)
	case a.Answer != nil && *a.Answer:
		if a.Confidence != nil {
			return clamp01(*a.Confidence)
		}
		return 1
	case a.Answer != nil:
		if a.Confidence != nil {
			return clamp01(1 - *a.Confidence)
		}
		return 0
	case a.Confidence != nil:
		return clamp01(*a.Confidence)
	case a.Found != nil:
		return clamp01(*a.Found)
	default:
		return 0
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// toBox prüft den Rahmen (R6): vorhanden, 0 ≤ links < rechts ≤ 1, 0 ≤ oben < unten ≤ 1, Fläche ≥ minArea.
func toBox(b *d1Box, minArea float64) *imaging.Box {
	if b == nil || b.Top == nil || b.Bottom == nil || b.Left == nil || b.Right == nil {
		return nil
	}
	o := imaging.Box{Top: *b.Top, Bottom: *b.Bottom, Left: *b.Left, Right: *b.Right}
	const e = 1e-6
	if o.Left < -e || o.Top < -e || o.Right > 1+e || o.Bottom > 1+e || o.Left >= o.Right || o.Top >= o.Bottom {
		return nil
	}
	if (o.Right-o.Left)*(o.Bottom-o.Top) < minArea {
		return nil
	}
	return &o
}

// Located ist die Antwort auf Anfrage A. Box ist nil, wenn das Modell keinen brauchbaren Rahmen liefert
// (found < 0,5, außerhalb 0..1 oder unter 10 % der Bildfläche). IsDocument, Blurry und Complete sind
// Wahrscheinlichkeiten 0..1; -1 heißt: Das Modell hat dazu nichts geliefert.
type Located struct {
	Box                                             *imaging.Box
	Found, Confidence, IsDocument, Blurry, Complete float64
}

// Locate stellt Anfrage A: Rahmen des Dokuments und drei Qualitätsfragen. jpg: längste Seite höchstens 1600 px.
func (c *Client) Locate(ctx context.Context, jpg []byte) (Located, error) {
	ans, err := c.askD1(ctx, "locate", defaultState, jpg, map[string]d1Q{
		"dokument":     {Type: "box", Instructions: "Das ganze Blatt Papier bzw. der ganze Beleg, mit allen Rändern."},
		"ist_dokument": {Type: "noul", Instructions: "Zeigt das Bild ein Dokument mit lesbarem Text?"},
		"unscharf":     {Type: "noul", Instructions: "Ist der Text unscharf oder verwackelt und dadurch schwer lesbar?"},
		"vollstaendig": {Type: "noul", Instructions: "Sind alle vier Ränder des Dokuments im Bild sichtbar?"},
	})
	if err != nil {
		return Located{}, err
	}
	d := ans["dokument"]
	l := Located{
		Found:      val(d.Found, 0),
		Confidence: val(d.Confidence, 0),
		IsDocument: val(ans["ist_dokument"].Noul, -1),
		Blurry:     val(ans["unscharf"].Noul, -1),
		Complete:   val(ans["vollstaendig"].Noul, -1),
	}
	if l.Found >= 0.5 {
		l.Box = toBox(d.Box, 0.10)
	}
	return l, nil
}

var (
	thinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)
	langRe  = regexp.MustCompile(`^[A-Za-zäöüÄÖÜß]{2,16}(?:-[A-Za-z]{2,8})?$`)
)

func cleanLang(s string) string {
	s = strings.TrimSpace(s)
	if langRe.MatchString(s) {
		return s
	}
	return ""
}

// OCRPrompt liefert den deutschen OCR-Prompt für Liquid- und Grok-Texterkennung.
func OCRPrompt(lang string) string {
	prompt := "Gib den gesamten Text des Dokuments zeilenweise wieder, ohne Kommentar. Erfasse alle Spalten, Kopf-, Fußzeilen und Seitenleisten vollständig."
	switch l := strings.ToLower(strings.TrimSpace(lang)); l {
	case "":
	case "de", "deu", "ger", "deutsch":
		prompt += " Das Dokument ist auf Deutsch."
	case "en", "eng", "englisch":
		prompt += " Das Dokument ist auf Englisch."
	default:
		if cleanLang(lang) != "" {
			prompt += " Sprache des Dokuments: " + cleanLang(lang) + "."
		}
	}
	return prompt
}

// OCR stellt Anfrage D und liefert den Text des Dokuments. Bei weniger als 20 Zeichen wird einmal
// wiederholt; bleibt es dabei, kommt der kurze Text zusammen mit ErrNoText zurück.
// lang: Sprachhinweis wie "de" oder "Deutsch", darf leer sein.
func (c *Client) OCR(ctx context.Context, jpg []byte, lang string) (string, error) {
	if strings.TrimSpace(c.Key) == "" {
		return "", ErrNoKey
	}
	model := c.OCRModel
	if model == "" {
		model = "lfm3-vl-2b"
	}
	prompt := OCRPrompt(lang)
	build := func(url string) map[string]any {
		return map[string]any{
			"model": model,
			"messages": []any{map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": prompt},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}},
			}}},
			"temperature": 0.1, "top_k": 50, "repetition_penalty": 1.1, "max_tokens": 4096,
		}
	}
	var text string
	for attempt := 0; attempt < 2; attempt++ {
		err := c.post(ctx, "ocr", "/openai/v1/chat/completions", build(dataURL(jpg)),
			build(fmt.Sprintf("<JPEG, %d Bytes>", len(jpg))), func(raw []byte) error {
				var out struct {
					Choices []struct {
						Message struct {
							Content json.RawMessage `json:"content"`
						} `json:"message"`
					} `json:"choices"`
				}
				if err := json.Unmarshal(raw, &out); err != nil {
					return fmt.Errorf("Antwort von Liquid ist kein gültiges JSON: %w", err)
				}
				if len(out.Choices) == 0 {
					return errors.New("Antwort von Liquid enthält keinen Text")
				}
				text = contentText(out.Choices[0].Message.Content)
				return nil
			})
		if err != nil {
			return "", err
		}
		text = strings.TrimSpace(thinkRe.ReplaceAllString(text, ""))
		if len([]rune(text)) >= 20 {
			return text, nil
		}
	}
	return text, ErrNoText
}

// contentText liest content als Zeichenkette oder als Liste von Teilen mit "text".
func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

// Classify bestimmt den Dokumenttyp. types: Kennung → Beschreibung. text ist der OCR-Text (state);
// jpg darf nil sein, dann zählt nur der Text. probs: Wahrscheinlichkeit je Kennung.
func (c *Client) Classify(ctx context.Context, text string, jpg []byte, types map[string]string) (typ string, confidence float64, probs map[string]float64, err error) {
	if strings.TrimSpace(c.Key) == "" {
		return "", 0, nil, ErrNoKey
	}
	if len(types) == 0 {
		return "", 0, nil, errors.New("keine Dokumenttypen zur Auswahl angegeben")
	}
	ans, err := c.askD1(ctx, "classify", text, jpg, map[string]d1Q{
		"typ": {Type: "choice", Instructions: "Um welche Art von Dokument handelt es sich?", Criteria: types},
	})
	if err != nil {
		return "", 0, nil, err
	}
	a := ans["typ"]
	probs = a.Probabilities
	if probs == nil {
		probs = map[string]float64{}
	}
	if a.Choice != nil {
		typ = *a.Choice
	}
	if typ == "" { // keine Wahl geliefert: wahrscheinlichste Kennung
		for k, p := range probs {
			if p > probs[typ] || typ == "" {
				typ = k
			}
		}
	}
	confidence = val(a.Confidence, probs[typ])
	if _, known := types[typ]; !known {
		return typ, 0, probs, fmt.Errorf("Liquid nennt einen unbekannten Dokumenttyp %q", typ)
	}
	return typ, confidence, probs, nil
}

// FieldSpec beschreibt ein gesuchtes Feld. Datatype: "text", "zahl", "datum" oder "betrag".
type FieldSpec struct{ Key, Label, Datatype, Hint string }

// FieldAnswer: Value maschinenlesbar ("2026-12-11", "148.80", "0.00").
// Leer nur bei null, fehlendem Feld oder found < 0,5 ohne gelieferte Zahl.
// Eine gelieferte 0 bleibt ein Wert, auch wenn found niedrig ist.
// Confidence ist das found des Modells. Raw ist die Fundstelle im Wortlaut, Span ihre Lage im Text
// (Code-Punkte, Ende ausgeschlossen), beides soweit geliefert.
type FieldAnswer struct {
	Value      string
	Confidence float64
	Span       []int
	Raw        string
	Unit       string
	// Found ist das found des Modells, sofern geliefert. HasFound unterscheidet 0 von „nicht gesetzt“.
	Found    float64
	HasFound bool
	// AnswerConfidence ist das confidence-Feld der Antwort, getrennt von Found.
	AnswerConfidence    float64
	HasAnswerConfidence bool
}

// SureAbsent ist wahr, wenn kein Wert gelesen wurde und das Modell sich mindestens
// zu 0,85 sicher ist, dass das Feld nicht auf dem Beleg steht. Ein niedriger Fund
// ohne hohe Sicherheit bleibt falsch (unsicherer Nicht-Fund).
func (a FieldAnswer) SureAbsent() bool {
	if strings.TrimSpace(a.Value) != "" {
		return false
	}
	if a.Confidence >= 0.85 {
		return true
	}
	return a.HasAnswerConfidence && a.AnswerConfidence >= 0.85 && (!a.HasFound || a.Found < 0.5)
}

func (f FieldSpec) instructions() string {
	s := strings.TrimSpace(f.Label)
	if s == "" {
		s = f.Key
	}
	if h := strings.TrimSpace(f.Hint); h != "" {
		s += " (" + h + ")"
	}
	switch strings.ToLower(strings.TrimSpace(f.Datatype)) {
	case "zahl", "betrag", "number":
		s += ". 0 und 0.00 sind echte Werte und müssen als Zahl 0.00 zurückgegeben werden. Nur ein wirklich fehlendes Feld darf null sein."
	}
	return s
}

func checkFields(fields []FieldSpec) error {
	seen := map[string]bool{}
	for _, f := range fields {
		if f.Key == "" {
			return errors.New("Feld ohne Kennung")
		}
		if seen[f.Key] {
			return fmt.Errorf("Feld %q ist doppelt angegeben", f.Key)
		}
		seen[f.Key] = true
	}
	return nil
}

// Extract stellt Anfrage E: Felder aus dem OCR-Text (state). jpg darf nil sein (R6 sieht hier kein Bild vor).
func (c *Client) Extract(ctx context.Context, text string, jpg []byte, fields []FieldSpec) (map[string]FieldAnswer, error) {
	if strings.TrimSpace(c.Key) == "" {
		return nil, ErrNoKey
	}
	if err := checkFields(fields); err != nil {
		return nil, err
	}
	if strings.TrimSpace(text) == "" && len(jpg) == 0 {
		return nil, errors.New("für die Feldextraktion fehlen Text und Bild")
	}
	qs := map[string]d1Q{}
	for _, f := range fields {
		t := "text"
		switch strings.ToLower(f.Datatype) {
		case "zahl", "betrag", "number":
			t = "number"
		case "datum", "date":
			t = "date"
		}
		qs[f.Key] = d1Q{Type: t, Instructions: f.instructions()}
	}
	ans, err := c.askD1(ctx, "extract", text, jpg, qs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]FieldAnswer, len(fields))
	for _, f := range fields {
		a := ans[f.Key]
		fa := FieldAnswer{Confidence: val(a.Found, val(a.Confidence, 0))}
		if a.Found != nil {
			fa.HasFound = true
			fa.Found = *a.Found
		}
		if a.Confidence != nil {
			fa.HasAnswerConfidence = true
			fa.AnswerConfidence = *a.Confidence
		}
		if a.Found == nil && a.Confidence == nil && (a.Text != nil || a.Number.set || a.Date != nil) {
			fa.Confidence = 1 // Wert ohne Wahrscheinlichkeit: als gefunden werten
		}
		numText, hasNum := "", false
		if qs[f.Key].Type == "number" {
			if a.Number.set {
				numText, hasNum = formatExtractedNumber(f.Datatype, a.Number.v), true
			} else if a.Text != nil {
				if n, ok := parseLooseNumber(*a.Text); ok {
					numText, hasNum = formatExtractedNumber(f.Datatype, n), true
				}
			}
		}
		// Eine echte 0 ist gefunden, auch wenn das Modell found unter 0,5 setzt.
		keep := fa.Confidence >= 0.5 || (hasNum && zeroNumber(numText))
		if keep {
			if a.Text != nil {
				fa.Raw = *a.Text
			}
			if a.Unit != nil {
				fa.Unit = *a.Unit
			}
			switch qs[f.Key].Type {
			case "number":
				if hasNum {
					fa.Value = numText
				}
			case "date":
				if a.Date != nil && strings.TrimSpace(*a.Date) != "" {
					fa.Value = ParseDate(*a.Date)
				} else if a.Text != nil {
					fa.Value = ParseDate(*a.Text) // d1 liefert bei deutschem Datum date=null, text="11.12.2026"
				}
			default:
				fa.Value = strings.TrimSpace(fa.Raw)
			}
			if len(a.Span) == 2 {
				fa.Span = a.Span
			}
		}
		out[f.Key] = fa
	}
	return out, nil
}

// BoxAnswer: Box ist nil, wenn found < 0,5 oder der Rahmen ungültig ist.
type BoxAnswer struct {
	Box               *imaging.Box
	Found, Confidence float64
}

// FieldBoxes stellt Anfrage F: je Feld ein Rahmen im (bereinigten) Bild.
func (c *Client) FieldBoxes(ctx context.Context, jpg []byte, fields []FieldSpec) (map[string]BoxAnswer, error) {
	if strings.TrimSpace(c.Key) == "" {
		return nil, ErrNoKey
	}
	if err := checkFields(fields); err != nil {
		return nil, err
	}
	if len(jpg) == 0 {
		return nil, errors.New("für die Feldrahmen fehlt das Bild")
	}
	qs := map[string]d1Q{}
	for _, f := range fields {
		qs[f.Key] = d1Q{Type: "box", Instructions: f.instructions()}
	}
	ans, err := c.askD1(ctx, "boxes", "Bereinigtes, entzerrtes Bild eines Papierdokuments.", jpg, qs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]BoxAnswer, len(fields))
	for _, f := range fields {
		a := ans[f.Key]
		b := BoxAnswer{Found: val(a.Found, 0), Confidence: val(a.Confidence, 0)}
		if b.Found >= 0.5 {
			b.Box = toBox(a.Box, 0)
		}
		out[f.Key] = b
	}
	return out, nil
}

var dateRe = regexp.MustCompile(`(\d{1,4})[./-](\d{1,2})[./-](\d{2,4})`)

// ParseDate macht aus "11.12.2026", "09.03.92", "10/23/83" oder "2026-12-11" die Form JJJJ-MM-TT.
// Zweistellige Jahre: bis 35 ins 21. Jahrhundert, darüber ins 20. Liegt die mittlere Zahl über 12
// und die erste zwischen 1 und 12 (US-Format MM/DD), tauschen Monat und Tag.
// Unbekannte Formen kommen unverändert zurück.
func ParseDate(s string) string {
	s = strings.TrimSpace(s)
	m := dateRe.FindStringSubmatch(s)
	if m == nil {
		return s
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	c, _ := strconv.Atoi(m[3])
	y, mo, d := c, b, a
	if len(m[1]) == 4 {
		y, mo, d = a, b, c
	}
	if b > 12 && a >= 1 && a <= 12 {
		mo, d = a, b
	}
	if y < 100 {
		if y <= 35 {
			y += 2000
		} else {
			y += 1900
		}
	}
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return s
	}
	return fmt.Sprintf("%04d-%02d-%02d", y, mo, d)
}
