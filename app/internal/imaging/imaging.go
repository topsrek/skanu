// Package imaging enthält die Bildverarbeitung von skanu in reinem Go:
// Einlesen, Eckensuche, Entzerren, Bereinigen und Umrandungen (R6).
package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"strings"

	dimg "github.com/disintegration/imaging"
	"golang.org/x/image/webp"
)

type Pt struct{ X, Y float64 }

// Quad: oben-links, oben-rechts, unten-rechts, unten-links, in Pixeln des übergebenen Bildes.
type Quad [4]Pt

// Box: Bruchteile 0..1 des Bildes.
type Box struct{ Top, Bottom, Left, Right float64 }

// Kind erkennt das Format an den ersten Bytes, ersatzweise am MIME-Typ.
// Ergebnis: "jpeg", "png", "webp", "pdf", "heic" oder "".
func Kind(data []byte, mime string) string {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "jpeg"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "webp"
	case bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")):
		return "pdf"
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		switch string(data[8:12]) {
		case "heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1":
			return "heic"
		}
	}
	m := strings.ToLower(mime)
	switch {
	case strings.Contains(m, "jpeg"), strings.Contains(m, "jpg"):
		return "jpeg"
	case strings.Contains(m, "png"):
		return "png"
	case strings.Contains(m, "webp"):
		return "webp"
	case strings.Contains(m, "pdf"):
		return "pdf"
	case strings.Contains(m, "heic"), strings.Contains(m, "heif"):
		return "heic"
	}
	return ""
}

// Grenzen beim Dekodieren, damit komprimierte Riesenbilder keinen Speicher-DoS auslösen.
const (
	MaxPixels = 64_000_000 // 64 Megapixel
	MaxSide   = 16000      // maximale Kantenlänge in Pixeln
)

func checkDimensions(w, h int) error {
	if w <= 0 || h <= 0 {
		return errors.New("Bild hat ungültige Abmessungen")
	}
	if w > MaxSide || h > MaxSide || int64(w)*int64(h) > MaxPixels {
		return fmt.Errorf("Bild ist zu groß (%d×%d Pixel, erlaubt höchstens %d Megapixel)", w, h, MaxPixels/1_000_000)
	}
	return nil
}

func checkImageConfig(data []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	return checkDimensions(cfg.Width, cfg.Height)
}

// Decode liest JPEG (mit EXIF-Drehung), PNG, WebP, HEIC und PDF (Seite 1). mime darf leer sein.
func Decode(data []byte, mime string) (image.Image, error) {
	if len(data) == 0 {
		return nil, errors.New("Datei ist leer")
	}
	kind := Kind(data, mime)
	if kind == "pdf" {
		return decodePDF(data)
	}
	if kind == "heic" {
		return decodeHEIC(data)
	}
	if err := checkImageConfig(data); err != nil {
		if kind == "" && errors.Is(err, image.ErrFormat) {
			return nil, errors.New("Dateiformat wird nicht unterstützt (erlaubt: JPEG, PNG, WebP, HEIC, PDF)")
		}
		return nil, fmt.Errorf("Bild kann nicht gelesen werden: %w", err)
	}
	var img image.Image
	var err error
	switch kind {
	case "jpeg":
		img, err = dimg.Decode(bytes.NewReader(data), dimg.AutoOrientation(true))
	case "png":
		img, err = png.Decode(bytes.NewReader(data))
	case "webp":
		img, err = webp.Decode(bytes.NewReader(data))
	default:
		img, _, err = image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, errors.New("Dateiformat wird nicht unterstützt (erlaubt: JPEG, PNG, WebP, HEIC, PDF)")
		}
	}
	if err != nil {
		return nil, fmt.Errorf("Bild kann nicht gelesen werden: %w", err)
	}
	return img, nil
}

func EncodeJPEG(img image.Image, quality int) ([]byte, error) {
	if quality <= 0 || quality > 100 {
		quality = 85
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("JPEG kann nicht geschrieben werden: %w", err)
	}
	return buf.Bytes(), nil
}

func EncodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("PNG kann nicht geschrieben werden: %w", err)
	}
	return buf.Bytes(), nil
}

// Rotate90 dreht img um genau 90, 180 oder 270 Grad im Uhrzeigersinn.
// Die Pixel werden versetzt, nicht interpoliert, damit keine Unschärfe entsteht.
// 0 und jeder andere Winkel liefern dasselbe Bild zurück.
func Rotate90(img image.Image, degrees int) image.Image {
	switch degrees {
	case 90, 180, 270:
	default:
		return img
	}
	if img == nil {
		return nil
	}
	src := toRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	var dst *image.RGBA
	switch degrees {
	case 90:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetRGBA(h-1-y, x, src.RGBAAt(x, y))
			}
		}
	case 180:
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetRGBA(w-1-x, h-1-y, src.RGBAAt(x, y))
			}
		}
	default: // 270
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetRGBA(y, w-1-x, src.RGBAAt(x, y))
			}
		}
	}
	return dst
}

// Resize verkleinert auf höchstens maxSide an der längsten Seite; vergrößert nie.
func Resize(img image.Image, maxSide int) image.Image {
	b := img.Bounds()
	if maxSide <= 0 || (b.Dx() <= maxSide && b.Dy() <= maxSide) {
		return img
	}
	return dimg.Fit(img, maxSide, maxSide, dimg.Lanczos)
}

// toRGBA liefert eine RGBA-Kopie mit Ursprung (0,0).
func toRGBA(img image.Image) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}

// grayOf liefert die Helligkeit je Pixel (zeilenweise) samt Breite und Höhe.
func grayOf(img image.Image) ([]uint8, int, int) {
	n, ok := img.(*image.NRGBA)
	if !ok || n.Bounds().Min != (image.Point{}) {
		n = dimg.Clone(img)
	}
	w, h := n.Bounds().Dx(), n.Bounds().Dy()
	g := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		row := n.Pix[y*n.Stride:]
		for x := 0; x < w; x++ {
			g[y*w+x] = uint8((299*int(row[4*x]) + 587*int(row[4*x+1]) + 114*int(row[4*x+2]) + 500) / 1000)
		}
	}
	return g, w, h
}

// small400 liefert die Graustufen-Kopie mit längster Seite 400.
func small400(img image.Image) ([]uint8, int, int) {
	b := img.Bounds()
	if b.Dx() > 400 || b.Dy() > 400 {
		img = dimg.Fit(img, 400, 400, dimg.Box)
	}
	return grayOf(img)
}
