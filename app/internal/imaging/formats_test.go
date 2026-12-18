package imaging

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildPDF setzt ein PDF aus Objekten zusammen (Querverweistabelle wird berechnet).
func buildPDF(objs []string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

func stream(dict, data string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data)
}

// textPDF: A4-Rechnung mit Textebene (Helvetica, WinAnsi; ü = \xFC).
func textPDF() []byte {
	lines := []struct {
		size, x, y int
		s          string
	}{
		{14, 60, 780, "Tischlerei Holzmann GmbH"},
		{26, 60, 640, "RECHNUNG"},
		{11, 60, 610, "Rechnungsnummer: 2026-0417"}, {11, 400, 610, "Datum: 11.12.2026"},
		{11, 60, 540, "1  Esstisch Eiche"}, {11, 470, 540, "1.240,00"},
		{11, 60, 520, "2  Lieferung und Montage"}, {11, 482, 520, "120,00"},
		{13, 60, 470, "Gesamtbetrag"}, {13, 440, 470, "1.737,60 EUR"},
		{10, 60, 400, "Vielen Dank f\xFCr Ihren Auftrag!"},
	}
	var c strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&c, "BT /F1 %d Tf %d %d Td (%s) Tj ET\n", l.size, l.x, l.y, l.s)
	}
	c.WriteString("60 560 475 1 re f\n")
	return buildPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		stream("", c.String()),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>",
	})
}

// scanPDF: eine Seite, die nur aus einem JPEG besteht (keine Textebene).
func scanPDF(jpg []byte, w, h int) []byte {
	content := "576 0 0 432 0 0 cm /Im1 Do"
	return buildPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 576 432] /Contents 4 0 R /Resources << /XObject << /Im1 5 0 R >> >> >>",
		stream("", content),
		stream(fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode", w, h), string(jpg)),
	})
}

func TestPDF(t *testing.T) {
	ensureTestdata(t)
	tp := textPDF()
	if err := os.WriteFile(filepath.Join(testdata, "rechnung_text.pdf"), tp, 0o644); err != nil {
		t.Fatal(err)
	}
	jpg, _ := os.ReadFile(filepath.Join(testdata, "rechnung_schief.jpg"))
	sp := scanPDF(jpg, 1600, 1200)
	if err := os.WriteFile(filepath.Join(testdata, "rechnung_scan.pdf"), sp, 0o644); err != nil {
		t.Fatal(err)
	}

	img, err := Decode(tp, "")
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() < 1640 || b.Dx() > 1660 || b.Dy() < 2330 || b.Dy() > 2345 {
		t.Errorf("A4 mit 200 DPI erwartet, ist %v", b)
	}
	writeJPEG(t, filepath.Join(testdata, "out", "rechnung_text_pdf_seite1.jpg"), Resize(img, 1200))
	text, err := PDFText(tp)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Textebene:\n%s", text)
	for _, want := range []string{"RECHNUNG", "1.737,60 EUR", "11.12.2026", "für Ihren Auftrag"} {
		if !strings.Contains(text, want) {
			t.Errorf("Textebene ohne %q", want)
		}
	}

	text, err = PDFText(sp)
	if err != nil || text != "" {
		t.Errorf("Scan-PDF: Text %q, Fehler %v", text, err)
	}
	img, err = Decode(sp, "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if q, ok, conf := FindDocument(img, nil); !ok {
		t.Errorf("Blatt im Scan-PDF nicht gefunden (conf %.2f, %v, Bild %v)", conf, q, img.Bounds())
	}
	if n, err := PDFPages(tp); n != 1 || err != nil {
		t.Errorf("Seiten: %d %v", n, err)
	}
	if _, err := Decode([]byte("%PDF-1.4 kaputt"), ""); err == nil {
		t.Error("kaputtes PDF ohne Fehler")
	} else {
		t.Logf("kaputtes PDF: %v", err)
	}
}

func TestHEIC(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(testdata, "beispiel.heic"))
	if err != nil {
		t.Skip("kein HEIC-Testbild")
	}
	img, err := Decode(data, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("HEIC: %v", img.Bounds())
	writeJPEG(t, filepath.Join(testdata, "out", "beispiel_heic.jpg"), Resize(img, 800))
	if _, err := Decode(append([]byte("\x00\x00\x00\x18ftypheic"), make([]byte, 64)...), ""); err == nil {
		t.Error("kaputtes HEIC ohne Fehler")
	}
}
