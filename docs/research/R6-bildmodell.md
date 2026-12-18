# R6 · Bildmodell und Bildverarbeitung in Go

Stand 18.12.2026, 13:00. Geprüft heute an docs.liquid.ai, der Modellliste von OpenRouter und proxy.golang.org. **Kein API-Aufruf getestet (kein Schlüssel vorhanden), kein Go-Code übersetzt.**

## Entscheidung

1. **„d1.2-ultra“ gibt es wirklich.** Es ist ein gehostetes *Decision Model* von Liquid AI (Text, Bilder, Audio), Kennung `d1.2-ultra`, nur über die Liquid-API, nicht über OpenRouter. Wir nehmen es wie gewünscht.
2. **Es liefert Rahmen, keine Eckpunkte.** Antworttyp `box` gibt `top/bottom/left/right` als Bruchteile des Bildes plus `found` und `confidence`. Die vier Ecken verfeinern wir klassisch in Go innerhalb des Rahmens. Derselbe Code ist der Notbetrieb ohne Schlüssel.
3. **Text lesen:** `lfm3-vl-2b` über dieselbe Liquid-API (OpenAI-kompatibel), gleicher Schlüssel. **Felder und Sicherheiten:** wieder `d1.2-ultra`, diesmal mit dem OCR-Text als `state` und typisierten Fragen (`text`, `number`, `date`, `choice`, `noul`). Jede Antwort bringt eine Wahrscheinlichkeit mit, an der der Workflow verzweigt.
4. **Bildverarbeitung ohne CGO:** Standardbibliothek + `github.com/disintegration/imaging` (EXIF-Drehung, Skalieren, Graustufen, Kontrast) + eigene Homographie (60 Zeilen, unten). PDF: `github.com/klippa-app/go-pdfium` im WebAssembly-Modus. HEIC: `github.com/gen2brain/heic`.
5. **Peter muss liefern:** einen Schlüssel von console.liquid.ai (Dashboard → API Keys, beginnt mit `liquid_`), als `LIQUID_API_KEY`.

## 1. Modelle und Zugang (gesehen)

| Kennung | Endpunkt | Preis | Wofür |
| --- | --- | --- | --- |
| `d1.2-ultra` | `POST https://api.liquid.ai/decisions/v1/systemone` | 0,042 $ je 1 Mio. Eingabe-Token, Ausgabe 0 | Rahmen, Typ, Qualitätsprüfung, Felder |
| `d1.3-ultra` | derselbe | 0,042 $ | Nachfolger; liest Zahlen und Datum direkt aus dem Bild (`"parts": true`). Umstieg = eine Einstellung |
| `lfm3-vl-2b` | `POST https://api.liquid.ai/openai/v1/chat/completions` | nicht nachgesehen (console.liquid.ai) | OCR-Text |

- Bildkosten d1: 1,5 Token je 32×32-Feld. Ein Bild 1600×1200 ≈ 2 850 Token ≈ 0,00012 $. Das Bild zählt je Anfrage einmal, egal wie viele Fragen.
- Grenzen d1: JPEG, PNG, WebP; JSON-Rumpf unter 4,5 MB; höchstens 10 000 Felder je Anfrage; bis 128 Fragen; **bei `box`/`boxes` genau ein Bild**. Deshalb vor dem Senden auf längste Seite 1600 px verkleinern, JPEG Qualität 85.
- OpenRouter führt von Liquid heute nur Textmodelle (`liquid/lfm-3-1.7b`, `liquid/lfm-2.5-24b-a2b`), kein Bildmodell und kein d1. Die Annahme „LFM2.5-VL-3B über OpenRouter“ aus PLAN.md stimmt nicht mehr.
- Lokal später: `d1-2B` (offene Gewichte, 1,9 Mrd. Parameter, gleiche Fragetypen einschließlich `box`) und `LFM3-VL-2B` (GGUF, ONNX). Die Bausteine bleiben gleich, nur die Adresse ändert sich.
- Zuverlässigkeit der Rahmen: Die Doku nennt keine Messwerte für Dokumente und rät, Schwellen an eigenen Daten zu kalibrieren. Deshalb immer prüfen und klassisch nachschärfen.

## 2. Ablauf je Dokument

