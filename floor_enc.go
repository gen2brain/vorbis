package vorbis

type floorEnc struct {
	floor1Info
	t       *floor1Template
	reverse [65]int
}

func newFloorEnc(t *floor1Template) *floorEnc {
	f := &floorEnc{t: t}
	f.partitions = t.partitions
	f.partitionClass = t.partitionClass
	f.classDim = t.classDim
	f.classSubs = t.classSubs
	f.classBook = t.classBook
	f.classSubbook = t.classSubbook
	f.mult = t.mult
	f.postlist = t.postlist

	for j := 0; j < f.partitions; j++ {
		f.posts += f.classDim[f.partitionClass[j]]
	}

	f.posts += 2
	f.look()

	for i := 0; i < f.posts; i++ {
		f.reverse[f.forward[i]] = i
	}

	return f
}

type lsfitAcc struct {
	x0, x1                    int
	xa, ya, x2a, y2a, xya, an int
	xb, yb, x2b, y2b, xyb, bn int
}

func dBquant(x float32) int {
	v := float32(x*7.3142857) + 1023.5

	switch {
	case v >= 2147483648:
		return 0
	case v >= 1024:
		return 1023
	case v >= 0:
		return int(v)
	}

	return 0
}

func (f *floorEnc) accumulateFit(flr, mdct []float32, x0, x1 int, a *lsfitAcc, n int) int {
	*a = lsfitAcc{x0: x0, x1: x1}

	if x1 >= n {
		x1 = n - 1
	}

	for i := x0; i <= x1; i++ {
		q := dBquant(flr[i])
		if q == 0 {
			continue
		}

		if mdct[i]+f.t.twofitatten >= flr[i] {
			a.xa += i
			a.ya += q
			a.x2a += i * i
			a.y2a += q * q
			a.xya += i * q
			a.an++
		} else {
			a.xb += i
			a.yb += q
			a.x2b += i * i
			a.y2b += q * q
			a.xyb += i * q
			a.bn++
		}
	}

	return a.an
}

func (f *floorEnc) fitLine(a []lsfitAcc, y0, y1 *int) bool {
	var xb, yb, x2b, y2b, xyb, bn float64

	x0 := a[0].x0
	x1 := a[len(a)-1].x1

	for i := range a {
		weight := float64(float32(float32(a[i].bn+a[i].an)*f.t.twofitweight)/float32(a[i].an+1)) + 1.

		xb += float64(a[i].xb) + float64(float64(a[i].xa)*weight)
		yb += float64(a[i].yb) + float64(float64(a[i].ya)*weight)
		x2b += float64(a[i].x2b) + float64(float64(a[i].x2a)*weight)
		y2b += float64(a[i].y2b) + float64(float64(a[i].y2a)*weight)
		xyb += float64(a[i].xyb) + float64(float64(a[i].xya)*weight)
		bn += float64(a[i].bn) + float64(float64(a[i].an)*weight)
	}

	if *y0 >= 0 {
		xb += float64(x0)
		yb += float64(*y0)
		x2b += float64(x0 * x0)
		y2b += float64(*y0 * *y0)
		xyb += float64(*y0 * x0)
		bn++
	}

	if *y1 >= 0 {
		xb += float64(x1)
		yb += float64(*y1)
		x2b += float64(x1 * x1)
		y2b += float64(*y1 * *y1)
		xyb += float64(*y1 * x1)
		bn++
	}

	denom := float64(bn*x2b) - float64(xb*xb)

	if denom > 0. {
		av := (float64(yb*x2b) - float64(xyb*xb)) / denom
		bv := (float64(bn*xyb) - float64(xb*yb)) / denom

		*y0 = min(max(rint(av+float64(bv*float64(x0))), 0), 1023)
		*y1 = min(max(rint(av+float64(bv*float64(x1))), 0), 1023)

		return false
	}

	*y0, *y1 = 0, 0

	return true
}

