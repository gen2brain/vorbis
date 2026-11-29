package vorbis

import "math"

func renderPoint(x0, x1, y0, y1, x int) int {
	y0 &= 0x7fff
	y1 &= 0x7fff

	dy := y1 - y0
	adx := x1 - x0
	ady := abs(dy)
	off := ady * (x - x0) / adx

	if dy < 0 {
		return y0 - off
	}

	return y0 + off
}

func abs(v int) int {
	if v < 0 {
		return -v
	}

	return v
}

func renderLine(n, x0, x1, y0, y1 int, d []float32) {
	dy := y1 - y0
	adx := x1 - x0
	ady := abs(dy)
	base := dy / adx

	sy := base + 1
	if dy < 0 {
		sy = base - 1
	}

	x, y, err := x0, y0, 0
	ady -= abs(base * adx)
	n = min(n, x1)

	if x >= n {
		return
	}

	d = d[:n]
	d[x] *= floor1FromDB[uint8(y)]

	for x++; x < n; x++ {
		err += ady
		if err >= adx {
			err -= adx
			y += sy
		} else {
			y += base
		}

		d[x] *= floor1FromDB[uint8(y)]
	}
}

func (f *floor1Info) inverse1(r *bitReader, books []*codebook, fit []int) bool {
	if r.read(1) != 1 {
		return false
	}

	fit[0] = int(r.read(f.quantQBits))
	fit[1] = int(r.read(f.quantQBits))

	for i, j := 0, 2; i < f.partitions; i++ {
		class := f.partitionClass[i]
		cdim := f.classDim[class]
		csubbits := f.classSubs[class]
		csub := 1 << csubbits
		cval := 0

		if csubbits != 0 {
			if cval = books[f.classBook[class]].decode(r); cval == -1 {
				return false
			}
		}

		for k := range cdim {
			book := f.classSubbook[class][cval&(csub-1)]
			cval >>= csubbits

			if book >= 0 {
				if fit[j+k] = books[book].decode(r); fit[j+k] == -1 {
					return false
				}
			} else {
				fit[j+k] = 0
			}
		}

		j += cdim
	}

	for i := 2; i < f.posts; i++ {
		lo, hi := f.loNeighbor[i-2], f.hiNeighbor[i-2]
		predicted := renderPoint(f.postlist[lo], f.postlist[hi], fit[lo], fit[hi], f.postlist[i])
		hiroom := f.quantQ - predicted
		loroom := predicted
		room := min(hiroom, loroom) << 1
		val := fit[i]

		if val == 0 {
			fit[i] = predicted | 0x8000

			continue
		}

		switch {
		case val >= room && hiroom > loroom:
			val -= loroom
		case val >= room:
			val = -1 - (val - hiroom)
		case val&1 != 0:
			val = -((val + 1) >> 1)
		default:
			val >>= 1
		}

		fit[i] = (val + predicted) & 0x7fff
		fit[lo] &= 0x7fff
		fit[hi] &= 0x7fff
	}

	return true
}

func (f *floor1Info) inverse2(fit []int, n int, out []float32) {
	hx, lx := 0, 0
	ly := min(max(fit[0]*f.mult, 0), 255)

	for j := 1; j < f.posts; j++ {
		current := f.forward[j]

		hy := fit[current] & 0x7fff
		if hy != fit[current] {
			continue
		}

		hx = f.postlist[current]
		hy = min(max(hy*f.mult, 0), 255)

		renderLine(n, lx, hx, ly, hy, out)

		lx, ly = hx, hy
	}

	if hx < n {
		v := floor1FromDB[ly]
		for j := range out[hx:n] {
			out[hx+j] *= v
		}
	}
}

func toBark(n float32) float64 {
	return float64(float64(float32(13.1))*math.Atan(float64(float32(.00074)*n))) +
		float64(float64(float32(2.24))*math.Atan(float64(n*n*float32(1.85e-8)))) + float64(float32(1e-4)*n)
}

func (f *floor0Info) mapInit(w, n int) {
	if f.linearmap[w] != nil {
		return
	}

	scale := float32(float64(f.barkmap) / toBark(float32(f.rate)/2))
	m := make([]int, n+1)

	for j := range n {
		val := int(math.Floor(toBark((float32(f.rate)/2)/float32(n)*float32(j)) * float64(scale)))
		if val >= f.barkmap {
			val = f.barkmap - 1
		}

		m[j] = val
	}

	m[n] = -1
	f.linearmap[w] = m
}

func (f *floor0Info) inverse1(r *bitReader, books []*codebook, lsp []float32) ([]float32, bool) {
	ampraw := int(r.read(f.ampbits))
	if ampraw <= 0 {
		return lsp, false
	}

	maxval := (1 << f.ampbits) - 1
	amp := float32(ampraw) / float32(maxval) * float32(f.ampdB)

	booknum := int(r.read(ilog(uint32(f.numbooks))))
	if booknum == -1 || booknum >= f.numbooks {
		return lsp, false
	}

	b := books[f.books[booknum]]

	if need := f.order + b.dim + 1; cap(lsp) < need {
		lsp = make([]float32, need)
	} else {
		lsp = lsp[:need]
	}

	if !b.decodevSet(lsp, r, f.order) {
		return lsp, false
	}

	var last float32

	for j := 0; j < f.order; {
		for k := 0; j < f.order && k < b.dim; k, j = k+1, j+1 {
			lsp[j] += last
		}

		last = lsp[j-1]
	}

	lsp[f.order] = amp

	return lsp, true
}

func lspToCurve(curve []float32, m []int, n, ln int, lsp []float32, order int, amp, ampoffset float32) {
	wdel := float32(math.Pi / float64(ln))

	for i := range order {
		lsp[i] = float32(2 * math.Cos(float64(lsp[i])))
	}

	for i := 0; i < n; {
		k := m[i]
		p, q := float32(.5), float32(.5)
		w := float32(2 * math.Cos(float64(wdel*float32(k))))

		j := 1
		for ; j < order; j += 2 {
			q *= w - lsp[j-1]
			p *= w - lsp[j]
		}

		if j == order {
			q *= w - lsp[j-1]
			p *= p * (4 - float32(w*w))
			q *= q
		} else {
			p *= p * (2 - w)
			q *= q * (2 + w)
		}

		v := float32(math.Exp(float64(float64(amp)/math.Sqrt(float64(p+q))-float64(ampoffset)) * float64(float32(.11512925))))

		curve[i] *= v

		for i++; m[i] == k; i++ {
			curve[i] *= v
		}
	}
}
