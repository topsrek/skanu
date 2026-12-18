package blocks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"strings"

	"skanu/app/internal/core"
	"skanu/app/internal/imaging"
	"skanu/app/internal/vision"
)

func init() {
	impls["eingang"] = runEingang
	impls["eingang_kamera"] = runPassiverEingang
	impls["eingang_ordner"] = runPassiverEingang
	impls["segmentieren"] = runSegmentieren
	impls["entzerren"] = runEntzerren
	impls["bereinigen"] = runBereinigen
	impls["kontrast"] = runKontrast
	impls["schaerfen"] = runSchaerfen
	impls["umrandung_einzeichnen"] = runUmrandung
	impls["auto_drehen"] = runAutoDrehen
}

// orientCriteria: Kennung → wie der Text im Bild liegt und welche Drehung ihn aufrecht stellt.
var orientCriteria = map[string]string{
	"aufrecht":          "Der Text steht aufrecht, die Zeilen laufen von links nach rechts, der Kopf des Dokuments ist oben. Nicht drehen.",
	"gedreht_90_links":  "Der Text liegt auf der linken Seite, das Dokument ist um 90° gegen den Uhrzeigersinn gedreht und muss 90° im Uhrzeigersinn gedreht werden.",
	"gedreht_180":       "Der Text steht auf dem Kopf, der Kopf des Dokuments ist unten. Um 180° drehen.",
	"gedreht_90_rechts": "Der Text liegt auf der rechten Seite, das Dokument ist um 90° im Uhrzeigersinn gedreht und muss 270° im Uhrzeigersinn gedreht werden.",
}

var orientDegrees = map[string]int{
	"aufrecht":          0,
	"gedreht_90_links":  90,
	"gedreht_180":       180,
	"gedreht_90_rechts": 270,
}

// liquid returns the client for the Liquid API, nil without a key. The key
// comes from the settings only.
func (e *Env) liquid() *vision.Client {
	if e.Deps.Settings == nil {
		return nil
	}
	key := e.Deps.Settings.Get(core.SettingLiquidAPIKey)
	if key == "" {
		return nil
	}
	ocr := strings.TrimSpace(e.Deps.Settings.Get(core.SettingOCRModel))
	// grok-* gehört zur xAI-API. Leer lassen, damit Liquid auf lfm3-vl-2b fällt.
	if strings.HasPrefix(strings.ToLower(ocr), "grok-") {
		ocr = ""
	}
	return &vision.Client{
		BaseURL:     e.Deps.Settings.Get(core.SettingLiquidBaseURL),
		Key:         key,
		VisionModel: e.Deps.Settings.Get(core.SettingVisionModel),
		OCRModel:    ocr,
		DumpDir:     os.Getenv("SKANU_LIQUID_DUMP"),
	}
}

// grokOCR returns the OpenAI-compatible OCR client using llmBaseUrl and llmApiKey,
// nil without a key. Uses grok-4.20-non-reasoning unless ocrModel starts with "grok-".
func (e *Env) grokOCR() *vision.GrokOCRClient {
	if e.Deps.Settings == nil {
		return nil
	}
	key := strings.TrimSpace(e.Deps.Settings.Get(core.SettingLLMAPIKey))
	if key == "" {
		return nil
	}
	model := vision.DefaultGrokOCRModel
	if m := strings.TrimSpace(e.Deps.Settings.Get(core.SettingOCRModel)); strings.HasPrefix(strings.ToLower(m), "grok-") {
		model = m
	}
	return &vision.GrokOCRClient{
		BaseURL: e.Deps.Settings.Get(core.SettingLLMBaseURL),
		Key:     key,
		Model:   model,
		DumpDir: os.Getenv("SKANU_LIQUID_DUMP"),
	}
}

func (e *Env) loadImage(ctx context.Context, ref string) (image.Image, error) {
	if ref == "" {
		return nil, errors.New("Bildverweis fehlt")
	}
	data, mime, err := e.Deps.Blobs.Get(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("Bild %s ließ sich nicht laden: %w", short(ref), err)
	}
	img, err := imaging.Decode(data, mime)
	if err != nil {
		return nil, fmt.Errorf("Bild ließ sich nicht lesen: %w", err)
	}
	return img, nil
}