func (f *floorEnc) inspectError(x0, x1, y0, y1 int, mask, mdct []float32) bool {
	t := f.t
	dy := y1 - y0
	adx := x1 - x0
	ady := abs(dy)
	base := dy / adx

	sy := base + 1
	if dy < 0 {
		sy = base - 1
	}

	x, y, err := x0, y0, 0
	val := dBquant(mask[x])

	ady -= abs(base * adx)

	mse := (y - val) * (y - val)
	n := 1

	if mdct[x]+t.twofitatten >= mask[x] {
		if float32(y)+t.maxover < float32(val) || float32(y)-t.maxunder > float32(val) {
			return true
		}
	}

	for x++; x < x1; x++ {
		err += ady
		if err >= adx {
			err -= adx
			y += sy
		} else {
			y += base
		}

		val = dBquant(mask[x])
		mse += (y - val) * (y - val)
		n++

		if mdct[x]+t.twofitatten >= mask[x] && val != 0 {
			if float32(y)+t.maxover < float32(val) || float32(y)-t.maxunder > float32(val) {
				return true
			}
		}
	}

	if t.maxover*t.maxover/float32(n) > t.maxerr {
		return false
	}

	if t.maxunder*t.maxunder/float32(n) > t.maxerr {
		return false
	}

	return float32(mse/n) > t.maxerr
}

func postY(a, b []int, pos int) int {
	if a[pos] < 0 {
		return b[pos]
	}

	if b[pos] < 0 {
		return a[pos]
	}

	return (a[pos] + b[pos]) >> 1
}

func (f *floorEnc) fit(logmdct, logmask []float32) []int {
	n := f.n
	posts := f.posts
	nonzero := 0

	var (
		fits             [64]lsfitAcc
		fitA, fitB, memo [65]int
		lo, hi           [65]int
	)

	for i := 0; i < posts; i++ {
		fitA[i], fitB[i] = -200, -200
		lo[i], hi[i] = 0, 1
		memo[i] = -1
	}

	if posts == 0 {
		nonzero += f.accumulateFit(logmask, logmdct, 0, n, &fits[0], n)
	} else {
		for i := 0; i < posts-1; i++ {
			nonzero += f.accumulateFit(logmask, logmdct, f.sortedIndex[i], f.sortedIndex[i+1], &fits[i], n)
		}
	}

	if nonzero == 0 {
		return nil
	}

	y0, y1 := -200, -200
	f.fitLine(fits[:posts-1], &y0, &y1)

	fitA[0], fitB[0] = y0, y0
	fitB[1], fitA[1] = y1, y1

	for i := 2; i < posts; i++ {
		sortpos := f.reverse[i]
		ln := lo[sortpos]
		hn := hi[sortpos]

		if memo[ln] == hn {
			continue
		}

		lsortpos := f.reverse[ln]
		hsortpos := f.reverse[hn]
		memo[ln] = hn

		lx := f.postlist[ln]
		hx := f.postlist[hn]
		ly := postY(fitA[:], fitB[:], ln)
		hy := postY(fitA[:], fitB[:], hn)

		if !f.inspectError(lx, hx, ly, hy, logmask, logmdct) {
			fitA[i], fitB[i] = -200, -200

			continue
		}

		ly0, ly1, hy0, hy1 := -200, -200, -200, -200
		ret0 := f.fitLine(fits[lsortpos:sortpos], &ly0, &ly1)
		ret1 := f.fitLine(fits[sortpos:hsortpos], &hy0, &hy1)

		if ret0 {
			ly0 = ly
			ly1 = hy0
		}

		if ret1 {
			hy0 = ly1
			hy1 = hy
		}

		if ret0 && ret1 {
			fitA[i], fitB[i] = -200, -200

			continue
		}

		fitB[ln] = ly0
		if ln == 0 {
			fitA[ln] = ly0
		}

		fitA[i] = ly1
		fitB[i] = hy0
		fitA[hn] = hy1

		if hn == 1 {
			fitB[hn] = hy1
		}

		if ly1 >= 0 || hy0 >= 0 {
			for j := sortpos - 1; j >= 0 && hi[j] == hn; j-- {
				hi[j] = i
			}

			for j := sortpos + 1; j < posts && lo[j] == ln; j++ {
				lo[j] = i
			}
		}
	}

	out := make([]int, posts)
	out[0] = postY(fitA[:], fitB[:], 0)
	out[1] = postY(fitA[:], fitB[:], 1)

	for i := 2; i < posts; i++ {
		ln := f.loNeighbor[i-2]
		hn := f.hiNeighbor[i-2]
		predicted := renderPoint(f.postlist[ln], f.postlist[hn], out[ln], out[hn], f.postlist[i])

		if vx := postY(fitA[:], fitB[:], i); vx >= 0 && predicted != vx {
			out[i] = vx
		} else {
			out[i] = predicted | 0x8000
		}
	}

	return out
}

