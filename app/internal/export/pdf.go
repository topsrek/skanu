package export

import (
	"bytes"
	"fmt"
	"strings"

	"skanu/app/internal/imaging"
)

// PDFPage is one page of a document image. JPEG may also be PNG or another
// image the imaging package can read; those bytes are turned into JPEG.
type PDFPage struct {
	JPEG   []byte
	Width  int
	Height int
}

// ImagesToPDF builds a PDF 1.4 with one page per image and a DCTDecode XObject.
func ImagesToPDF(pages []PDFPage, title string) ([]byte, error) {
	if len(pages) == 0 {
		return nil, fmt.Errorf("keine Seiten")
	}
	readyPages := make([]readyPage, 0, len(pages))
	for _, p := range pages {
		jpg, w, h, cs, err := ensureJPEG(p)
		if err != nil {
			return nil, err
		}
		pw, ph := pageBox(w, h)
		readyPages = append(readyPages, readyPage{jpg: jpg, w: w, h: h, colorSpace: cs, pw: pw, ph: ph})
	}
	return buildImagePDF(readyPages, title), nil
}

// notePDF is a one-page text PDF used when a folder has no images.
func notePDF(title, message string) []byte {
	lines := wrapPDFLines(message, 80)
	var stream strings.Builder
	stream.WriteString("BT\n/F1 14 Tf\n50 780 Td\n")
	for i, line := range lines {
		if i > 0 {
			stream.WriteString("0 -22 Td\n")
		}
		stream.WriteString(pdfLiteral(line) + " Tj\n")
	}
	stream.WriteString("ET\n")
	body := stream.String()
	objs := [][]byte{
		[]byte("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n"),
		[]byte("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n"),
		[]byte("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595.28 841.89] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n"),
		[]byte(fmt.Sprintf("4 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(body), body)),
		[]byte("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n"),
		[]byte(fmt.Sprintf("6 0 obj\n<< /Title %s /Producer (skanu) >>\nendobj\n", pdfHexUTF16(title))),
	}
	return assemblePDF(objs, 1, 6)
}

type readyPage struct {
	jpg        []byte
	w, h       int
	colorSpace string
	pw, ph     float64
}

func buildImagePDF(pages []readyPage, title string) []byte {
	n := len(pages)
	objs := make([][]byte, 0, 3+n*3)
	objs = append(objs, []byte("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n"))
	kids := make([]string, n)
	for i := 0; i < n; i++ {
		kids[i] = fmt.Sprintf("%d 0 R", 4+i*3)
	}
	objs = append(objs, []byte(fmt.Sprintf("2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", strings.Join(kids, " "), n)))
	if strings.TrimSpace(title) == "" {
		title = "skanu"
	}
	objs = append(objs, []byte(fmt.Sprintf("3 0 obj\n<< /Title %s /Producer (skanu) >>\nendobj\n", pdfHexUTF16(title))))
	for i, p := range pages {
		pageN := 4 + i*3
		contentN := pageN + 1
		imageN := pageN + 2
		content := fmt.Sprintf("q\n%.2f 0 0 %.2f 0 0 cm\n/Im0 Do\nQ\n", p.pw, p.ph)
		objs = append(objs,
			[]byte(fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Contents %d 0 R /Resources << /XObject << /Im0 %d 0 R >> >> >>\nendobj\n", pageN, p.pw, p.ph, contentN, imageN)),
			[]byte(fmt.Sprintf("%d 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", contentN, len(content), content)),
			imageObject(imageN, p),
		)
	}
	return assemblePDF(objs, 1, 3)
}

func imageObject(n int, p readyPage) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%d 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n", n, p.w, p.h, p.colorSpace, len(p.jpg))
	b.Write(p.jpg)
	b.WriteString("\nendstream\nendobj\n")
	return b.Bytes()
}

func assemblePDF(objs [][]byte, root, info int) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	buf.Write([]byte{'%', 0xE2, 0xE3, 0xCF, 0xD3, '\n'})
	offsets := make([]int, len(objs)+1)
	for i, o := range objs {
		offsets[i+1] = buf.Len()
		buf.Write(o)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objs)+1)
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, root, info, xref)
	return buf.Bytes()
}

