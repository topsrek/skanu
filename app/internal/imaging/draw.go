package imaging

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type Mark struct {
	Box        Box
	Label      string
	Color      color.Color // nil = nach Confidence: grün ≥0,8, gelb 0,5–0,8, rot darunter
	Confidence float64
}

var (
	ColorGood = color.RGBA{0x2E, 0x9E, 0x5B, 0xFF}
	ColorWarn = color.RGBA{0xE0, 0xA8, 0x00, 0xFF}
	ColorBad  = color.RGBA{0xD6, 0x45, 0x45, 0xFF}
)

// ConfidenceColor: grün ≥0,8, gelb 0,5–0,8, rot darunter.
func ConfidenceColor(c float64) color.Color {
	switch {
	case c >= 0.8:
		return ColorGood
	case c >= 0.5:
		return ColorWarn
	}
	return ColorBad
}

// ParseHexColor liest "#E4572E", "#RGB" oder "#RRGGBBAA".
func ParseHexColor(s string) (color.Color, error) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) == 6 {
		h += "ff"
	}
	var r, g, b, a uint8
	if len(h) != 8 {
		return nil, fmt.Errorf("ungültige Farbe %q (erwartet z. B. #E4572E)", s)
	}
	if _, err := fmt.Sscanf(h, "%02x%02x%02x%02x", &r, &g, &b, &a); err != nil {
		return nil, fmt.Errorf("ungültige Farbe %q (erwartet z. B. #E4572E)", s)
	}
	return color.NRGBA{r, g, b, a}, nil
}

func strokeFor(img image.Image) int {
	b := img.Bounds()
	return max(2, int(math.Round(float64(max(b.Dx(), b.Dy()))/300)))
}

func fillRect(dst *image.RGBA, r image.Rectangle, c color.Color) {
	draw.Draw(dst, r.Intersect(dst.Bounds()), image.NewUniform(c), image.Point{}, draw.Over)
}

func drawLine(dst *image.RGBA, a, b Pt, t int, c color.Color) {
	n := int(math.Hypot(b.X-a.X, b.Y-a.Y)) + 1
	u := image.NewUniform(c)
	for i := 0; i <= n; i++ {
		f := float64(i) / float64(n)
		x, y := int(a.X+(b.X-a.X)*f)-t/2, int(a.Y+(b.Y-a.Y)*f)-t/2
		draw.Draw(dst, image.Rect(x, y, x+t, y+t).Intersect(dst.Bounds()), u, image.Point{}, draw.Src)
	}
}

func fillCircle(dst *image.RGBA, p Pt, r int, c color.Color) {
	cx, cy := int(p.X), int(p.Y)
	for dy := -r; dy <= r; dy++ {
		dx := int(math.Sqrt(float64(r*r - dy*dy)))
		fillRect(dst, image.Rect(cx-dx, cy+dy, cx+dx+1, cy+dy+1), c)
	}
}

// DrawQuad zeichnet das Dokumentviereck auf eine Kopie: Strichstärke passend zur Bildgröße, Ecken als Kreise.
func DrawQuad(img image.Image, quad Quad, c color.Color) *image.RGBA {
	out := toRGBA(img)
	if c == nil {
		c = ColorGood
	}
	t := strokeFor(out)
	for i := 0; i < 4; i++ {
		drawLine(out, quad[i], quad[(i+1)%4], t, c)
	}
	for _, p := range quad {
		fillCircle(out, p, t*3, color.White)
		fillCircle(out, p, t*2, c)
	}
	return out
}

var (
	ttfOnce sync.Once
	ttf     *opentype.Font
)

// faceFor liefert eine neue Go-Bold-Face in der Größe px (je Aufruf eigenständig,
// damit parallele DrawMarks-Aufrufe kein Datenrennen auf opentype.Face erzeugen);
// scheitert das, die feste Rasterschrift.
func faceFor(px int) font.Face {
	ttfOnce.Do(func() {
		ttf, _ = opentype.Parse(gobold.TTF)
	})
	if ttf != nil {
		if of, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull}); err == nil {
			return of
		}
	}
	return basicfont.Face7x13
}

func drawText(dst *image.RGBA, x, baseline int, s string, f font.Face, c color.Color) {
	d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x, baseline)}
	d.DrawString(s)
}

// DrawMarks zeichnet beschriftete Feldrahmen auf eine Kopie. Beschriftung über dem Rahmen
// (wenn dort kein Platz ist, darunter), auf farbigem Grund, Schriftgröße passend zur Bildgröße.
func DrawMarks(img image.Image, marks []Mark) *image.RGBA {
	out := toRGBA(img)
	W, H := out.Bounds().Dx(), out.Bounds().Dy()
	t := max(2, strokeFor(out)*2/3)
	px := max(13, int(math.Round(float64(max(W, H))/55)))
	f := faceFor(px)
	defer f.Close()
	m := f.Metrics()
	asc, lineH := m.Ascent.Ceil(), m.Ascent.Ceil()+m.Descent.Ceil()
	pad := max(2, px/5)
	for _, mk := range marks {
		c := mk.Color
		if c == nil {
			c = ConfidenceColor(mk.Confidence)
		}
		q := BoxToQuad(mk.Box, W, H)
		// Rahmen knapp außerhalb des Feldes, damit der Text frei bleibt
		x0, y0, x1, y1 := int(q[0].X)-t, int(q[0].Y)-t, int(q[2].X)+t, int(q[2].Y)+t
		fillRect(out, image.Rect(x0, y0, x1, y0+t), c)
		fillRect(out, image.Rect(x0, y1-t, x1, y1), c)
		fillRect(out, image.Rect(x0, y0, x0+t, y1), c)
		fillRect(out, image.Rect(x1-t, y0, x1, y1), c)
		if mk.Label == "" {
			continue
		}
		tw := font.MeasureString(f, mk.Label).Ceil()
		lw, lh := tw+2*pad, lineH+pad
		lx := min(max(0, x0), max(0, W-lw))
		ly := y0 - lh
		if ly < 0 {
			ly = min(y1, H-lh)
		}
		fillRect(out, image.Rect(lx, ly, lx+lw, ly+lh), c)
		r, g, b, _ := c.RGBA()
		var tc color.Color = color.White
		if (299*r+587*g+114*b)/1000 > 0xA000 {
			tc = color.Black
		}
		drawText(out, lx+pad, ly+pad/2+asc, mk.Label, f, tc)
	}
	return out
}