func (f *floorEnc) interpolateFit(a, b []int, del int) []int {
	if a == nil || b == nil {
		return nil
	}

	out := make([]int, f.posts)

	for i := range out {
		out[i] = ((65536-del)*(a[i]&0x7fff) + del*(b[i]&0x7fff) + 32768) >> 16

		if a[i]&0x8000 != 0 && b[i]&0x8000 != 0 {
			out[i] |= 0x8000
		}
	}

	return out
}

func renderLine0(n, x0, x1, y0, y1 int, d []int) {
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

	if x < n {
		d[x] = y
	}

	for x++; x < n; x++ {
		err += ady
		if err >= adx {
			err -= adx
			y += sy
		} else {
			y += base
		}

		d[x] = y
	}
}

func (b *encBook) encode(a int, w *bitWriter) int {
	if a < 0 || a >= b.s.entries {
		return 0
	}

	l := int(b.s.lengths[a])
	w.write(uint64(b.codes[a]), l)

	return l
}

type encBook struct {
	s         *staticBook
	codes     []uint32
	quantvals int
	minval    int
	delta     int
}

func newEncBook(s *staticBook) *encBook {
	return &encBook{
		s:         s,
		codes:     makeWords(s.lengths, 0),
		quantvals: s.maptype1Quantvals(),
		minval:    rint(float64(float32Unpack(s.qMin))),
		delta:     rint(float64(float32Unpack(s.qDelta))),
	}
}

func (f *floorEnc) encode(w *bitWriter, books []*encBook, post []int, ilogmask []int, n, halfBlock int) bool {
	if post == nil {
		w.write(0, 1)
		clear(ilogmask[:halfBlock])

		return false
	}

	posts := f.posts

	var out [65]int

	for i := 0; i < posts; i++ {
		val := post[i] & 0x7fff

		switch f.mult {
		case 1:
			val >>= 2
		case 2:
			val >>= 3
		case 3:
			val /= 12
		case 4:
			val >>= 4
		}

		post[i] = val | post[i]&0x8000
	}

	out[0] = post[0]
	out[1] = post[1]

	for i := 2; i < posts; i++ {
		ln := f.loNeighbor[i-2]
		hn := f.hiNeighbor[i-2]
		predicted := renderPoint(f.postlist[ln], f.postlist[hn], post[ln], post[hn], f.postlist[i])

		if post[i]&0x8000 != 0 || predicted == post[i] {
			post[i] = predicted | 0x8000
			out[i] = 0

			continue
		}

		headroom := min(f.quantQ-predicted, predicted)
		val := post[i] - predicted

		switch {
		case val < 0 && val < -headroom:
			val = headroom - val - 1
		case val < 0:
			val = -1 - (val << 1)
		case val >= headroom:
			val += headroom
		default:
			val <<= 1
		}

		out[i] = val
		post[ln] &= 0x7fff
		post[hn] &= 0x7fff
	}

	w.write(1, 1)
	w.writeInt(out[0], f.quantQBits)
	w.writeInt(out[1], f.quantQBits)

	for i, j := 0, 2; i < f.partitions; i++ {
		class := f.partitionClass[i]
		cdim := f.classDim[class]
		csubbits := f.classSubs[class]
		csub := 1 << csubbits

		var bookas [8]int

		cval, cshift := 0, 0

		if csubbits != 0 {
			var maxval [8]int

			for k := 0; k < csub; k++ {
				if b := f.classSubbook[class][k]; b < 0 {
					maxval[k] = 1
				} else {
					maxval[k] = books[b].s.entries
				}
			}

			for k := 0; k < cdim; k++ {
				for l := 0; l < csub; l++ {
					if out[j+k] < maxval[l] {
						bookas[k] = l

						break
					}
				}

				cval |= bookas[k] << cshift
				cshift += csubbits
			}

			books[f.classBook[class]].encode(cval, w)
		}

		for k := 0; k < cdim; k++ {
			if b := f.classSubbook[class][bookas[k]]; b >= 0 && out[j+k] < books[b].s.entries {
				books[b].encode(out[j+k], w)
			}
		}

		j += cdim
	}

	hx, lx := 0, 0
	ly := post[0] * f.mult

	for j := 1; j < posts; j++ {
		current := f.forward[j]

		hy := post[current] & 0x7fff
		if hy != post[current] {
			continue
		}

		hy *= f.mult
		hx = f.postlist[current]

		renderLine0(n, lx, hx, ly, hy, ilogmask)

		lx, ly = hx, hy
	}

	for j := hx; j < halfBlock; j++ {
		ilogmask[j] = ly
	}

	return true
}