```
Eingang → normalisieren (EXIF, HEIC, PDF-Seite → image.Image, Kopie max. 1600 px)
A  d1.2-ultra + Bild: box "dokument", noul "unscharf", noul "vollstaendig", noul "ist_dokument"
B  Ecken: klassische Suche im Rahmen (+3 % Rand) → geprüftes Viereck, sonst Rahmen als Viereck
C  Entzerren (Homographie) → Bereinigen (Graustufen, Kontrast) → „bereinigt“
D  lfm3-vl-2b + bereinigtes Bild → Text
E  d1.2-ultra + Text als state: choice "typ", Felder als text/number/date
F  d1.2-ultra + bereinigtes Bild: box je Feld ("Der Gesamtbetrag") → Umrandungen → „markiert“
```

A, E und F sind je eine Anfrage. Bei PDF mit Textebene entfallen A–D (Text direkt aus pdfium).

## 3. Aufruf aus Go (d1)

```go
type d1Req struct {
	Model     string           `json:"model"`
	State     string           `json:"state"`
	Images    []string         `json:"images,omitempty"` // "data:image/jpeg;base64,..."
	Questions map[string]d1Q   `json:"questions"`
}
type d1Q struct {
	Type         string            `json:"type"` // noul|choice|box|boxes|text|number|date
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria,omitempty"`
	Max          int               `json:"max,omitempty"`
}
type d1Box struct{ Top, Bottom, Left, Right float64 }
type d1A struct {
	Type          string             `json:"type"`
	Noul          *float64           `json:"noul"`
	Choice        string             `json:"choice"`
	Probabilities map[string]float64 `json:"probabilities"`
	Confidence    float64            `json:"confidence"`
	Found         float64            `json:"found"`
	Box           *d1Box             `json:"box"`
	Boxes         []struct{ Box *d1Box; Found, Confidence float64 } `json:"boxes"`
	Text          *string            `json:"text"`
	Number        *float64           `json:"number"`
	Date          *string            `json:"date"`
	Span          []int              `json:"span"`
}
type d1Resp struct{ Answers map[string]d1A `json:"answers"` }

