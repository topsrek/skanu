package export

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func tinyJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 3))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	img.Set(0, 0, color.RGBA{G: 180, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImagesToPDF(t *testing.T) {
	pdf, err := ImagesToPDF([]PDFPage{
		{JPEG: tinyJPEG(t), Width: 2, Height: 3},
		{JPEG: tinyPNG(t)},
	}, "Belegmappe")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) {
		t.Fatalf("Header: %q", pdf[:12])
	}
	if !bytes.Contains(pdf, []byte("%%EOF")) {
		t.Fatal("EOF-Marke fehlt")
	}
	if !bytes.Contains(pdf, []byte("/Count 2")) {
		t.Fatal("Seitenzahl fehlt")
	}
	if bytes.Count(pdf, []byte("/Type /Page ")) != 2 {
		t.Fatalf("Seitenobjekte: %d", bytes.Count(pdf, []byte("/Type /Page ")))
	}
	if !bytes.Contains(pdf, []byte("/DCTDecode")) {
		t.Fatal("DCTDecode fehlt")
	}
	off := bytes.LastIndex(pdf, []byte("startxref\n"))
	if off < 0 {
		t.Fatal("startxref fehlt")
	}
}
