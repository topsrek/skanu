package imaging

import (
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testdata = "../../testdata"

type line struct {
	x, y, size int
	s          string
}

func sheet(w, h int, lines []line, rules []int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{0xF4, 0xF2, 0xEC, 0xFF}), image.Point{}, draw.Src)
	ink := color.RGBA{0x1C, 0x1C, 0x22, 0xFF}
	for _, l := range lines {
		x := l.x
		if x < 0 { // rechtsbündig an -x
			f := faceFor(l.size)
			d := 0
			for _, r := range l.s {
				a, _ := f.GlyphAdvance(r)
				d += a.Round()
			}
			x = -l.x - d
		}
		drawText(img, x, l.y, l.s, faceFor(l.size), ink)
	}
	for _, y := range rules {
		fillRect(img, image.Rect(w/12, y, w-w/12, y+3), ink)
	}
	return img
}

func rechnungSheet() *image.RGBA {
	w, h := 1000, 1414
	r := -(w - 85)
	ls := []line{
		{85, 130, 34, "Tischlerei Holzmann GmbH"},
		{85, 170, 20, "Werkstattgasse 12 · 1120 Wien · UID ATU12345678"},
		{85, 300, 22, "Frau Maria Beispiel"}, {85, 332, 22, "Lindenweg 4"}, {85, 364, 22, "8010 Graz"},
		{85, 500, 58, "RECHNUNG"},
		{85, 560, 22, "Rechnungsnummer: 2026-0417"}, {r, 560, 22, "Datum: 11.12.2026"},
		{85, 680, 22, "Pos  Beschreibung"}, {r, 680, 22, "Betrag EUR"},
		{85, 740, 22, "1    Esstisch Eiche, 180 × 90 cm"}, {r, 740, 22, "1.240,00"},
		{85, 785, 22, "2    Lieferung und Montage"}, {r, 785, 22, "120,00"},
		{85, 830, 22, "3    Oberflächenbehandlung Öl"}, {r, 830, 22, "88,00"},
		{85, 930, 22, "Nettobetrag"}, {r, 930, 22, "1.448,00"},
		{85, 975, 22, "Umsatzsteuer 20 %"}, {r, 975, 22, "289,60"},
		{85, 1045, 30, "Gesamtbetrag"}, {r, 1045, 30, "1.737,60 EUR"},
		{85, 1200, 20, "Zahlbar binnen 14 Tagen ohne Abzug. IBAN AT61 1904 3002 3457 3201"},
		{85, 1232, 20, "Vielen Dank für Ihren Auftrag!"},
	}
	return sheet(w, h, ls, []int{700, 870, 1000})
}

func bonSheet() *image.RGBA {
	w, h := 420, 1150
	r := -(w - 35)
	ls := []line{
		{95, 90, 44, "MARKT 24"}, {70, 135, 20, "Hauptplatz 3, 4020 Linz"},
		{35, 230, 22, "Vollmilch 1 l"}, {r, 230, 22, "1,49"},
		{35, 270, 22, "Bauernbrot"}, {r, 270, 22, "3,90"},
		{35, 310, 22, "Äpfel 1 kg"}, {r, 310, 22, "2,79"},
		{35, 350, 22, "Kaffee 500 g"}, {r, 350, 22, "7,99"},
		{35, 390, 22, "Butter 250 g"}, {r, 390, 22, "2,89"},
		{35, 430, 22, "Nudeln 2 ×"}, {r, 430, 22, "2,58"},
		{35, 470, 22, "Tomaten"}, {r, 470, 22, "1,83"},
		{35, 570, 34, "SUMME EUR"}, {r, 570, 34, "23,47"},
		{35, 640, 20, "enthaltene USt 10 %"}, {r, 640, 20, "2,13"},
		{35, 680, 20, "Bankomat"}, {r, 680, 20, "23,47"},
		{35, 790, 20, "18.12.2026  09:41  Kassa 2"},
		{35, 830, 20, "Beleg-Nr. 004711"},
		{70, 980, 22, "Danke für Ihren Einkauf!"},
	}
	return sheet(w, h, ls, []int{180, 510, 730})
}

