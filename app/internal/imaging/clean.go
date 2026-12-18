package imaging

import (
	"image"
	"math"

	dimg "github.com/disintegration/imaging"
)

type CleanOptions struct {
	Grayscale  bool
	Contrast   float64 // 1.0 = nur Histogramm-Spreizung (1./99. Perzentil); größer = stärker; 0 = unverändert
	Sharpen    bool
	BlackWhite bool // Otsu, hart
	Shadows    bool // Schattenausgleich (Hintergrund weich schätzen, dividieren)
}

// ContrastGray wendet nur Graustufen, Kontrastspreizung und optionales Schwarzweiß an.
func ContrastGray(img image.Image, grayscale bool, contrast float64, blackWhite bool) image.Image {
	return Clean(img, CleanOptions{Grayscale: grayscale, Contrast: contrast, BlackWhite: blackWhite})
}

// SharpenShadows schärft und gleicht optional Schatten aus, ohne Kontrast oder Graustufen.
func SharpenShadows(img image.Image, sharpen, shadows bool) image.Image {
	return Clean(img, CleanOptions{Sharpen: sharpen, Shadows: shadows})
}

// Clean bereinigt eine Kopie: Schatten → Graustufen → Kontrast → Schärfen → Schwarzweiß.
func Clean(img image.Image, o CleanOptions) image.Image {
	n := dimg.Clone(img)
	if o.Shadows {
		shadows(n)
	}
	if o.Grayscale || o.BlackWhite {
		n = dimg.Grayscale(n)
	}
	if o.Contrast > 0 {
		stretch(n, o.Contrast)
	}
	if o.Sharpen {
		n = dimg.Sharpen(n, 0.8)
	}
	if o.BlackWhite {
		var hist [256]int
		for i := 0; i < len(n.Pix); i += 4 {
			hist[n.Pix[i]]++
		}
		t := otsu(hist[:])
		for i := 0; i < len(n.Pix); i += 4 {
			v := uint8(0)
			if n.Pix[i] > t {
				v = 255
			}
			n.Pix[i], n.Pix[i+1], n.Pix[i+2] = v, v, v
		}
	}
	return n
}

// stretch legt das 1. und 99. Perzentil der Helligkeit auf 0 und 255; contrast > 1 verstärkt um die Mitte.
func stretch(n *image.NRGBA, contrast float64) {
	var hist [256]int
	total := 0
	for i := 0; i < len(n.Pix); i += 4 {
		hist[(299*int(n.Pix[i])+587*int(n.Pix[i+1])+114*int(n.Pix[i+2]))/1000]++
		total++
	}
	lo, hi := 0, 255
	for acc := 0; lo < 255; lo++ {
		if acc += hist[lo]; acc*100 > total {
			break
		}
	}
	for acc := 0; hi > 0; hi-- {
		if acc += hist[hi]; acc*100 > total {
			break
		}
	}
	if hi-lo < 8 {
		return
	}
	var lut [256]uint8
	for i := range lut {
		v := float64(i-lo) / float64(hi-lo)
		v = 0.5 + (v-0.5)*contrast
		lut[i] = uint8(math.Max(0, math.Min(1, v))*255 + 0.5)
	}
	for i := 0; i < len(n.Pix); i += 4 {
		n.Pix[i], n.Pix[i+1], n.Pix[i+2] = lut[n.Pix[i]], lut[n.Pix[i+1]], lut[n.Pix[i+2]]
	}
}

// shadows schätzt den Papierhintergrund auf einer kleinen Kopie (Text wegdilatieren, weichzeichnen) und dividiert.
func shadows(n *image.NRGBA) {
	W, H := n.Bounds().Dx(), n.Bounds().Dy()
	g, w, h := small400(n)
	if w < 4 || h < 4 {
		return
	}
	const r = 3
	tmp := make([]uint8, len(g))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m := uint8(0)
			for k := max(0, x-r); k <= min(w-1, x+r); k++ {
				m = max(m, g[y*w+k])
			}
			tmp[y*w+x] = m
		}
	}
	bg := make([]uint8, len(g))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m := uint8(0)
			for k := max(0, y-r); k <= min(h-1, y+r); k++ {
				m = max(m, tmp[k*w+x])
			}
			bg[y*w+x] = m
		}
	}
	bg = blurGray(bg, w, h, 6)
	fx, fy := float64(w)/float64(W), float64(h)/float64(H)
	for y := 0; y < H; y++ {
		sy := math.Max(0, math.Min(float64(h)-1.001, (float64(y)+0.5)*fy-0.5))
		y0 := int(sy)
		ay := sy - float64(y0)
		for x := 0; x < W; x++ {
			sx := math.Max(0, math.Min(float64(w)-1.001, (float64(x)+0.5)*fx-0.5))
			x0 := int(sx)
			ax := sx - float64(x0)
			i := y0*w + x0
			b := (float64(bg[i])*(1-ax)+float64(bg[i+1])*ax)*(1-ay) + (float64(bg[i+w])*(1-ax)+float64(bg[i+w+1])*ax)*ay
			if b < 16 {
				b = 16
			}
			o := y*n.Stride + x*4
			for c := 0; c < 3; c++ {
				n.Pix[o+c] = uint8(math.Min(255, float64(n.Pix[o+c])*255/b))
			}
		}
	}
}
