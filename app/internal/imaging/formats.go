package imaging

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/gen2brain/heic"
	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
)

// PDFDPI ist die Zielauflösung, mit der PDF-Seiten gerendert werden (bei übergroßen
// Seiten wird die DPI auf maxPDFPixels / maxPDFSide gedeckelt).
const (
	PDFDPI       = 200
	maxPDFPixels = 16_000_000 // ~4000×4000 px, reicht für A3 bei 200 DPI
	maxPDFSide   = 6000
)

var (
	pdfOnce sync.Once
	pdfPool pdfium.Pool
	pdfErr  error
)

// WarmPDF legt den pdfium-Pool an (WebAssembly übersetzen dauert einige Sekunden). Decode und PDFText
// rufen das bei Bedarf selbst auf; wer die Wartezeit beim ersten PDF vermeiden will, ruft es beim Start.
func WarmPDF() error {
	pdfOnce.Do(func() {
		pdfPool, pdfErr = webassembly.Init(webassembly.Config{
			Context: context.Background(), MinIdle: 1, MaxIdle: 1, MaxTotal: 2,
		})
	})
	if pdfErr != nil {
		return fmt.Errorf("PDF-Modul kann nicht gestartet werden: %w", pdfErr)
	}
	return nil
}

// withPDF öffnet das Dokument auf einer Instanz aus dem Pool und liefert die Seitenzahl mit.
func withPDF(data []byte, fn func(inst pdfium.Pdfium, doc *requests.PageByIndex, pages int) error) error {
	if err := WarmPDF(); err != nil {
		return err
	}
	inst, err := pdfPool.GetInstance(30 * time.Second)
	if err != nil {
		return fmt.Errorf("PDF-Modul ist ausgelastet: %w", err)
	}
	defer inst.Close()
	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "password") {
			return errors.New("PDF ist mit einem Kennwort geschützt")
		}
		return fmt.Errorf("PDF kann nicht geöffnet werden: %w", err)
	}
	defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	pc, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return fmt.Errorf("PDF kann nicht gelesen werden: %w", err)
	}
	if pc.PageCount < 1 {
		return errors.New("PDF enthält keine Seite")
	}
	return fn(inst, &requests.PageByIndex{Document: doc.Document}, pc.PageCount)
}

// pdfRenderDPI begrenzt die Ziel-DPI so, dass weder maxPDFSide noch maxPDFPixels überschritten werden.
func pdfRenderDPI(widthPt, heightPt float64) (int, error) {
	if !isFinite(widthPt) || !isFinite(heightPt) || widthPt <= 0 || heightPt <= 0 {
		return 0, errors.New("PDF-Seite hat ungültige Abmessungen")
	}
	pxW := widthPt * float64(PDFDPI) / 72.0
	pxH := heightPt * float64(PDFDPI) / 72.0
	scale := 1.0
	if pxW > maxPDFSide {
		scale = math.Min(scale, float64(maxPDFSide)/pxW)
	}
	if pxH > maxPDFSide {
		scale = math.Min(scale, float64(maxPDFSide)/pxH)
	}
	if pxW*pxH > maxPDFPixels {
		scale = math.Min(scale, math.Sqrt(float64(maxPDFPixels)/(pxW*pxH)))
	}
	dpi := int(math.Floor(float64(PDFDPI) * scale))
	if dpi < 10 {
		return 0, fmt.Errorf("PDF-Seite ist zu groß (%.0f×%.0f pt)", widthPt, heightPt)
	}
	return dpi, nil
}

// DecodePDFPage rendert die Seite page (ab 0) mit bis zu 200 DPI (gedeckelt nach Seitengröße).
func DecodePDFPage(data []byte, page int) (image.Image, error) {
	var out image.Image
	err := withPDF(data, func(inst pdfium.Pdfium, p *requests.PageByIndex, pages int) error {
		if page < 0 || page >= pages {
			return fmt.Errorf("PDF hat keine Seite %d (Seiten: %d)", page+1, pages)
		}
		sz, err := inst.FPDF_GetPageSizeByIndex(&requests.FPDF_GetPageSizeByIndex{Document: p.Document, Index: page})
		if err != nil {
			return fmt.Errorf("PDF-Seitengröße kann nicht gelesen werden: %w", err)
		}
		dpi, err := pdfRenderDPI(sz.Width, sz.Height)
		if err != nil {
			return err
		}
		p.Index = page
		r, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{DPI: dpi, Page: requests.Page{ByIndex: p}})
		if err != nil {
			return fmt.Errorf("PDF-Seite kann nicht gerendert werden: %w", err)
		}
		defer r.Cleanup()
		out = toRGBA(r.Result.Image) // Kopie: der Speicher des Renderers wird freigegeben
		return nil
	})
	return out, err
}

func decodePDF(data []byte) (image.Image, error) { return DecodePDFPage(data, 0) }

// PDFPages liefert die Seitenzahl.
func PDFPages(data []byte) (int, error) {
	n := 0
	err := withPDF(data, func(_ pdfium.Pdfium, _ *requests.PageByIndex, pages int) error { n = pages; return nil })
	return n, err
}

// PDFText liefert die Textebene der ersten bis dritten Seite (Seiten durch Leerzeile getrennt), "" wenn keine.
func PDFText(data []byte) (string, error) {
	var parts []string
	err := withPDF(data, func(inst pdfium.Pdfium, p *requests.PageByIndex, pages int) error {
		for i := 0; i < min(pages, 3); i++ {
			pg := *p
			pg.Index = i
			t, err := inst.GetPageText(&requests.GetPageText{Page: requests.Page{ByIndex: &pg}})
			if err != nil {
				return fmt.Errorf("Text der PDF-Seite %d kann nicht gelesen werden: %w", i+1, err)
			}
			if s := strings.TrimSpace(strings.ReplaceAll(t.Text, "\r\n", "\n")); s != "" {
				parts = append(parts, s)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return strings.Join(parts, "\n\n"), nil
}

func decodeHEIC(data []byte) (img image.Image, err error) {
	defer func() {
		if r := recover(); r != nil {
			img, err = nil, errors.New("HEIC-Bild kann nicht gelesen werden, bitte als JPEG hochladen")
		}
	}()
	cfg, err := heic.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("HEIC-Bild kann nicht gelesen werden, bitte als JPEG hochladen: %w", err)
	}
	if err := checkDimensions(cfg.Width, cfg.Height); err != nil {
		return nil, err
	}
	img, err = heic.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("HEIC-Bild kann nicht gelesen werden, bitte als JPEG hochladen: %w", err)
	}
	return img, nil
}