func background(w, h int, rng *rand.Rand) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			grain := 6 * math.Sin(float64(y)/7+3*math.Sin(float64(x)/190))
			v := 0.75 + 0.35*float64(x)/float64(w) + 0.15*float64(y)/float64(h)
			n := rng.NormFloat64() * 5
			o := img.PixOffset(x, y)
			for c, base := range [3]float64{70, 52, 40} {
				img.Pix[o+c] = uint8(math.Max(0, math.Min(255, (base+grain)*v+n)))
			}
			img.Pix[o+3] = 255
		}
	}
	return img
}

// photo legt das Blatt perspektivisch auf den Hintergrund (2×2-Überabtastung, Schattenverlauf, Rauschen).
func photo(bg, sh *image.RGBA, q Quad, rng *rand.Rand) *image.RGBA {
	sw, shh := float64(sh.Bounds().Dx()), float64(sh.Bounds().Dy())
	hh, err := homography([4]Pt(q), [4]Pt{{0, 0}, {sw, 0}, {sw, shh}, {0, shh}})
	if err != nil {
		panic(err)
	}
	out := toRGBA(bg)
	W, H := out.Bounds().Dx(), out.Bounds().Dy()
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			if !inQuad(q, float64(x), float64(y)) && !inQuad(q, float64(x)+1, float64(y)+1) &&
				!inQuad(q, float64(x)+1, float64(y)) && !inQuad(q, float64(x), float64(y)+1) {
				continue
			}
			o := out.PixOffset(x, y)
			var acc [3]float64
			for _, s := range [4][2]float64{{.25, .25}, {.75, .25}, {.25, .75}, {.75, .75}} {
				u, v := applyH(&hh, float64(x)+s[0], float64(y)+s[1])
				if u < 0 || v < 0 || u >= sw-1 || v >= shh-1 {
					for c := 0; c < 3; c++ {
						acc[c] += float64(out.Pix[o+c])
					}
					continue
				}
				shade := 0.80 + 0.20*u/sw - 0.08*v/shh
				u0, v0 := int(u), int(v)
				au, av := u-float64(u0), v-float64(v0)
				p := sh.PixOffset(u0, v0)
				for c := 0; c < 3; c++ {
					t := float64(sh.Pix[p+c])*(1-au) + float64(sh.Pix[p+4+c])*au
					b := float64(sh.Pix[p+sh.Stride+c])*(1-au) + float64(sh.Pix[p+sh.Stride+4+c])*au
					acc[c] += (t*(1-av) + b*av) * shade
				}
			}
			n := rng.NormFloat64() * 3
			for c := 0; c < 3; c++ {
				out.Pix[o+c] = uint8(math.Max(0, math.Min(255, acc[c]/4+n)))
			}
		}
	}
	return out
}

var (
	quadRechnung = Quad{{455, 95}, {1150, 60}, {1255, 1085}, {330, 1140}}
	quadBon      = Quad{{690, 110}, {965, 150}, {925, 1090}, {610, 1050}}
)

func writeJPEG(t testing.TB, path string, img image.Image) {
	t.Helper()
	b, err := EncodeJPEG(img, 88)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// ensureTestdata erzeugt die Testbilder, wenn sie fehlen (oder mit SKANU_GEN=1 neu).
func ensureTestdata(t testing.TB) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(testdata, "kein_dokument.jpg")); err == nil && os.Getenv("SKANU_GEN") == "" {
		return
	}
	rng := rand.New(rand.NewSource(7))
	writeJPEG(t, filepath.Join(testdata, "rechnung_schief.jpg"), photo(background(1600, 1200, rng), rechnungSheet(), quadRechnung, rng))
	writeJPEG(t, filepath.Join(testdata, "kassenbon_schief.jpg"), photo(background(1600, 1200, rng), bonSheet(), quadBon, rng))
	writeJPEG(t, filepath.Join(testdata, "kein_dokument.jpg"), background(1600, 1200, rng))
}

