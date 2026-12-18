package imaging

import (
	"image"
	"math"

	dimg "github.com/disintegration/imaging"
)

// BoxToQuad rechnet einen Rahmen in ein Viereck in Pixeln um.
func BoxToQuad(b Box, w, h int) Quad {
	b = clampBox(b)
	l, r, t, u := b.Left*float64(w), b.Right*float64(w), b.Top*float64(h), b.Bottom*float64(h)
	return Quad{{l, t}, {r, t}, {r, u}, {l, u}}
}

func clampBox(b Box) Box {
	c := func(v float64) float64 { return math.Max(0, math.Min(1, v)) }
	b = Box{c(b.Top), c(b.Bottom), c(b.Left), c(b.Right)}
	if b.Right < b.Left {
		b.Left, b.Right = b.Right, b.Left
	}
	if b.Bottom < b.Top {
		b.Top, b.Bottom = b.Bottom, b.Top
	}
	return b
}

// FindDocument sucht das Blatt klassisch (R6 Abschnitt 7): Kopie 400 px, Graustufen,
// Weichzeichner, Otsu, größte helle Fläche, Extrempunkte, Kanten nachgeschärft, Prüfung.
// within == nil: ganzes Bild; sonst nur im Rahmen (+3 % Rand).
// ok=false: kein gültiges Viereck, quad ist dann der Rahmen bzw. das ganze Bild.
// confidence: Überdeckung Viereck/Fläche (IoU) mal Anteil der Viereckkanten, an denen wirklich eine Blattkante liegt.
func FindDocument(img image.Image, within *Box) (quad Quad, ok bool, confidence float64) {
	ib := img.Bounds()
	W, H := ib.Dx(), ib.Dy()
	sb := Box{0, 1, 0, 1}
	if within != nil {
		b := clampBox(*within)
		sb = clampBox(Box{b.Top - 0.03, b.Bottom + 0.03, b.Left - 0.03, b.Right + 0.03})
	}
	fallback := BoxToQuad(sb, W, H)
	rect := image.Rect(int(fallback[0].X), int(fallback[0].Y), int(math.Ceil(fallback[2].X)), int(math.Ceil(fallback[2].Y)))
	if rect.Dx() < 16 || rect.Dy() < 16 {
		return fallback, false, 0
	}
	var src image.Image = img
	if within != nil {
		src = dimg.Crop(img, rect.Add(ib.Min))
	}
	g, w, h := small400(src)
	scale := float64(rect.Dx()) / float64(w)
	g = blurGray(g, w, h, 2)

	var hist [256]int
	for _, v := range g {
		hist[v]++
	}
	t := otsu(hist[:])

	// größte zusammenhängende helle Fläche
	n := w * h
	label := make([]int32, n)
	var stack []int32
	best, bestArea := int32(0), 0
	cur := int32(0)
	for i := 0; i < n; i++ {
		if g[i] <= t || label[i] != 0 {
			continue
		}
		cur++
		area := 0
		stack = append(stack[:0], int32(i))
		label[i] = cur
		for len(stack) > 0 {
			p := int(stack[len(stack)-1])
			stack = stack[:len(stack)-1]
			area++
			x := p % w
			for _, q := range [4]int{p - w, p + w, p - 1, p + 1} {
				if q < 0 || q >= n || (q == p-1 && x == 0) || (q == p+1 && x == w-1) {
					continue
				}
				if g[q] > t && label[q] == 0 {
					label[q] = cur
					stack = append(stack, int32(q))
				}
			}
		}
		if area > bestArea {
			best, bestArea = cur, area
		}
	}
	if bestArea == 0 {
		return fallback, false, 0
	}
	// Löcher (Text) füllen: alles, was vom Rand aus nicht erreichbar ist, gehört zur Fläche
	outside := make([]bool, n)
	stack = stack[:0]
	push := func(p int) {
		if label[p] != best && !outside[p] {
			outside[p] = true
			stack = append(stack, int32(p))
		}
	}
	for x := 0; x < w; x++ {
		push(x)
		push((h-1)*w + x)
	}
	for y := 0; y < h; y++ {
		push(y * w)
		push(y*w + w - 1)
	}
	for len(stack) > 0 {
		p := int(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		x := p % w
		if p >= w {
			push(p - w)
		}
		if p+w < n {
			push(p + w)
		}
		if x > 0 {
			push(p - 1)
		}
		if x < w-1 {
			push(p + 1)
		}
	}
	in := func(x, y int) bool { return x >= 0 && y >= 0 && x < w && y < h && !outside[y*w+x] }

	// Extrempunkte und Randpunkte
	var q Quad
	ext := [4]float64{math.Inf(1), math.Inf(-1), math.Inf(-1), math.Inf(1)}
	filled := 0
	var border []Pt
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if outside[y*w+x] {
				continue
			}
			filled++
			fx, fy := float64(x)+0.5, float64(y)+0.5
			if s := fx + fy; s < ext[0] {
				ext[0], q[0] = s, Pt{fx, fy}
			}
			if s := fx - fy; s > ext[1] {
				ext[1], q[1] = s, Pt{fx, fy}
			}
			if s := fx + fy; s > ext[2] {
				ext[2], q[2] = s, Pt{fx, fy}
			}
			if s := fx - fy; s < ext[3] {
				ext[3], q[3] = s, Pt{fx, fy}
			}
			if !in(x-1, y) || !in(x+1, y) || !in(x, y-1) || !in(x, y+1) {
				border = append(border, Pt{fx, fy})
			}
		}
	}
	q = refineQuad(q, border, float64(w), float64(h))

	// Prüfung
	qa := quadArea(q)
	convex := isConvex(q)
	inter, union := 0, 0
	if convex {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				a, b := !outside[y*w+x], inQuad(q, float64(x)+0.5, float64(y)+0.5)
				if a && b {
					inter++
				}
				if a || b {
					union++
				}
			}
		}
	}
	iou := 0.0
	if union > 0 {
		iou = float64(inter) / float64(union)
	}
	support, sharp := edgeSupport(q, border, g, w, h)
	solidity := float64(bestArea) / float64(filled)
	confidence = iou * support
	ok = convex &&
		float64(filled) >= 0.08*float64(n) && // R6 nennt 20 %; ein schmaler Bon füllt aber nur etwa 15 %
		math.Abs(qa-float64(filled)) <= 0.25*float64(filled) &&
		solidity >= 0.6 && support >= 0.6 && sharp
	if !ok {
		return fallback, false, math.Min(confidence, 0.49)
	}
	ox, oy := float64(rect.Min.X), float64(rect.Min.Y)
	// Ecken um ein Pixel der kleinen Kopie nach innen ziehen, damit kein dunkler Saum ins entzerrte Bild kommt
	cx, cy := (q[0].X+q[1].X+q[2].X+q[3].X)/4, (q[0].Y+q[1].Y+q[2].Y+q[3].Y)/4
	for i := range q {
		if d := math.Hypot(q[i].X-cx, q[i].Y-cy); d > 4 {
			q[i] = Pt{q[i].X + (cx-q[i].X)/d*1.2, q[i].Y + (cy-q[i].Y)/d*1.2}
		}
	}
	for i := range q {
		quad[i] = Pt{
			math.Max(0, math.Min(float64(W), ox+q[i].X*scale)),
			math.Max(0, math.Min(float64(H), oy+q[i].Y*scale)),
		}
	}
	return quad, true, confidence
}

