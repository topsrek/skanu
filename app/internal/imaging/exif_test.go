package imaging

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"testing"
)

func TestReadEXIF(t *testing.T) {
	orient := 6
	tiff := encodeTIFF(true, []field{
		{tag: 0x010F, kind: "ascii", text: "Apple"},
		{tag: 0x0110, kind: "ascii", text: "iPhone 16 Pro"},
		{tag: 0x0131, kind: "ascii", text: "iOS 18.2"},
		{tag: 0x0112, kind: "short", n: orient},
		{tag: 0x8769, kind: "ifd", kids: []field{
			{tag: 0x9003, kind: "ascii", text: "2024:12:18 14:05:00"},
		}},
	})
	jpg := jpegWithEXIF(t, 8, 3, tiff)
	ex := ReadEXIF(jpg)
	if ex.Device() != "Apple iPhone 16 Pro" || ex.Software != "iOS 18.2" || ex.CapturedISO() != "2024-12-18T14:05:00" || ex.Orientation != 6 {
		t.Fatalf("%+v gerät %q aufgenommen %q", ex, ex.Device(), ex.CapturedISO())
	}
	w, h := Dimensions(jpg)
	if w != 3 || h != 8 {
		t.Fatalf("Abmessungen nach Drehung %d×%d", w, h)
	}
	prefixed := EXIF{Make: "Apple", Model: "Apple iPhone 16 Pro"}.Device()
	if prefixed != "Apple iPhone 16 Pro" {
		t.Fatalf("Gerät doppelt: %q", prefixed)
	}
	if got := ReadEXIF([]byte("kein jpeg")); got != (EXIF{}) {
		t.Fatalf("ohne JPEG: %+v", got)
	}
	be := encodeTIFF(false, []field{{tag: 0x010F, kind: "ascii", text: "Canon"}})
	if dev := ReadEXIF(jpegWithEXIF(t, 2, 2, be)).Device(); dev != "Canon" {
		t.Fatalf("Big-Endian: %q", dev)
	}
}

type field struct {
	tag  uint16
	kind string
	text string
	n    int
	kids []field
}

func encodeTIFF(le bool, tags []field) []byte {
	var bo binary.ByteOrder = binary.BigEndian
	mark := []byte("MM")
	if le {
		bo = binary.LittleEndian
		mark = []byte("II")
	}
	body := encodeIFD(bo, tags, 8)
	out := make([]byte, 8+len(body))
	copy(out, mark)
	bo.PutUint16(out[2:], 42)
	bo.PutUint32(out[4:], 8)
	copy(out[8:], body)
	return out
}

func encodeIFD(bo binary.ByteOrder, tags []field, at int) []byte {
	n := len(tags)
	dir := 2 + 12*n + 4
	var blobs []byte
	entries := make([]byte, 12*n)
	blobAt := at + dir
	for i, tg := range tags {
		ent := entries[i*12 : (i+1)*12]
		bo.PutUint16(ent[0:], tg.tag)
		switch tg.kind {
		case "short":
			bo.PutUint16(ent[2:], 3)
			bo.PutUint32(ent[4:], 1)
			bo.PutUint16(ent[8:], uint16(tg.n))
		case "ifd":
			start := blobAt + len(blobs)
			sub := encodeIFD(bo, tg.kids, start)
			bo.PutUint16(ent[2:], 4)
			bo.PutUint32(ent[4:], 1)
			bo.PutUint32(ent[8:], uint32(start))
			blobs = append(blobs, sub...)
		default:
			b := append([]byte(tg.text), 0)
			bo.PutUint16(ent[2:], 2)
			bo.PutUint32(ent[4:], uint32(len(b)))
			if len(b) <= 4 {
				copy(ent[8:], b)
			} else {
				bo.PutUint32(ent[8:], uint32(blobAt+len(blobs)))
				blobs = append(blobs, b...)
			}
		}
	}
	out := make([]byte, dir+len(blobs))
	bo.PutUint16(out[0:], uint16(n))
	copy(out[2:], entries)
	copy(out[dir:], blobs)
	return out
}

func jpegWithEXIF(t *testing.T, w, h int, tiff []byte) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 40}); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := make([]byte, 4+len(payload))
	seg[0], seg[1] = 0xFF, 0xE1
	n := len(seg) - 2
	seg[2], seg[3] = byte(n>>8), byte(n)
	copy(seg[4:], payload)
	out := append([]byte{}, raw[:2]...)
	out = append(out, seg...)
	out = append(out, raw[2:]...)
	return out
}