func load(t testing.TB, name string) image.Image {
	t.Helper()
	ensureTestdata(t)
	data, err := os.ReadFile(filepath.Join(testdata, name))
	if err != nil {
		t.Fatal(err)
	}
	img, err := Decode(data, "")
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestContrastGrayAndSharpenShadows(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{uint8(20 + x*6), uint8(30 + y*4), 90, 255})
		}
	}
	gray := ContrastGray(img, true, 1.3, false)
	if gray.Bounds().Dx() != 32 || gray.Bounds().Dy() != 32 {
		t.Fatalf("Kontrast ändert die Größe: %v", gray.Bounds())
	}
	r, g, b, _ := gray.At(10, 10).RGBA()
	if r != g || g != b {
		t.Fatalf("ContrastGray ist nicht grau: %d %d %d", r, g, b)
	}
	sharp := SharpenShadows(img, true, true)
	if sharp.Bounds() != img.Bounds() {
		t.Fatalf("SharpenShadows ändert die Größe: %v", sharp.Bounds())
	}
	if Clean(img, CleanOptions{Grayscale: true, Contrast: 1.3, Sharpen: true}) == nil {
		t.Fatal("Clean liefert nil")
	}
}

func TestKette(t *testing.T) {
	for _, c := range []struct {
		name string
		want Quad
	}{{"rechnung_schief", quadRechnung}, {"kassenbon_schief", quadBon}} {
		img := load(t, c.name+".jpg")
		q, ok, conf := FindDocument(img, nil)
		t.Logf("%s: ok=%v conf=%.3f quad=%.0f schärfe=%.0f", c.name, ok, conf, q, Sharpness(img))
		if !ok || conf < 0.8 {
			t.Fatalf("%s: Dokument nicht gefunden (ok=%v conf=%.2f)", c.name, ok, conf)
		}
		for i := range q {
			if d := math.Hypot(q[i].X-c.want[i].X, q[i].Y-c.want[i].Y); d > 12 {
				t.Errorf("%s: Ecke %d liegt %.1f px daneben (%v statt %v)", c.name, i, d, q[i], c.want[i])
			}
		}
		flat, err := Warp(img, q)
		if err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(testdata, "out")
		writeJPEG(t, filepath.Join(out, c.name+"_1_viereck.jpg"), DrawQuad(img, q, nil))
		writeJPEG(t, filepath.Join(out, c.name+"_2_entzerrt.jpg"), flat)
		clean := Clean(flat, CleanOptions{Grayscale: true, Contrast: 1, Sharpen: true, Shadows: true})
		writeJPEG(t, filepath.Join(out, c.name+"_3_bereinigt.jpg"), clean)
		writeJPEG(t, filepath.Join(out, c.name+"_4_schwarzweiss.jpg"), Clean(flat, CleanOptions{BlackWhite: true, Shadows: true}))
		marks := []Mark{
			{Box: Box{0.33, 0.37, 0.07, 0.42}, Label: "Typ: Rechnung 97 %", Confidence: 0.97},
			{Box: Box{0.71, 0.75, 0.55, 0.93}, Label: "Gesamtbetrag 62 %", Confidence: 0.62},
			{Box: Box{0.01, 0.05, 0.6, 0.99}, Label: "Größe fehlt", Confidence: 0.2},
		}
		writeJPEG(t, filepath.Join(out, c.name+"_5_markiert.jpg"), DrawMarks(clean, marks))
		// Bereinigtes Blatt muss überwiegend weiß sein
		g, _, _ := small400(clean)
		white := 0
		for _, v := range g {
			if v > 200 {
				white++
			}
		}
		if f := float64(white) / float64(len(g)); f < 0.7 {
			t.Errorf("%s: nur %.0f %% des bereinigten Blatts sind hell", c.name, f*100)
		}
	}
}

func TestKeinDokument(t *testing.T) {
	img := load(t, "kein_dokument.jpg")
	q, ok, conf := FindDocument(img, nil)
	t.Logf("kein_dokument: ok=%v conf=%.3f", ok, conf)
	if ok || conf >= 0.5 {
		t.Fatalf("Hintergrund wurde als Dokument erkannt (conf=%.2f)", conf)
	}
	if q != (Quad{{0, 0}, {1600, 0}, {1600, 1200}, {0, 1200}}) {
		t.Errorf("Ersatzviereck ist nicht das ganze Bild: %v", q)
	}
}