func (e *Env) storeJPEG(ctx context.Context, img image.Image, quality int) (Value, error) {
	data, err := imaging.EncodeJPEG(img, quality)
	if err != nil {
		return Value{}, err
	}
	ref, err := e.Deps.Blobs.Put(ctx, data, "image/jpeg")
	if err != nil {
		return Value{}, err
	}
	b := img.Bounds()
	return Value{Type: TBild, Ref: ref, Data: JSON(map[string]any{"width": b.Dx(), "height": b.Dy(), "bytes": len(data)})}, nil
}

// modelJPEG is the copy sent to a model: longest side 1600 px, quality 85.
func modelJPEG(img image.Image) ([]byte, error) {
	return imaging.EncodeJPEG(imaging.Resize(img, 1600), 85)
}

func short(ref string) string {
	if len(ref) > 17 {
		return ref[:17] + "…"
	}
	return ref
}

func num(p map[string]any, k string, def float64) float64 {
	switch v := p[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
	}
	return def
}

func str(p map[string]any, k, def string) string {
	if s, ok := p[k].(string); ok && s != "" {
		return s
	}
	return def
}

func flag(p map[string]any, k string, def bool) bool {
	if b, ok := p[k].(bool); ok {
		return b
	}
	return def
}

func parseAnswer(raw json.RawMessage) Answer {
	var a Answer
	_ = json.Unmarshal(raw, &a)
	return a
}

// eingang: decode the upload, apply the EXIF rotation, limit the size.
func runEingang(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	data, mime, err := e.Deps.Blobs.Get(ctx, in.Meta.FileRef)
	if err != nil {
		return RunOutput{}, fmt.Errorf("Die hochgeladene Datei ließ sich nicht laden: %w", err)
	}
	kind := imaging.Kind(data, mime)
	img, err := imaging.Decode(data, mime)
	if err != nil {
		return RunOutput{}, fmt.Errorf("Die Datei %s ließ sich nicht als Bild lesen (%v). Bitte als JPEG, PNG oder PDF hochladen.", in.Meta.FileName, err)
	}
	img = imaging.Resize(img, int(num(in.Params, "max_kante", 3000)))
	v, err := e.storeJPEG(ctx, img, 92)
	if err != nil {
		return RunOutput{}, err
	}
	b := img.Bounds()
	v.Data = JSON(map[string]any{"width": b.Dx(), "height": b.Dy(), "format": kind, "fileName": in.Meta.FileName})
	return RunOutput{Outputs: map[string]Value{"bild": v}, Note: fmt.Sprintf("%s gelesen, %d×%d Pixel.", kind, b.Dx(), b.Dy())}, nil
}

// runPassiverEingang ist der Baustein für Kamera und Ordner. Ein Datei-Upload
// ruft ihn nicht auf: die Engine markiert den Knoten vorher als übersprungen.
func runPassiverEingang(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	return RunOutput{Note: "Passiver Trigger-Eingang"}, nil
}

func fullQuad(w, h int) [4][2]float64 {
	return [4][2]float64{{0, 0}, {float64(w), 0}, {float64(w), float64(h)}, {0, float64(h)}}
}

func toArr(q imaging.Quad) [4][2]float64 {
	var a [4][2]float64
	for i, p := range q {
		a[i] = [2]float64{p.X, p.Y}
	}
	return a
}

func toQuad(a [4][2]float64) imaging.Quad {
	var q imaging.Quad
	for i, p := range a {
		q[i] = imaging.Pt{X: p[0], Y: p[1]}
	}
	return q
}

