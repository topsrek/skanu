package imaging

import (
	"errors"
	"image"
	"math"
	"runtime"
	"sync"
)

// homography löst die Abbildung from[i] → to[i] (8 Unbekannte, Gauß-Jordan mit Pivotsuche).
func homography(from, to [4]Pt) (hh [8]float64, err error) {
	var m [8][9]float64
	for i := 0; i < 4; i++ {
		u, v, x, y := from[i].X, from[i].Y, to[i].X, to[i].Y
		m[2*i] = [9]float64{u, v, 1, 0, 0, 0, -u * x, -v * x, x}
		m[2*i+1] = [9]float64{0, 0, 0, u, v, 1, -u * y, -v * y, y}
	}
	for c := 0; c < 8; c++ {
		p := c
		for r := c + 1; r < 8; r++ {
			if math.Abs(m[r][c]) > math.Abs(m[p][c]) {
				p = r
			}
		}
		m[c], m[p] = m[p], m[c]
		if math.Abs(m[c][c]) < 1e-9 {
			return hh, errors.New("Viereck ist entartet")
		}
		for r := 0; r < 8; r++ {
			if r == c {
				continue
			}
			f := m[r][c] / m[c][c]
			for k := c; k < 9; k++ {
				m[r][k] -= f * m[c][k]
			}
		}
	}
	for i := range hh {
		hh[i] = m[i][8] / m[i][i]
		if !isFinite(hh[i]) {
			return hh, errors.New("Viereck ist entartet")
		}
	}
	return hh, nil
}

func applyH(hh *[8]float64, u, v float64) (float64, float64) {
	z := hh[6]*u + hh[7]*v + 1
	if !isFinite(z) || math.Abs(z) < 1e-9 {
		return 0, 0
	}
	x := (hh[0]*u + hh[1]*v + hh[2]) / z
	y := (hh[3]*u + hh[4]*v + hh[5]) / z
	if !isFinite(x) || !isFinite(y) {
		return 0, 0
	}
	return x, y
}

// Warp entzerrt per Homographie (R6 Abschnitt 4). Bei entartetem Viereck Fehler.
func Warp(src image.Image, quad Quad) (*image.RGBA, error) {
	if !isConvex(quad) {
		return nil, errors.New("Viereck ist entartet")
	}
	d := func(a, b Pt) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }
	w := int(math.Round(math.Max(d(quad[0], quad[1]), d(quad[3], quad[2]))))
	h := int(math.Round(math.Max(d(quad[0], quad[3]), d(quad[1], quad[2]))))
	if w < 2 || h < 2 {
		return nil, errors.New("Viereck ist entartet")
	}
	if w > 12000 || h > 12000 {
		return nil, errors.New("Viereck ist zu groß")
	}
	dst := [4]Pt{{0, 0}, {float64(w), 0}, {float64(w), float64(h)}, {0, float64(h)}}
	hh, err := homography(dst, [4]Pt(quad))
	if err != nil {
		return nil, err
	}
	rgba := toRGBA(src)
	sw, sh := rgba.Bounds().Dx(), rgba.Bounds().Dy()
	if sw < 2 || sh < 2 {
		return nil, errors.New("Bild ist zu klein")
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	maxX, maxY := float64(sw)-1.001, float64(sh)-1.001
	st := rgba.Stride
	workers := runtime.NumCPU()
	var wg sync.WaitGroup
	for k := 0; k < workers; k++ {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			for v := k; v < h; v += workers {
				for u := 0; u < w; u++ {
					x, y := applyH(&hh, float64(u)+0.5, float64(v)+0.5)
					x = math.Max(0, math.Min(maxX, x-0.5))
					y = math.Max(0, math.Min(maxY, y-0.5))
					x0, y0 := int(x), int(y)
					ax, ay := x-float64(x0), y-float64(y0)
					o, s := out.PixOffset(u, v), y0*st+x0*4
					for c := 0; c < 3; c++ {
						top := float64(rgba.Pix[s+c])*(1-ax) + float64(rgba.Pix[s+4+c])*ax
						bot := float64(rgba.Pix[s+st+c])*(1-ax) + float64(rgba.Pix[s+st+4+c])*ax
						out.Pix[o+c] = uint8(top*(1-ay) + bot*ay + 0.5)
					}
					out.Pix[o+3] = 255
				}
			}
		}(k)
	}
	wg.Wait()
	return out, nil
}

// UnitToQuad returns the projective map from the unit square of the straightened
// sheet (u, v in 0..1) to the quad on the original image, the inverse of Warp.
func UnitToQuad(quad Quad) (func(u, v float64) (float64, float64), error) {
	hh, err := homography([4]Pt{{0, 0}, {1, 0}, {1, 1}, {0, 1}}, [4]Pt(quad))
	if err != nil {
		return nil, err
	}
	return func(u, v float64) (float64, float64) { return applyH(&hh, u, v) }, nil
}