// refineQuad legt durch die Randpunkte jeder Seite eine Ausgleichsgerade und schneidet benachbarte Geraden.
func refineQuad(q Quad, border []Pt, w, h float64) Quad {
	type line struct {
		m, d Pt
		ok   bool
	}
	var lines [4]line
	for i := 0; i < 4; i++ {
		a, b := q[i], q[(i+1)%4]
		l := line{m: a, d: Pt{b.X - a.X, b.Y - a.Y}}
		length := math.Hypot(l.d.X, l.d.Y)
		if length < 8 {
			continue
		}
		l.d = Pt{l.d.X / length, l.d.Y / length}
		tol := math.Max(4, 0.04*length)
		for pass := 0; pass < 2; pass++ {
			var sx, sy, sxx, syy, sxy, cnt float64
			for _, p := range border {
				rx, ry := p.X-l.m.X, p.Y-l.m.Y
				if math.Abs(rx*l.d.Y-ry*l.d.X) > tol {
					continue
				}
				// nur der mittlere Teil der Seite, damit die Nachbarkante nicht hineinzieht
				ts := ((p.X-a.X)*(b.X-a.X) + (p.Y-a.Y)*(b.Y-a.Y)) / (length * length)
				if ts < 0.12 || ts > 0.88 {
					continue
				}
				sx += p.X
				sy += p.Y
				sxx += p.X * p.X
				syy += p.Y * p.Y
				sxy += p.X * p.Y
				cnt++
			}
			if cnt < 10 {
				break
			}
			mx, my := sx/cnt, sy/cnt
			cxx, cyy, cxy := sxx/cnt-mx*mx, syy/cnt-my*my, sxy/cnt-mx*my
			th := 0.5 * math.Atan2(2*cxy, cxx-cyy)
			l.m, l.d, l.ok = Pt{mx, my}, Pt{math.Cos(th), math.Sin(th)}, true
			tol = 2
		}
		lines[i] = l
	}
	out := q
	maxMove := 0.08 * math.Hypot(w, h)
	for i := 0; i < 4; i++ {
		l1, l2 := lines[(i+3)%4], lines[i]
		if !l1.ok || !l2.ok {
			continue
		}
		den := l1.d.X*l2.d.Y - l1.d.Y*l2.d.X
		if math.Abs(den) < 0.2 {
			continue
		}
		s := ((l2.m.X-l1.m.X)*l2.d.Y - (l2.m.Y-l1.m.Y)*l2.d.X) / den
		p := Pt{l1.m.X + s*l1.d.X, l1.m.Y + s*l1.d.Y}
		if math.Hypot(p.X-q[i].X, p.Y-q[i].Y) <= maxMove {
			out[i] = p
		}
	}
	return out
}