// segmentieren: find the sheet. With a key the model gives frame and quality
// and the corners are refined classically inside the frame; without a key the
// classical search works on the whole image.
func runSegmentieren(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	if len(in.Answer) > 0 {
		if parseAnswer(in.Answer).Action == "verwerfen" {
			return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
		}
		if in.PreviousQuestion != nil && len(in.PreviousQuestion.Fields) > 0 {
			var prev struct {
				Umriss Outline `json:"umriss"`
			}
			if json.Unmarshal(in.PreviousQuestion.Fields, &prev) == nil && prev.Umriss.Width > 0 && prev.Umriss.Height > 0 {
				return RunOutput{Outputs: map[string]Value{"umriss": {Type: TUmriss, Data: JSON(prev.Umriss)}}, Note: "Umriss nach Rückfrage übernommen."}, nil
			}
		}
	}
	img, err := e.loadImage(ctx, in.Inputs["bild"].Ref)
	if err != nil {
		return RunOutput{}, err
	}
	b := img.Bounds()
	o := Outline{Width: b.Dx(), Height: b.Dy(), Sharpness: imaging.Sharpness(img)}
	modell := str(in.Params, "modell", "auto")
	minConf := num(in.Params, "min_sicherheit", 0.5)
	note := ""
	var reason, question string
	var randWarn []Warning

	var c *vision.Client
	if modell != "klassisch" {
		c = e.liquid()
	}
	var box *imaging.Box
	if c != nil {
		jpg, err := modelJPEG(img)
		if err != nil {
			return RunOutput{}, err
		}
		loc, err := c.Locate(ctx, jpg)
		if err != nil {
			note = "Liquid nicht erreichbar (" + err.Error() + "), klassische Eckensuche."
		} else {
			// Handyfotos und Scans nicht zu früh anhalten: unscharf erst über 0,85,
			// kein Dokument erst unter 0,30. Ein knapper Rand (unter 0,25) ist bei
			// randlosen Scans normal und wird nur als Hinweis vermerkt.
			// Liegt der Typ aus der Vorstufe schon fest, entfällt „kein Dokument“.
			if loc.IsDocument >= 0 {
				v := loc.IsDocument
				o.IsDocument = &v
				if v < 0.30 && strings.TrimSpace(in.Meta.DocType) == "" {
					reason, question = "kein_dokument", "Im Bild wurde kein Dokument erkannt. Trotzdem weiterverarbeiten?"
				}
			}
			if loc.Blurry >= 0 {
				v := loc.Blurry
				o.Blurry = &v
				if v > 0.85 && reason == "" {
					reason, question = "unscharf", "Das Bild ist unscharf. Trotzdem weiterverarbeiten oder neu aufnehmen?"
				}
			}
			if loc.Complete >= 0 {
				v := loc.Complete
				o.Complete = &v
				// Randlose oder eng beschnittene Scans sind normal und halten den Lauf nicht an.
				if v < 0.25 {
					randWarn = append(randWarn, Warning{
						NodeID: in.NodeID, Block: "segmentieren", Severity: sevWarnung,
						Code:   "rand_abgeschnitten",
						Title:  "Rand möglicherweise angeschnitten",
						Detail: fmt.Sprintf("Vollständigkeit laut Bildprüfung %.0f %%. Bei randlosen Scans ist das normal.", v*100),
					})
				}
			}
			if loc.Box != nil && loc.Found >= minConf {
				box = loc.Box
				o.Confidence = loc.Found
			}
		}
	}
	quad, ok, conf := imaging.FindDocument(img, box)
	switch {
	case ok && box != nil:
		o.Quad, o.Found, o.Method = toArr(quad), true, "liquid+klassisch"
	case ok:
		o.Quad, o.Found, o.Method, o.Confidence = toArr(quad), true, "klassisch", conf
	case box != nil:
		o.Quad, o.Found, o.Method = toArr(imaging.BoxToQuad(*box, b.Dx(), b.Dy())), true, "liquid"
	default:
		o.Quad, o.Found, o.Method, o.Confidence = fullQuad(b.Dx(), b.Dy()), false, "ganzes_bild", 0
		isPDF := false
		if data, mime, err := e.Deps.Blobs.Get(ctx, in.Meta.FileRef); err == nil {
			isPDF = imaging.Kind(data, mime) == "pdf"
		}
		if !isPDF && reason == "" {
			reason, question = "kein_dokument", "Die Ränder des Dokuments wurden nicht gefunden. Das ganze Bild verwenden?"
		}
	}
	if note == "" {
		note = fmt.Sprintf("Verfahren %s, Sicherheit %.2f.", o.Method, o.Confidence)
	}
	if reason != "" && len(in.Answer) == 0 {
		return RunOutput{Wait: &Question{Text: question, Image: in.Inputs["bild"].Ref, Reason: reason,
			Fields: JSON(map[string]any{"umriss": o})}, Warnings: randWarn, Note: note}, nil
	}
	return RunOutput{Outputs: map[string]Value{"umriss": {Type: TUmriss, Data: JSON(o)}}, Warnings: randWarn, Note: note}, nil
}