func TestWithin(t *testing.T) {
	img := load(t, "rechnung_schief.jpg")
	q, ok, _ := FindDocument(img, &Box{Top: 0.05, Bottom: 0.95, Left: 0.2, Right: 0.79})
	if !ok {
		t.Fatal("im Rahmen nicht gefunden")
	}
	for i := range q {
		if d := math.Hypot(q[i].X-quadRechnung[i].X, q[i].Y-quadRechnung[i].Y); d > 12 {
			t.Errorf("Ecke %d liegt %.1f px daneben: %v", i, d, q[i])
		}
	}
	// Rahmen ohne Dokument: Ersatz ist der Rahmen mit Rand
	q, ok, _ = FindDocument(img, &Box{Top: 0.1, Bottom: 0.5, Left: 0.03, Right: 0.15})
	if ok {
		t.Errorf("leerer Rahmen als Dokument erkannt: %v", q)
	}
	if math.Abs(q[0].X) > 1 || math.Abs(q[2].X-0.18*1600) > 1 {
		t.Errorf("Ersatzviereck falsch: %v", q)
	}
}

func TestWarpEntartet(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	if _, err := Warp(img, Quad{{10, 10}, {50, 50}, {90, 90}, {20, 20}}); err == nil {
		t.Error("entartetes Viereck ohne Fehler")
	}
	if _, err := Warp(img, Quad{{10, 10}, {90, 10}, {10, 90}, {90, 90}}); err == nil {
		t.Error("verschränktes Viereck ohne Fehler")
	}
	out, err := Warp(img, BoxToQuad(Box{0.1, 0.9, 0.2, 0.8}, 100, 100))
	if err != nil || out.Bounds().Dx() != 60 || out.Bounds().Dy() != 80 {
		t.Errorf("Rechteck: %v %v", err, out.Bounds())
	}
}

func TestDecodeEncodeResize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 300, 200))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{200, 30, 30, 255}), image.Point{}, draw.Src)
	j, _ := EncodeJPEG(src, 0)
	p, _ := EncodePNG(src)
	for _, data := range [][]byte{j, p} {
		img, err := Decode(data, "")
		if err != nil || img.Bounds().Dx() != 300 {
			t.Fatalf("Decode: %v", err)
		}
	}
	if b := Resize(src, 150).Bounds(); b.Dx() != 150 || b.Dy() != 100 {
		t.Errorf("Resize: %v", b)
	}
	if Resize(src, 1000) != image.Image(src) {
		t.Error("Resize hat vergrößert")
	}
	if _, err := Decode([]byte("kein bild"), ""); err == nil || !strings.Contains(err.Error(), "nicht unterstützt") {
		t.Errorf("Fehlertext: %v", err)
	}
	if Kind([]byte("%PDF-1.7"), "") != "pdf" || Kind(nil, "image/heic") != "heic" {
		t.Error("Kind")
	}
}

func TestParseHexColor(t *testing.T) {
	c, err := ParseHexColor("#E4572E")
	if err != nil || c != (color.NRGBA{0xE4, 0x57, 0x2E, 0xFF}) {
		t.Errorf("%v %v", c, err)
	}
	if c, _ := ParseHexColor("fff"); c != (color.NRGBA{255, 255, 255, 255}) {
		t.Errorf("%v", c)
	}
	for _, bad := range []string{"", "#12", "#GGGGGG", "rot"} {
		if _, err := ParseHexColor(bad); err == nil {
			t.Errorf("%q ohne Fehler", bad)
		}
	}
}