// edgeSupport: Anteil der Viereckkanten, an dem Randpunkte der Fläche liegen (0..1, schlechteste Seite zählt halb),
// und ob an den Kanten ein deutlicher Helligkeitssprung liegt (kein weicher Verlauf).
func edgeSupport(q Quad, border []Pt, g []uint8, w, h int) (float64, bool) {
	minS, sumS := 1.0, 0.0
	var jumps []float64
	for i := 0; i < 4; i++ {
		a, b := q[i], q[(i+1)%4]
		dx, dy := b.X-a.X, b.Y-a.Y
		length := math.Hypot(dx, dy)
		if length < 8 {
			return 0, false
		}
		ux, uy := dx/length, dy/length
		bins := make([]bool, int(length)+1)
		for _, p := range border {
			rx, ry := p.X-a.X, p.Y-a.Y
			if math.Abs(rx*uy-ry*ux) > 2.5 {
				continue
			}
			if t := rx*ux + ry*uy; t >= 0 && t <= length {
				bins[int(t)] = true
			}
		}
		lo, hi := int(0.1*length), int(0.9*length)
		cnt := 0
		for k := lo; k < hi; k++ {
			if bins[k] {
				cnt++
			}
			// Sprung quer zur Kante: 4 px innen gegen 4 px außen (innen liegt bei dieser Eckenfolge rechts der Richtung)
			px, py := a.X+ux*float64(k), a.Y+uy*float64(k)
			ix, iy := int(px-uy*4), int(py+ux*4)
			ex, ey := int(px+uy*4), int(py-ux*4)
			if ix < 0 || iy < 0 || ix >= w || iy >= h || ex < 0 || ey < 0 || ex >= w || ey >= h {
				continue
			}
			jumps = append(jumps, float64(g[iy*w+ix])-float64(g[ey*w+ex]))
		}
		s := float64(cnt) / float64(max(1, hi-lo))
		sumS += s
		minS = math.Min(minS, s)
	}
	if len(jumps) < 20 {
		return (minS + sumS/4) / 2, false // Fläche füllt das ganze Bild: keine Blattkante zu sehen
	}
	strong := 0
	for _, j := range jumps {
		if j >= 20 {
			strong++
		}
	}
	return (minS + sumS/4) / 2, float64(strong) >= 0.6*float64(len(jumps))
}