func askD1(ctx context.Context, key string, req d1Req) (*d1Resp, error) {
	body, _ := json.Marshal(req)
	var last error
	for try := 0; try < 3; try++ {
		if try > 0 { time.Sleep(time.Duration(try*try) * time.Second) }
		r, _ := http.NewRequestWithContext(ctx, "POST", "https://api.liquid.ai/decisions/v1/systemone", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(r)
		if err != nil { last = err; continue }
		raw, _ := io.ReadAll(res.Body); res.Body.Close()
		if res.StatusCode == 429 || res.StatusCode >= 500 { last = fmt.Errorf("d1 %d", res.StatusCode); continue }
		if res.StatusCode != 200 { return nil, fmt.Errorf("d1 %d: %.300s", res.StatusCode, raw) } // 4xx: nicht wiederholen
		var out d1Resp
		if err := json.Unmarshal(raw, &out); err != nil { last = err; continue }
		last = nil
		for name := range req.Questions {
			if _, ok := out.Answers[name]; !ok { last = fmt.Errorf("Antwort %q fehlt", name) }
		}
		if last == nil { return &out, nil }
	}
	return nil, last
}
```

Anfrage A und die erwartete Antwort (Form laut Doku):

```go
req := d1Req{Model: "d1.2-ultra", State: "Handyfoto eines Papierdokuments (Beleg, Rechnung, Brief).",
	Images: []string{"data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg)},
	Questions: map[string]d1Q{
		"dokument":     {Type: "box", Instructions: "Das ganze Blatt Papier bzw. der ganze Beleg, mit allen Rändern."},
		"ist_dokument": {Type: "noul", Instructions: "Zeigt das Bild ein Dokument mit lesbarem Text?"},
		"unscharf":     {Type: "noul", Instructions: "Ist der Text unscharf oder verwackelt und dadurch schwer lesbar?"},
		"vollstaendig": {Type: "noul", Instructions: "Sind alle vier Ränder des Dokuments im Bild sichtbar?"},
	}}
```
```json
{"answers": {
  "dokument": {"type":"box","box":{"top":0.08,"bottom":0.93,"left":0.12,"right":0.88},"found":0.97,"confidence":0.81},
  "ist_dokument": {"type":"noul","noul":0.99}, "unscharf": {"type":"noul","noul":0.07}, "vollstaendig": {"type":"noul","noul":0.94}},
 "usage": {"input_tokens": 3100, "output_tokens": 0}}
```

Prüfung nach der Antwort: `box != nil`, `found ≥ 0.5`, `0 ≤ left < right ≤ 1`, `0 ≤ top < bottom ≤ 1`, Fläche ≥ 10 % des Bildes. Sonst klassische Suche im ganzen Bild; scheitert auch die, Rückfrage. Felder (E): `{"betrag": {Type:"number", Instructions:"Gesamtbetrag brutto"}, "datum": {Type:"date", ...}, "typ": {Type:"choice", Criteria:{"rechnung":"…","kassenbon":"…","brief":"…","sonstiges":"…"}}}`; Antwort z. B. `{"type":"number","number":1234.5,"unit":"EUR","text":"1 234,50 EUR","span":[42,54],"found":0.96}`. Ist `found < 0.5`, sind Wert und `span` `null`.

OCR (D): wie OpenAI, `model: "lfm3-vl-2b"`, Nachricht mit `{"type":"text","text":"Gib den gesamten Text des Dokuments zeilenweise wieder, ohne Kommentar."}` und `{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,…"}}`, dazu `temperature: 0.1`, `top_k: 50`, `repetition_penalty: 1.1`. Antwort in `choices[0].message.content`. Leerer Text oder unter 20 Zeichen: einmal wiederholen, dann Rückfrage. Achtung: Das Modell kann vor der Antwort „nachdenken“; `max_tokens` großzügig (4096) setzen.

## 4. Entzerren in reinem Go

`golang.org/x/image/draw` kann nur affine Abbildungen, keine Perspektive. Also selbst: Homographie von Ziel nach Quelle lösen (8 Unbekannte), dann jedes Zielpixel rückwärts abbilden, bilinear abtasten.

```go
type Pt struct{ X, Y float64 }

// quad: Ecken im Quellbild in der Reihenfolge oben-links, oben-rechts, unten-rechts, unten-links.
func Warp(src image.Image, quad [4]Pt) *image.RGBA {
	d := func(a, b Pt) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }
	w := int(math.Max(d(quad[0], quad[1]), d(quad[3], quad[2])))
	h := int(math.Max(d(quad[0], quad[3]), d(quad[1], quad[2])))
	dst := [4]Pt{{0, 0}, {float64(w), 0}, {float64(w), float64(h)}, {0, float64(h)}}
	var m [8][9]float64 // Ziel (u,v) → Quelle (x,y)
	for i := 0; i < 4; i++ {
		u, v, x, y := dst[i].X, dst[i].Y, quad[i].X, quad[i].Y
		m[2*i] = [9]float64{u, v, 1, 0, 0, 0, -u * x, -v * x, x}
		m[2*i+1] = [9]float64{0, 0, 0, u, v, 1, -u * y, -v * y, y}
	}
	for c := 0; c < 8; c++ { // Gauß-Jordan mit Pivotsuche
		p := c
		for r := c + 1; r < 8; r++ { if math.Abs(m[r][c]) > math.Abs(m[p][c]) { p = r } }
		m[c], m[p] = m[p], m[c]
		for r := 0; r < 8; r++ {
			if r == c { continue }
			f := m[r][c] / m[c][c]
			for k := c; k < 9; k++ { m[r][k] -= f * m[c][k] }
		}
	}
	var hh [8]float64
	for i := range hh { hh[i] = m[i][8] / m[i][i] }
	b := src.Bounds()
	rgba := image.NewRGBA(b); draw.Draw(rgba, b, src, b.Min, draw.Src) // einmal umwandeln, dann schneller Zugriff
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for v := 0; v < h; v++ {
		for u := 0; u < w; u++ {
			fu, fv := float64(u)+0.5, float64(v)+0.5
			z := hh[6]*fu + hh[7]*fv + 1
			x := (hh[0]*fu+hh[1]*fv+hh[2])/z - 0.5
			y := (hh[3]*fu+hh[4]*fv+hh[5])/z - 0.5
			x0, y0 := int(math.Floor(x)), int(math.Floor(y))
			if x0 < 0 || y0 < 0 || x0+1 >= b.Dx() || y0+1 >= b.Dy() { continue }
			ax, ay := x-float64(x0), y-float64(y0)
			o, s, st := out.PixOffset(u, v), rgba.PixOffset(b.Min.X+x0, b.Min.Y+y0), rgba.Stride
			for c := 0; c < 3; c++ {
				top := float64(rgba.Pix[s+c])*(1-ax) + float64(rgba.Pix[s+4+c])*ax
				bot := float64(rgba.Pix[s+st+c])*(1-ax) + float64(rgba.Pix[s+st+4+c])*ax
				out.Pix[o+c] = uint8(top*(1-ay) + bot*ay + 0.5)
			}
			out.Pix[o+3] = 255
		}
	}
	return out
}
```

Entzerrt wird das **Original in voller Auflösung**; die Ecken aus der verkleinerten Kopie vorher mit dem Skalierungsfaktor multiplizieren. Bei entartetem Viereck (`m[c][c]` nahe 0) abbrechen und nur zuschneiden.

**Bereinigen** mit `disintegration/imaging` (v1.6.2, rein Go, alt, aber stabil): `imaging.Grayscale`, danach eigene Histogramm-Spreizung (1. und 99. Perzentil auf 0 und 255, über eine 256er-Tabelle), optional `imaging.Sharpen(img, 0.8)`. Hartes Schwarzweiß (Otsu) nur als abschaltbare Knoten-Einstellung, weil es Fotos mit Schatten zerstört. Schatten ausgleichen (Hintergrund per großem Weichzeichner schätzen und dividieren): `imaging.Blur(gray, 25)` und pixelweise `min(255, 255*p/bg)`, wenn Zeit bleibt.

**Umrandungen** ohne weitere Bibliothek: Linien selbst zeichnen (für jeden Punkt der Strecke ein gefülltes Quadrat der Strichstärke per `draw.Draw` mit `image.NewUniform(farbe)`), Rahmen = vier Strecken, Beschriftung mit `golang.org/x/image/font/basicfont` und `font.Drawer`. `fogleman/gg` (v1.3.0) ginge auch, ist aber nicht nötig. Im „markiert“-Bild: Dokumentviereck auf dem Original, Feldrahmen auf dem bereinigten Bild, Farbe nach Sicherheit (grün ≥ 0,8, gelb 0,5–0,8).

## 5. PDF und HEIC ohne CGO

- **PDF:** `github.com/klippa-app/go-pdfium` v1.22.0, Paket `webassembly` (pdfium als WASM über wazero, laut README ohne CGO und ohne äußere Abhängigkeiten). Je Seite mit 200 DPI rendern; vorher Text der Seite abfragen: ist eine Textebene da, OCR überspringen. Den Pool einmal beim Start anlegen (das Übersetzen des WASM dauert einige Sekunden) und wiederverwenden. Heute nur Seite 1 bis 3. Genaue Funktionsnamen im README nachschlagen, hier nicht geprüft.
- **HEIC:** `github.com/gen2brain/heic` v0.7.2, Decoder als WASM über wazero; mit Build-Tag `nodynamic`, damit keine Systembibliothek gesucht wird. Ob `init` das Format bei `image.Decode` anmeldet, auf pkg.go.dev prüfen. Scheitert das Dekodieren: Rückfrage „bitte als JPEG hochladen“. Zusätzlich im Browser `accept="image/jpeg,image/png,application/pdf,.heic"`.
- **EXIF-Drehung:** Die Standardbibliothek ignoriert sie, Handyfotos liegen sonst quer. `imaging.Decode(r, imaging.AutoOrientation(true))` für JPEG.

## 6. Sicherheiten und Verzweigung

Alle Werte kommen vom Modell als Wahrscheinlichkeit, nichts wird geschätzt. Schwellen als Knoten-Einstellung, damit der Workflow-Analyst sie ändern kann (Startwerte, unkalibriert):

| Signal | Bedingung | Folge |
| --- | --- | --- |
| `ist_dokument.noul` | < 0,5 | Rückfrage „kein Dokument erkannt“ |
| `dokument.found` / Viereck-Prüfung | < 0,5 bzw. ungültig | klassische Suche, sonst Rückfrage „Ecken setzen“ |
| `unscharf.noul` | > 0,6 | Rückfrage „unscharf, neu aufnehmen?“ |
| `vollstaendig.noul` | < 0,4 | Rückfrage „Rand abgeschnitten“ |
| `typ.confidence` oder Wahl `sonstiges` | < 0,6 | Rückfrage „unbekannter Typ“ → Futter für den Schema-Kurator |
| Feld `found` | < 0,5 fehlt · 0,5–0,8 „bitte prüfen“ | Pflichtfeld fehlt → Rückfrage |

Dokument-Sicherheit = Minimum aus `dokument.found`, `1 − unscharf`, `typ.confidence` und den `found` der Pflichtfelder; ins Protokoll samt Einzelwerten. Zusatzprüfung ohne Modell: Der `text` eines Feldes muss an `span` im OCR-Text stehen (Code-Punkte, Ende ausgeschlossen).

## 7. Notbetrieb ohne Schlüssel (und Eckensuche im Normalbetrieb)

Auf einer Kopie mit 400 px Breite: Graustufen → `imaging.Blur(…, 2)` → Otsu-Schwelle → größte zusammenhängende helle Fläche (Flutfüllung mit Stapel) → Ecken als Extrempunkte:

```go
// mask: true = gehört zur größten hellen Fläche. Liefert OL, OR, UR, UL.
func Corners(mask [][]bool) (q [4]Pt, area int) {
	best := [4]float64{math.Inf(1), math.Inf(-1), math.Inf(-1), math.Inf(1)}
	for y, row := range mask { for x, on := range row {
		if !on { continue }
		area++
		fx, fy := float64(x), float64(y)
		if s := fx + fy; s < best[0] { best[0], q[0] = s, Pt{fx, fy} } // oben links
		if s := fx - fy; s > best[1] { best[1], q[1] = s, Pt{fx, fy} } // oben rechts
		if s := fx + fy; s > best[2] { best[2], q[2] = s, Pt{fx, fy} } // unten rechts
		if s := fx - fy; s < best[3] { best[3], q[3] = s, Pt{fx, fy} } // unten links
	}}
	return
}
```

Gültig, wenn die Fläche ≥ 20 % des Suchbereichs ist, das Viereck konvex ist und seine Fläche (Schuhband-Formel) höchstens 25 % von der Maskenfläche abweicht. Sonst: Rahmen bzw. ganzes Bild als Viereck. Grenze: Das klappt bei hellem Papier auf dunklerem Grund, nicht bei weißem Papier auf weißem Tisch. Ohne Schlüssel gibt es keinen Text; die Demo zeigt dann Entzerren und Bereinigen und stellt für Typ und Felder die Rückfrage. Das im README ehrlich sagen.

## 8. Heute weglassen

Lokale Modelle (`d1-2B`, ONNX) · Layout-Analyse mit Tabellen · mehrseitige PDFs über Seite 3 · Kalibrierung der Schwellen an eigenen Daten · Schattenausgleich und Entrauschen · Handschrift · Eckpunkte direkt vom Sprachmodell (`point_2d` bei LFM3-VL, für Dokumentecken unbelegt) · zweites Modell als Gegenprobe · Zwischenspeicher für Modellantworten.

## Offene Risiken

- Ohne `LIQUID_API_KEY` läuft nur Abschnitt 7. Ersatzweg, falls Peter keinen Schlüssel bekommt: ein Bildmodell über OpenRouter mit `response_format` JSON (dort gesehen z. B. `google/gemma-4-26b-a4b-it`); dann fehlen die kalibrierten Wahrscheinlichkeiten. Entscheidung bei K0.
- Antwortform und Fehlercodes stammen aus der Doku, nicht aus einem echten Aufruf. Den ersten Aufruf mit einem Beispielbeleg sofort machen und die rohe Antwort ins Repo legen (`app/testdata/`).

Quellen: docs.liquid.ai/lfm/models/decision-models · docs.liquid.ai/lfm/models/d1 · docs.liquid.ai/api/guides/vision · docs.liquid.ai/lfm/key-concepts/vision-capabilities · openrouter.ai/api/v1/models · github.com/klippa-app/go-pdfium · github.com/gen2brain/heic
