package imaging

import (
	"bytes"
	"encoding/binary"
	"image"
	"strings"
)

// EXIF sind die Herkunftsangaben aus einem JPEG, soweit der reine Go-Parser sie liest.
type EXIF struct {
	Make             string
	Model            string
	Software         string
	DateTimeOriginal string
	Orientation      int
}

// Device setzt Hersteller und Modell zusammen, zum Beispiel „Apple iPhone 16 Pro“.
func (e EXIF) Device() string {
	make := strings.TrimSpace(e.Make)
	model := strings.TrimSpace(e.Model)
	switch {
	case make == "":
		return model
	case model == "":
		return make
	case strings.HasPrefix(strings.ToLower(model), strings.ToLower(make)):
		return model
	default:
		return make + " " + model
	}
}

// CapturedISO macht aus „2024:12:18 14:05:00“ die Form 2024-12-18T14:05:00.
func (e EXIF) CapturedISO() string {
	s := strings.TrimSpace(e.DateTimeOriginal)
	if len(s) >= 10 && s[4] == ':' && s[7] == ':' {
		s = s[:4] + "-" + s[5:7] + "-" + s[8:]
	}
	if len(s) >= 11 && s[10] == ' ' {
		s = s[:10] + "T" + s[11:]
	}
	return s
}

// ReadEXIF liest Make, Model, Software, DateTimeOriginal und Orientation aus den
// APP1-EXIF-Daten eines JPEG. Andere Formate und fehlende Angaben bleiben leer.
func ReadEXIF(data []byte) EXIF {
	tiff := exifTIFF(data)
	if len(tiff) < 8 {
		return EXIF{}
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return EXIF{}
	}
	if bo.Uint16(tiff[2:4]) != 42 {
		return EXIF{}
	}
	var ex EXIF
	walkIFD(bo, tiff, int(bo.Uint32(tiff[4:8])), 0, &ex)
	return ex
}

// Dimensions liefert Breite und Höhe in Pixeln. Steht das Bild laut EXIF auf der Seite,
// sind die Kanten getauscht, passend zur ausgerichteten Ansicht.
func Dimensions(data []byte) (w, h int) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0
	}
	w, h = cfg.Width, cfg.Height
	if o := ReadEXIF(data).Orientation; o >= 5 && o <= 8 {
		w, h = h, w
	}
	return w, h
}

func exifTIFF(data []byte) []byte {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return nil
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			return nil
		}
		marker := data[i]
		i++
		if marker == 0xD8 || marker == 0xD9 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			if marker == 0xD9 || marker == 0xDA {
				return nil
			}
			continue
		}
		if marker == 0xDA || i+2 > len(data) {
			return nil
		}
		seglen := int(data[i])<<8 | int(data[i+1])
		if seglen < 2 || i+seglen > len(data) {
			return nil
		}
		payload := data[i+2 : i+seglen]
		if marker == 0xE1 && bytes.HasPrefix(payload, []byte("Exif\x00\x00")) && len(payload) > 6 {
			return payload[6:]
		}
		i += seglen
	}
	return nil
}

func walkIFD(bo binary.ByteOrder, tiff []byte, off, depth int, ex *EXIF) {
	if depth > 4 || off < 8 || off+2 > len(tiff) {
		return
	}
	n := int(bo.Uint16(tiff[off:]))
	if n < 0 || n > 256 || off+2+n*12+4 > len(tiff) {
		return
	}
	sub := 0
	for i := 0; i < n; i++ {
		ent := off + 2 + i*12
		tag := bo.Uint16(tiff[ent:])
		switch tag {
		case 0x010F:
			if s := asciiAt(bo, tiff, ent); s != "" {
				ex.Make = s
			}
		case 0x0110:
			if s := asciiAt(bo, tiff, ent); s != "" {
				ex.Model = s
			}
		case 0x0131:
			if s := asciiAt(bo, tiff, ent); s != "" {
				ex.Software = s
			}
		case 0x9003:
			if s := asciiAt(bo, tiff, ent); s != "" {
				ex.DateTimeOriginal = s
			}
		case 0x0112:
			if v := shortAt(bo, tiff, ent); v > 0 {
				ex.Orientation = v
			}
		case 0x8769:
			sub = int(longAt(bo, tiff, ent))
		}
	}
	next := int(bo.Uint32(tiff[off+2+n*12:]))
	if next != 0 && next != off {
		walkIFD(bo, tiff, next, depth+1, ex)
	}
	if sub != 0 && sub != off {
		walkIFD(bo, tiff, sub, depth+1, ex)
	}
}

func asciiAt(bo binary.ByteOrder, tiff []byte, ent int) string {
	if ent+12 > len(tiff) || bo.Uint16(tiff[ent+2:]) != 2 {
		return ""
	}
	count := int(bo.Uint32(tiff[ent+4:]))
	if count <= 0 || count > 1<<20 {
		return ""
	}
	start := ent + 8
	if count > 4 {
		start = int(bo.Uint32(tiff[ent+8:]))
	}
	if start < 0 || start >= len(tiff) {
		return ""
	}
	end := start + count
	if end > len(tiff) {
		end = len(tiff)
	}
	b := tiff[start:end]
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

func shortAt(bo binary.ByteOrder, tiff []byte, ent int) int {
	if ent+10 > len(tiff) {
		return 0
	}
	typ := bo.Uint16(tiff[ent+2:])
	count := bo.Uint32(tiff[ent+4:])
	if count != 1 {
		return 0
	}
	switch typ {
	case 3: // SHORT
		return int(bo.Uint16(tiff[ent+8:]))
	case 4: // LONG
		return int(longAt(bo, tiff, ent))
	default:
		return 0
	}
}

func longAt(bo binary.ByteOrder, tiff []byte, ent int) uint32 {
	if ent+12 > len(tiff) {
		return 0
	}
	typ := bo.Uint16(tiff[ent+2:])
	count := bo.Uint32(tiff[ent+4:])
	if count != 1 || (typ != 4 && typ != 3) {
		return 0
	}
	if typ == 3 {
		return uint32(bo.Uint16(tiff[ent+8:]))
	}
	return bo.Uint32(tiff[ent+8:])
}