func quadArea(q Quad) float64 {
	s := 0.0
	for i := 0; i < 4; i++ {
		a, b := q[i], q[(i+1)%4]
		s += a.X*b.Y - b.X*a.Y
	}
	return math.Abs(s) / 2
}

func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func isConvex(q Quad) bool {
	for _, p := range q {
		if !isFinite(p.X) || !isFinite(p.Y) {
			return false
		}
	}
	sign := 0.0
	for i := 0; i < 4; i++ {
		a, b, c := q[i], q[(i+1)%4], q[(i+2)%4]
		cr := (b.X-a.X)*(c.Y-b.Y) - (b.Y-a.Y)*(c.X-b.X)
		if !isFinite(cr) || math.Abs(cr) < 1e-6 {
			return false
		}
		if sign == 0 {
			sign = cr
		} else if (cr > 0) != (sign > 0) {
			return false
		}
	}
	return true
}

func inQuad(q Quad, x, y float64) bool {
	pos, neg := false, false
	for i := 0; i < 4; i++ {
		a, b := q[i], q[(i+1)%4]
		cr := (b.X-a.X)*(y-a.Y) - (b.Y-a.Y)*(x-a.X)
		if cr > 0 {
			pos = true
		} else if cr < 0 {
			neg = true
		}
	}
	return !(pos && neg)
}

// otsu liefert die Schwelle; hell ist, was darüber liegt.
func otsu(hist []int) uint8 {
	total, sum := 0, 0.0
	for i, c := range hist {
		total += c
		sum += float64(i * c)
	}
	var wB, sumB, best float64
	th := 0
	for i, c := range hist {
		wB += float64(c)
		if wB == 0 {
			continue
		}
		wF := float64(total) - wB
		if wF == 0 {
			break
		}
		sumB += float64(i * c)
		d := sumB/wB - (sum-sumB)/wF
		if v := wB * wF * d * d; v > best {
			best, th = v, i
		}
	}
	return uint8(th)
}

// blurGray: trennbarer Gauß-Weichzeichner auf Graustufen.
func blurGray(g []uint8, w, h int, sigma float64) []uint8 {
	r := int(math.Ceil(sigma * 3))
	k := make([]float64, 2*r+1)
	sum := 0.0
	for i := range k {
		d := float64(i - r)
		k[i] = math.Exp(-d * d / (2 * sigma * sigma))
		sum += k[i]
	}
	for i := range k {
		k[i] /= sum
	}
	tmp := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := 0.0
			for i, kv := range k {
				xx := min(max(x+i-r, 0), w-1)
				s += kv * float64(g[y*w+xx])
			}
			tmp[y*w+x] = s
		}
	}
	out := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := 0.0
			for i, kv := range k {
				yy := min(max(y+i-r, 0), h-1)
				s += kv * tmp[yy*w+x]
			}
			out[y*w+x] = uint8(s + 0.5)
		}
	}
	return out
}

// Sharpness: Varianz des Laplace auf der 400er-Kopie. Richtwert: unter etwa 60 wirkt ein Textfoto unscharf.
func Sharpness(img image.Image) float64 {
	g, w, h := small400(img)
	if w < 3 || h < 3 {
		return 0
	}
	var s, s2, n float64
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			i := y*w + x
			l := float64(int(g[i-w]) + int(g[i+w]) + int(g[i-1]) + int(g[i+1]) - 4*int(g[i]))
			s += l
			s2 += l * l
			n++
		}
	}
	m := s / n
	return s2/n - m*m
}
