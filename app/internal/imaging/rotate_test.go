package imaging

import (
	"image"
	"image/color"
	"testing"
)

func TestRotate90(t *testing.T) {
	img := image.NewRGBA(image.Rect(2, 5, 5, 7)) // 3×2, Ursprung nicht bei (0,0)
	cols := []color.RGBA{
		{10, 0, 0, 255}, {20, 0, 0, 255}, {30, 0, 0, 255},
		{40, 0, 0, 255}, {50, 0, 0, 255}, {60, 0, 0, 255},
	}
	// A B C
	// D E F
	img.SetRGBA(2, 5, cols[0])
	img.SetRGBA(3, 5, cols[1])
	img.SetRGBA(4, 5, cols[2])
	img.SetRGBA(2, 6, cols[3])
	img.SetRGBA(3, 6, cols[4])
	img.SetRGBA(4, 6, cols[5])

	if got := Rotate90(img, 0); got != image.Image(img) {
		t.Fatal("0° muss dasselbe Bild liefern")
	}
	if got := Rotate90(img, 45); got != image.Image(img) {
		t.Fatal("45° muss unverändert bleiben")
	}
	if got := Rotate90(img, 360); got != image.Image(img) {
		t.Fatal("360° muss unverändert bleiben")
	}

	at := func(im image.Image, x, y int) color.RGBA {
		t.Helper()
		c := color.RGBAModel.Convert(im.At(x, y)).(color.RGBA)
		return c
	}
	check := func(im image.Image, pts []struct {
		x, y int
		c    color.RGBA
	}) {
		t.Helper()
		for _, p := range pts {
			if got := at(im, p.x, p.y); got != p.c {
				t.Fatalf("(%d,%d) = %+v, erwartet %+v", p.x, p.y, got, p.c)
			}
		}
	}

	r90 := Rotate90(img, 90)
	if r90.Bounds().Dx() != 2 || r90.Bounds().Dy() != 3 || r90.Bounds().Min != (image.Point{}) {
		t.Fatalf("90°: %v", r90.Bounds())
	}
	// D A
	// E B
	// F C
	check(r90, []struct {
		x, y int
		c    color.RGBA
	}{
		{0, 0, cols[3]}, {1, 0, cols[0]},
		{0, 1, cols[4]}, {1, 1, cols[1]},
		{0, 2, cols[5]}, {1, 2, cols[2]},
	})

	r180 := Rotate90(img, 180)
	if r180.Bounds().Dx() != 3 || r180.Bounds().Dy() != 2 {
		t.Fatalf("180°: %v", r180.Bounds())
	}
	// F E D
	// C B A
	check(r180, []struct {
		x, y int
		c    color.RGBA
	}{
		{0, 0, cols[5]}, {1, 0, cols[4]}, {2, 0, cols[3]},
		{0, 1, cols[2]}, {1, 1, cols[1]}, {2, 1, cols[0]},
	})

	r270 := Rotate90(img, 270)
	if r270.Bounds().Dx() != 2 || r270.Bounds().Dy() != 3 {
		t.Fatalf("270°: %v", r270.Bounds())
	}
	// C F
	// B E
	// A D
	check(r270, []struct {
		x, y int
		c    color.RGBA
	}{
		{0, 0, cols[2]}, {1, 0, cols[5]},
		{0, 1, cols[1]}, {1, 1, cols[4]},
		{0, 2, cols[0]}, {1, 2, cols[3]},
	})

	back := Rotate90(Rotate90(Rotate90(Rotate90(img, 90), 90), 90), 90)
	if back.Bounds().Dx() != 3 || back.Bounds().Dy() != 2 {
		t.Fatalf("4×90°: %v", back.Bounds())
	}
	check(back, []struct {
		x, y int
		c    color.RGBA
	}{
		{0, 0, cols[0]}, {1, 0, cols[1]}, {2, 0, cols[2]},
		{0, 1, cols[3]}, {1, 1, cols[4]}, {2, 1, cols[5]},
	})
}