func TestSharpness(t *testing.T) {
	img := load(t, "rechnung_schief.jpg")
	q, _, _ := FindDocument(img, nil)
	flat, _ := Warp(img, q)
	s1 := Sharpness(flat)
	s2 := Sharpness(Clean(Resize(Resize(flat, 180), 180), CleanOptions{}))
	_ = s2
	blurred := image.NewRGBA(flat.Bounds())
	g, w, h := grayOf(flat)
	g = blurGray(g, w, h, 6)
	for i, v := range g {
		blurred.Pix[4*i], blurred.Pix[4*i+1], blurred.Pix[4*i+2], blurred.Pix[4*i+3] = v, v, v, 255
	}
	sb := Sharpness(blurred)
	t.Logf("Schärfe scharf=%.0f unscharf=%.0f", s1, sb)
	if sb*3 > s1 {
		t.Errorf("unscharfes Bild nicht deutlich schlechter: %.1f gegen %.1f", sb, s1)
	}
}

func TestDrawMarksConcurrent(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 600, 400))
	marks := []Mark{
		{Box: Box{0.1, 0.2, 0.1, 0.4}, Label: "lieferant", Confidence: 0.95},
		{Box: Box{0.3, 0.4, 0.5, 0.9}, Label: "brutto 1.234,56", Confidence: 0.65},
		{Box: Box{0.6, 0.7, 0.2, 0.6}, Label: "waehrung", Confidence: 0.3},
	}
	errs := make(chan error, 16)
	for g := 0; g < 16; g++ {
		go func() {
			for i := 0; i < 20; i++ {
				out := DrawMarks(base, marks)
				if out.Bounds().Dx() != 600 || out.Bounds().Dy() != 400 {
					errs <- os.ErrInvalid
					return
				}
			}
			errs <- nil
		}()
	}
	for g := 0; g < 16; g++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

func TestDecodeDimensionLimit(t *testing.T) {
	// Gültiger PNG-Header (IHDR) mit 50.000×50.000 Pixeln (2.500 MP) -> vor Volldekodierung abgelehnt.
	bigPNG := []byte{
		0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
		0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0xc3, 0x50, // Breite: 50000
		0x00, 0x00, 0xc3, 0x50, // Höhe: 50000
		8, 2, 0, 0, 0,
		0, 0, 0, 0,
	}
	binary.BigEndian.PutUint32(bigPNG[29:33], crc32.ChecksumIEEE(bigPNG[12:29]))
	if _, err := Decode(bigPNG, "image/png"); err == nil || !strings.Contains(err.Error(), "zu groß") {
		t.Fatalf("50000x50000 PNG nicht abgewiesen: %v", err)
	}
}

func TestPDFRenderDPI(t *testing.T) {
	if dpi, err := pdfRenderDPI(595, 842); err != nil || dpi != PDFDPI {
		t.Fatalf("A4: dpi=%d err=%v", dpi, err)
	}
	dpi, err := pdfRenderDPI(5000, 5000)
	if err != nil || dpi >= PDFDPI || dpi < 10 {
		t.Fatalf("Großformat-PDF: dpi=%d err=%v", dpi, err)
	}
	if px := (5000 * float64(dpi) / 72.0); px*px > maxPDFPixels+10000 {
		t.Fatalf("gedeckelte Pixel zu groß: %.0f×%.0f", px, px)
	}
	if _, err := pdfRenderDPI(0, 842); err == nil {
		t.Fatal("Breite 0 ohne Fehler")
	}
	if _, err := pdfRenderDPI(200000, 200000); err == nil {
		t.Fatal("Riesen-PDF ohne Fehler")
	}
}

func TestWarpNaNAndZeroZ(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	if isConvex(Quad{{math.NaN(), 0}, {100, 0}, {100, 100}, {0, 100}}) {
		t.Fatal("isConvex(NaN) muss false sein")
	}
	if isConvex(Quad{{math.Inf(1), 0}, {100, 0}, {100, 100}, {0, 100}}) {
		t.Fatal("isConvex(Inf) muss false sein")
	}
	if _, err := Warp(img, Quad{{math.NaN(), 0}, {90, 0}, {90, 90}, {0, 90}}); err == nil {
		t.Fatal("Warp mit NaN ohne Fehler")
	}
	hh := [8]float64{10, 0, 0, 0, 10, 0, 1, 0}
	x, y := applyH(&hh, -1, 0) // z = 0
	if !isFinite(x) || !isFinite(y) {
		t.Fatalf("applyH bei z=0 lieferte nicht-endliche Werte: %v, %v", x, y)
	}
}