func pageBox(pxW, pxH int) (float64, float64) {
	const short, long = 595.28, 841.89
	if pxW <= 0 || pxH <= 0 {
		return short, long
	}
	aspect := float64(pxW) / float64(pxH)
	var w, h float64
	if aspect >= 1 {
		w = long
		h = long / aspect
		if h > short {
			h = short
			w = short * aspect
		}
	} else {
		h = long
		w = long * aspect
		if w > short {
			w = short
			h = short / aspect
		}
	}
	if w < 72 {
		w = 72
	}
	if h < 72 {
		h = 72
	}
	return w, h
}

func ensureJPEG(p PDFPage) (jpg []byte, w, h int, colorSpace string, err error) {
	if isJPEG(p.JPEG) {
		jw, jh, comp, ok := jpegInfo(p.JPEG)
		if ok && (comp == 1 || comp == 3) {
			if p.Width > 0 {
				jw = p.Width
			}
			if p.Height > 0 {
				jh = p.Height
			}
			cs := "DeviceRGB"
			if comp == 1 {
				cs = "DeviceGray"
			}
			return p.JPEG, jw, jh, cs, nil
		}
	}
	img, err := imaging.Decode(p.JPEG, "")
	if err != nil {
		return nil, 0, 0, "", err
	}
	jpg, err = imaging.EncodeJPEG(img, 85)
	if err != nil {
		return nil, 0, 0, "", err
	}
	b := img.Bounds()
	return jpg, b.Dx(), b.Dy(), "DeviceRGB", nil
}

func isJPEG(data []byte) bool {
	return len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8
}

func jpegInfo(data []byte) (w, h, comp int, ok bool) {
	if !isJPEG(data) {
		return 0, 0, 0, false
	}
	i := 2
	for i+3 < len(data) {
		if data[i] != 0xFF {
			return 0, 0, 0, false
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			return 0, 0, 0, false
		}
		marker := data[i]
		i++
		if marker == 0xD9 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if i+1 >= len(data) {
			return 0, 0, 0, false
		}
		seglen := int(data[i])<<8 | int(data[i+1])
		if seglen < 2 || i+seglen > len(data) {
			return 0, 0, 0, false
		}
		if marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC {
			if seglen >= 7 {
				h = int(data[i+3])<<8 | int(data[i+4])
				w = int(data[i+5])<<8 | int(data[i+6])
				comp = int(data[i+7])
				return w, h, comp, w > 0 && h > 0 && comp > 0
			}
		}
		if marker == 0xDA {
			return 0, 0, 0, false
		}
		i += seglen
	}
	return 0, 0, 0, false
}

func pdfHexUTF16(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, r := range s {
		if r > 0xFFFF {
			r -= 0x10000
			fmt.Fprintf(&b, "%04X%04X", 0xD800+(r>>10), 0xDC00+(r&0x3FF))
			continue
		}
		fmt.Fprintf(&b, "%04X", r)
	}
	b.WriteByte('>')
	return b.String()
}

func pdfLiteral(s string) string {
	var b strings.Builder
	b.WriteByte('(')
	for _, r := range s {
		switch r {
		case '\\', '(', ')':
			b.WriteByte('\\')
			b.WriteRune(r)
		case 'ä':
			b.WriteString(`\344`)
		case 'ö':
			b.WriteString(`\366`)
		case 'ü':
			b.WriteString(`\374`)
		case 'Ä':
			b.WriteString(`\304`)
		case 'Ö':
			b.WriteString(`\326`)
		case 'Ü':
			b.WriteString(`\334`)
		case 'ß':
			b.WriteString(`\337`)
		default:
			if r >= 32 && r < 127 {
				b.WriteRune(r)
			} else {
				b.WriteByte('?')
			}
		}
	}
	b.WriteByte(')')
	return b.String()
}

func wrapPDFLines(s string, width int) []string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return []string{""}
	}
	var lines []string
	for len([]rune(s)) > width {
		cut := width
		r := []rune(s)
		if i := strings.LastIndex(string(r[:cut]), " "); i > 20 {
			cut = i
		}
		lines = append(lines, strings.TrimSpace(string(r[:cut])))
		s = strings.TrimSpace(string(r[cut:]))
	}
	if s != "" {
		lines = append(lines, s)
	}
	return lines
}