func readOutline(v Value) (Outline, bool) {
	var o Outline
	if len(v.Data) == 0 || json.Unmarshal(v.Data, &o) != nil {
		return o, false
	}
	return o, true
}

// entzerren: warp the quad to a straight sheet. Without a usable outline the
// image passes through unchanged.
func runEntzerren(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	src := in.Inputs["bild"]
	o, ok := readOutline(in.Inputs["umriss"])
	if !ok || !o.Found || o.Method == "ganzes_bild" {
		return RunOutput{Outputs: map[string]Value{"bild": src}, Note: "Kein Umriss, Bild unverändert weitergegeben."}, nil
	}
	img, err := e.loadImage(ctx, src.Ref)
	if err != nil {
		return RunOutput{}, err
	}
	out, err := imaging.Warp(img, toQuad(o.Quad))
	if err != nil {
		return RunOutput{Outputs: map[string]Value{"bild": src}, Note: "Entzerren nicht möglich (" + err.Error() + "), Bild unverändert weitergegeben."}, nil
	}
	v, err := e.storeJPEG(ctx, out, 92)
	if err != nil {
		return RunOutput{}, err
	}
	return RunOutput{Outputs: map[string]Value{"bild": v}, Note: fmt.Sprintf("Entzerrt auf %d×%d Pixel.", out.Bounds().Dx(), out.Bounds().Dy())}, nil
}

func runBereinigen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	img, err := e.loadImage(ctx, in.Inputs["bild"].Ref)
	if err != nil {
		return RunOutput{}, err
	}
	out := imaging.Clean(img, imaging.CleanOptions{
		Grayscale:  flag(in.Params, "graustufen", true),
		Contrast:   num(in.Params, "kontrast", 1.3),
		Sharpen:    flag(in.Params, "schaerfen", false),
		BlackWhite: flag(in.Params, "schwarzweiss", false),
		Shadows:    flag(in.Params, "schatten", false),
	})
	v, err := e.storeJPEG(ctx, out, 90)
	if err != nil {
		return RunOutput{}, err
	}
	return RunOutput{Outputs: map[string]Value{"bild": v}, Note: fmt.Sprintf("Kontrast %.2f.", num(in.Params, "kontrast", 1.3))}, nil
}

func runKontrast(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	img, err := e.loadImage(ctx, in.Inputs["bild"].Ref)
	if err != nil {
		return RunOutput{}, err
	}
	contrast := num(in.Params, "kontrast", 1.3)
	out := imaging.ContrastGray(img, flag(in.Params, "graustufen", true), contrast, flag(in.Params, "schwarzweiss", false))
	v, err := e.storeJPEG(ctx, out, 90)
	if err != nil {
		return RunOutput{}, err
	}
	return RunOutput{Outputs: map[string]Value{"bild": v}, Note: fmt.Sprintf("Kontrast %.2f.", contrast)}, nil
}

func runSchaerfen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	img, err := e.loadImage(ctx, in.Inputs["bild"].Ref)
	if err != nil {
		return RunOutput{}, err
	}
	sharpen := flag(in.Params, "schaerfen", true)
	shadows := flag(in.Params, "schatten", false)
	out := imaging.SharpenShadows(img, sharpen, shadows)
	v, err := e.storeJPEG(ctx, out, 90)
	if err != nil {
		return RunOutput{}, err
	}
	note := "Geschärft."
	if shadows && sharpen {
		note = "Geschärft, Schatten ausgeglichen."
	} else if shadows {
		note = "Schatten ausgeglichen."
	} else if !sharpen {
		note = "Bild unverändert weitergegeben."
	}
	return RunOutput{Outputs: map[string]Value{"bild": v}, Note: note}, nil
}

// classifier liefert den Vision-Client für die Ausrichtung.
// Ein gesetztes env.Vision geht vor, sonst der Liquid-Client aus den Einstellungen.
func (e *Env) classifier() Classifier {
	if e != nil && e.Vision != nil {
		return e.Vision
	}
	if e == nil {
		return nil
	}
	c := e.liquid()
	if c == nil {
		return nil
	}
	return c
}

func (e *Env) orientModel(hasVision bool) string {
	if !hasVision {
		return "klassisch"
	}
	if e != nil && e.Deps.Settings != nil {
		if m := strings.TrimSpace(e.Deps.Settings.Get(core.SettingVisionModel)); m != "" {
			return m
		}
	}
	return "d1.3-ultra"
}

func withOrient(src Value, grad int, ausrichtung string, sicherheit float64, model string) Value {
	meta := map[string]any{}
	if len(src.Data) > 0 {
		_ = json.Unmarshal(src.Data, &meta)
	}
	if meta == nil {
		meta = map[string]any{}
	}
	meta["gedreht_grad"] = grad
	meta["ausrichtung"] = ausrichtung
	meta["sicherheit"] = sicherheit
	meta["model"] = model
	src.Data = JSON(meta)
	return src
}

// auto_drehen richtet ein um 90°, 180° oder 270° gedrehtes Dokument auf.
// Ohne Vision-Client, bei Fehler oder unter min_sicherheit bleibt das Bild liegen.
func runAutoDrehen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	src := in.Inputs["bild"]
	minConf := num(in.Params, "min_sicherheit", 0.70)
	c := e.classifier()
	if c == nil {
		v := withOrient(src, 0, "aufrecht", 0, "klassisch")
		return RunOutput{Outputs: map[string]Value{"bild": v}, Note: "Kein Bildmodell, Ausrichtung unverändert."}, nil
	}
	model := e.orientModel(true)
	img, err := e.loadImage(ctx, src.Ref)
	if err != nil {
		return RunOutput{}, err
	}
	jpg, err := modelJPEG(img)
	if err != nil {
		v := withOrient(src, 0, "aufrecht", 0, model)
		return RunOutput{Outputs: map[string]Value{"bild": v}, Note: "Bild für die Ausrichtung nicht lesbar, unverändert weitergegeben."}, nil
	}
	typ, conf, _, err := c.Classify(ctx, "Ausrichtung eines Papierdokuments. 0 und 0,00 sind hier keine Klassen.", jpg, orientCriteria)
	if err != nil {
		v := withOrient(src, 0, "", 0, model)
		return RunOutput{Outputs: map[string]Value{"bild": v}, Note: "Ausrichtung nicht erkannt (" + err.Error() + "), Bild unverändert weitergegeben."}, nil
	}
	grad, known := orientDegrees[typ]
	if !known || conf < minConf || grad == 0 {
		if !known {
			typ = ""
		}
		v := withOrient(src, 0, typ, conf, model)
		note := "Bild steht aufrecht, keine Drehung."
		if grad != 0 && conf < minConf {
			note = fmt.Sprintf("Ausrichtung %s nur mit Sicherheit %.2f, unter %.2f, Bild unverändert.", typ, conf, minConf)
		} else if !known {
			note = "Ausrichtung nicht eindeutig, Bild unverändert weitergegeben."
		}
		return RunOutput{Outputs: map[string]Value{"bild": v}, Note: note}, nil
	}
	out := imaging.Rotate90(img, grad)
	v, err := e.storeJPEG(ctx, out, 92)
	if err != nil {
		return RunOutput{}, err
	}
	b := out.Bounds()
	var meta map[string]any
	_ = json.Unmarshal(v.Data, &meta)
	if meta == nil {
		meta = map[string]any{}
	}
	meta["width"] = b.Dx()
	meta["height"] = b.Dy()
	v.Data = JSON(meta)
	v = withOrient(v, grad, typ, conf, model)
	return RunOutput{Outputs: map[string]Value{"bild": v}, Note: fmt.Sprintf("Um %d° im Uhrzeigersinn gedreht (%s, Sicherheit %.2f).", grad, typ, conf)}, nil
}

// umrandung_einzeichnen: with an outline the document quad is drawn; with
// fields (and their frames) the field frames are drawn.
func runUmrandung(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	img, err := e.loadImage(ctx, in.Inputs["bild"].Ref)
	if err != nil {
		return RunOutput{}, err
	}
	col, err := imaging.ParseHexColor(str(in.Params, "farbe", "#E4572E"))
	if err != nil {
		col, _ = imaging.ParseHexColor("#E4572E")
	}
	note := "Nichts einzuzeichnen."
	var out image.Image = img
	o, hasOutline := readOutline(in.Inputs["umriss"])
	if hasOutline {
		out = imaging.DrawQuad(out, toQuad(o.Quad), col)
		note = "Dokumentviereck eingezeichnet."
	}
	if fv, ok := in.Inputs["felder"]; ok {
		var f Fields
		_ = json.Unmarshal(fv.Data, &f)
		bw, bh := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
		var marks []imaging.Mark
		for k, fld := range f.Fields {
			if fld.Box == nil {
				continue
			}
			box := imaging.Box{Top: fld.Box.Top, Bottom: fld.Box.Bottom, Left: fld.Box.Left, Right: fld.Box.Right}
			if hasOutline && o.Found && o.Method != "ganzes_bild" && bw > 0 && bh > 0 {
				// Die Feldrahmen liegen auf dem entzerrten Blatt; hier werden sie
				// in das Viereck auf dem Original zurückgelegt.
				box = boxInQuad(box, o.Quad, bw, bh)
			}
			marks = append(marks, imaging.Mark{Label: k, Confidence: fld.Confidence, Box: box})
		}
		if len(marks) > 0 {
			out = imaging.DrawMarks(out, marks)
			if hasOutline {
				note = fmt.Sprintf("Dokumentviereck und %d Feldrahmen eingezeichnet.", len(marks))
			} else {
				note = fmt.Sprintf("%d Feldrahmen eingezeichnet.", len(marks))
			}
		}
	}
	v, err := e.storeJPEG(ctx, out, 90)
	if err != nil {
		return RunOutput{}, err
	}
	return RunOutput{Outputs: map[string]Value{"bild": v}, Note: note}, nil
}

// boxInQuad maps a frame given in fractions of the straightened sheet back
// into the quad on the original image (bilinear, close enough for mild
// perspective) and returns its bounding frame in fractions of the original.
func boxInQuad(b imaging.Box, q [4][2]float64, w, h float64) imaging.Box {
	proj, err := imaging.UnitToQuad(toQuad(q))
	at := func(u, v float64) (float64, float64) {
		var x, y float64
		if err == nil {
			x, y = proj(u, v) // Homographie, wie beim Entzerren
		} else {
			x = (1-u)*(1-v)*q[0][0] + u*(1-v)*q[1][0] + u*v*q[2][0] + (1-u)*v*q[3][0]
			y = (1-u)*(1-v)*q[0][1] + u*(1-v)*q[1][1] + u*v*q[2][1] + (1-u)*v*q[3][1]
		}
		return x / w, y / h
	}
	out := imaging.Box{Top: 1, Left: 1}
	for _, c := range [][2]float64{{b.Left, b.Top}, {b.Right, b.Top}, {b.Right, b.Bottom}, {b.Left, b.Bottom}} {
		x, y := at(c[0], c[1])
		out.Left, out.Right = min(out.Left, x), max(out.Right, x)
		out.Top, out.Bottom = min(out.Top, y), max(out.Bottom, y)
	}
	return out
}
