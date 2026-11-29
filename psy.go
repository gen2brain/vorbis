package vorbis

import "math"

const (
	negInf       = float32(-9999)
	ehmerMax     = 56
	ehmerOffset  = 16
	pBands       = 17
	pLevels      = 8
	pLevel0      = 30.
	maxATH       = 88
	compandLevel = 40
)

type psyLook struct {
	n  int
	vi *vorbisInfoPsy

	tonecurves  [pBands][pLevels][]float32
	noiseoffset [3][]float32

	ath    []float32
	octave []int
	bark   []int

	firstoc                int
	shiftoc                int
	eighthOctaveLines      int
	totalOctaveLines       int
	rate                   int
	m3n                    [3]int
	mVal                   float32
	tonecompEndp           int
	tonecompThres          float32
	ntfixNoiseoffset       []float32
	minNNLp                int
	tonefixEnd             int
	n25p, n33p, n75p       int
	nn25pt, nn50pt, nn75pt int
}

func toOC(n float64) float64 {
	return float64(math.Log(n)*float64(float32(1.442695))) - float64(float32(5.965784))
}

func fromOC(o float64) float64 {
	return math.Exp((o + float64(float32(5.965784))) * float64(float32(.693147)))
}

func toBarkInt(n int) float64 {
	return float64(float64(float32(13.1))*math.Atan(float64(float32(.00074)*float32(n)))) +
		float64(float64(float32(2.24))*math.Atan(float64(float32(int64(n)*int64(n))*float32(1.85e-8)))) + float64(float32(1e-4)*float32(n))
}

func rint(v float64) int {
	return cInt(math.RoundToEven(v))
}

func cInt(v float64) int {
	if v >= -2147483648 && v < 2147483648 {
		return int(int32(v))
	}

	return math.MinInt32
}

func newPsyLook(vi *vorbisInfoPsy, gi *psyGlobal, n, rate int) *psyLook {
	p := &psyLook{}

	p.eighthOctaveLines = gi.eighthOctaveLines
	p.shiftoc = rint(math.Log(float64(float32(gi.eighthOctaveLines)*8))/math.Log(float64(float32(2)))) - 1

	scale := float64(int(1) << (p.shiftoc + 1))
	p.firstoc = int(float64(toOC(float64(float32(.25)*float32(rate))*.5/float64(n))*scale) - float64(gi.eighthOctaveLines))
	maxoc := int(float64(toOC(float64((float32(n)+.25)*float32(rate))*.5/float64(n))*scale) + float64(float32(.5)))
	p.totalOctaveLines = maxoc - p.firstoc + 1
	p.ath = make([]float32, n)
	p.octave = make([]int, n)
	p.bark = make([]int, n)
	p.vi = vi
	p.n = n
	p.rate = rate

	p.n25p = n / 4
	p.n33p = n / 3
	p.n75p = p.n25p * 3
	p.nn25pt = vi.normalPartition / 4
	p.nn50pt = p.nn25pt + p.nn25pt
	p.nn75pt = p.nn25pt * 3

	sel := -1

	switch {
	case rate < 26000:
		p.mVal = 0
	case rate < 38000:
		p.mVal = .93

		switch n {
		case 128:
			sel, p.m3n = 0, m3nTables[0]
		case 256:
			sel, p.m3n = 1, m3nTables[3]
		case 1024:
			sel = 2
		case 2048:
			sel = 3
		}
	case rate > 46000:
		p.mVal = 1.205

		switch n {
		case 128:
			sel, p.m3n = 4, m3nTables[2]
		case 256:
			sel, p.m3n = 5, m3nTables[5]
		case 1024:
			sel = 6
		case 2048:
			sel = 7
		}
	default:
		p.mVal = 1

		switch n {
		case 128:
			sel, p.m3n = 8, m3nTables[1]
		case 256:
			sel, p.m3n = 9, m3nTables[4]
		case 1024:
			sel = 10
		case 2048:
			sel = 11
		}
	}

	if sel < 0 {
		p.tonecompThres = .25
	} else {
		a := aotuvPresets[sel]
		p.tonecompEndp, p.tonecompThres, p.minNNLp, p.tonefixEnd = a.tonecompEndp, a.tonecompThres, a.minNNLp, a.tonefixEnd
	}

	j := 0

	for i := 0; i < maxATH-1; i++ {
		endpos := rint(fromOC(float64(float64(i+1)*.125)-2.) * 2 * float64(n) / float64(rate))
		base := athCurve[i]

		if j < endpos {
			delta := (athCurve[i+1] - base) / float32(endpos-j)

			for ; j < endpos && j < n; j++ {
				p.ath[j] = float32(float64(base) + 100.)
				base += delta
			}
		}
	}

	cs := p.ath[j-1]
	ds := p.ath[j-1] - p.ath[j-2]

	for i := j; i < n; i, cs = i+1, cs+ds {
		p.ath[i] = cs
	}

	lo, hi := -99, 1
	step := rate / (2 * n)

	for i := 0; i < n; i++ {
		bark := float32(toBarkInt(step * i))

		for lo+vi.noisewindowlomin < i && toBarkInt(step*lo) < float64(bark-vi.noisewindowlo) {
			lo++
		}

		for hi <= n && (hi < i+vi.noisewindowhimin || toBarkInt(step*hi) < float64(bark+vi.noisewindowhi)) {
			hi++
		}

		p.bark[i] = ((lo - 1) << 16) + (hi - 1)
	}

	for i := 0; i < n; i++ {
		p.octave[i] = int(float64(toOC(float64(float32(i)+.25)*.5*float64(rate)/float64(n))*scale) + float64(float32(.5)))
	}

	p.setupToneCurves(vi.toneatt, float32(float64(rate)*.5/float64(n)), n, vi.toneCenterboost, vi.toneDecay)

	for i := range p.noiseoffset {
		p.noiseoffset[i] = make([]float32, n)
	}

	p.ntfixNoiseoffset = make([]float32, n)

	for i := 0; i < n; i++ {
		halfoc := float32(toOC((float64(i)+.5)*float64(rate)/(2.*float64(n))) * 2.)

		halfoc = max(halfoc, 0)
		if halfoc >= pBands-1 {
			halfoc = pBands - 1
		}

		inthalfoc := int(halfoc)
		del := halfoc - float32(inthalfoc)

		hi := min(inthalfoc+1, pBands-1)

		for k := range 3 {
			p.noiseoffset[k][i] = float32(float64(float64(vi.noiseoff[k][inthalfoc])*(1.-float64(del))) +
				float64(vi.noiseoff[k][hi]*del))
		}

		p.ntfixNoiseoffset[i] = float32(float64(float64(ntfixOffset[inthalfoc])*(1.-float64(del))) +
			float64(ntfixOffset[hi]*del))
	}

	return p
}

func (p *psyLook) setupToneCurves(curveatt [17]float32, binHz float32, n int, centerBoost, centerDecay float32) {
	var (
		ath   [ehmerMax]float32
		workc [pBands][pLevels][ehmerMax]float32
		athc  [pLevels][ehmerMax]float32
	)

	brute := make([]float32, n)

	for i := 0; i < pBands; i++ {
		off := i * 4

		for j := 0; j < ehmerMax; j++ {
			lowest := float32(999.)

			for k := range 4 {
				v := athCurve[maxATH-1]
				if j+k+off < maxATH {
					v = athCurve[j+k+off]
				}

				if lowest > v {
					lowest = v
				}
			}

			ath[j] = lowest
		}

		for j := range 6 {
			workc[i][j+2] = toneMasks[i][j]
		}

		workc[i][0] = toneMasks[i][0]
		workc[i][1] = toneMasks[i][0]

		for j := 0; j < pLevels; j++ {
			for k := 0; k < ehmerMax; k++ {
				adj := centerBoost + float32(float32(abs(ehmerOffset-k))*centerDecay)
				if adj < 0 && centerBoost > 0 {
					adj = 0
				}

				if adj > 0 && centerBoost < 0 {
					adj = 0
				}

				workc[i][j][k] += adj
			}
		}

		for j := 0; j < pLevels; j++ {
			lv := 2
			if j >= 2 {
				lv = j
			}

			att := float32(float64(curveatt[i]) + 100. - float64(float64(lv)*10.) - pLevel0)
			for k := range workc[i][j] {
				workc[i][j][k] += att
			}

			athc[j] = ath
			att = float32(100. - float64(float32(j)*10) - pLevel0)

			for k := range athc[j] {
				athc[j][k] += att
			}

			for k := range athc[j] {
				if workc[i][j][k] > athc[j][k] {
					athc[j][k] = workc[i][j][k]
				}
			}
		}

		for j := 1; j < pLevels; j++ {
			for k := range athc[j] {
				if athc[j-1][k] < athc[j][k] {
					athc[j][k] = athc[j-1][k]
				}
			}

			for k := range workc[i][j] {
				if athc[j][k] < workc[i][j][k] {
					workc[i][j][k] = athc[j][k]
				}
			}
		}
	}

	bf := float64(binHz)

	render := func(k, m, base int) int {
		l := 0

		for j := 0; j < ehmerMax; j++ {
			loBin := int(fromOC(float64(float64(j)*.125)+float64(float64(base)*.5)-2.0625) / bf)
			hiBin := int(fromOC(float64(float64(j)*.125)+float64(float64(base)*.5)-1.9375)/bf + 1)

			loBin = min(max(loBin, 0), n)
			if loBin < l {
				l = loBin
			}

			hiBin = min(max(hiBin, 0), n)

			for ; l < hiBin && l < n; l++ {
				if brute[l] > workc[k][m][j] {
					brute[l] = workc[k][m][j]
				}
			}
		}

		for ; l < n; l++ {
			if brute[l] > workc[k][m][ehmerMax-1] {
				brute[l] = workc[k][m][ehmerMax-1]
			}
		}

		return l
	}

	for i := 0; i < pBands; i++ {
		bin := int(math.Floor(fromOC(float64(float64(i)*.5)) / bf))
		loCurve := int(math.Ceil(toOC(float64(float32(float32(bin)*binHz)+1)) * 2))
		hiCurve := int(math.Floor(toOC(float64(float32(bin+1)*binHz)) * 2))

		loCurve = max(min(loCurve, i), 0)
		hiCurve = min(hiCurve, pBands-1)

		for m := 0; m < pLevels; m++ {
			ret := make([]float32, ehmerMax+2)

			for j := range brute {
				brute[j] = 999.
			}

			for k := loCurve; k <= hiCurve; k++ {
				render(k, m, k)
			}

			if i+1 < pBands {
				render(i+1, m, i)
			}

			for j := 0; j < ehmerMax; j++ {
				b := int(fromOC(float64(float64(j)*.125)+float64(float64(i)*.5)-2.) / bf)
				if b < 0 || b >= n {
					ret[j+2] = -999.
				} else {
					ret[j+2] = brute[b]
				}
			}

			j := 0
			for ; j < ehmerOffset; j++ {
				if ret[j+2] > -200. {
					break
				}
			}

			ret[0] = float32(j)

			for j = ehmerMax - 1; j > ehmerOffset+1; j-- {
				if ret[j+2] > -200. {
					break
				}
			}

			ret[1] = float32(j)
			p.tonecurves[i][m] = ret
		}
	}
}

func postnoiseDetection(pcm []float32, nn, mode, lwMode int) float32 {
	sn := nn >> 2
	mn := sn + sn
	en := sn + (nn >> 1)
	ret := float32(-1)

	if mode != 2 || lwMode != 0 || nn < 2048 {
		return ret
	}

	var upt, unt float64

	for i := sn; i < mn; i++ {
		upt += math.Abs(float64(pcm[i]))
	}

	for i := mn; i < en; i++ {
		unt += math.Abs(float64(pcm[i]))
	}

	if unt/float64(sn) > 0.01 {
		return ret
	}

	upt = float64(upt * upt)
	unt = float64(unt * unt)
	unt = float64(unt * 15)

	if upt > unt {
		ret = float32(upt - unt)
		if ret < 0.1 {
			ret = -1
		}
	}

	return ret
}

func seedCurve(seed []float32, curves *[pLevels][]float32, amp float32, oc, n, linesper int, dBoffset float32) {
	choice := cInt((float64(amp+dBoffset) - pLevel0) * float64(float32(.1)))
	choice = min(max(choice, 0), pLevels-1)

	posts := curves[choice]
	curve := posts[2:]
	post1 := int(posts[1])
	seedptr := int(float32(oc) + float32((posts[0]-ehmerOffset)*float32(linesper)) - float32(linesper>>1))

	for i := int(posts[0]); i < post1; i++ {
		if seedptr > 0 {
			lin := amp + curve[i]
			if seed[seedptr] < lin {
				seed[seedptr] = lin
			}
		}

		seedptr += linesper
		if seedptr >= n {
			break
		}
	}
}

func (p *psyLook) seedLoop(f, flr, seed []float32, specmax float32) {
	n := p.n
	dBoffset := p.vi.maxCurveDB - specmax

	for i := 0; i < n; i++ {
		mx := f[i]
		oc := p.octave[i]

		for i+1 < n && p.octave[i+1] == oc {
			i++
			if f[i] > mx {
				mx = f[i]
			}
		}

		if mx+6 > flr[i] {
			oc >>= p.shiftoc
			oc = min(max(oc, 0), pBands-1)

			seedCurve(seed, &p.tonecurves[oc], mx, p.octave[i]-p.firstoc, p.totalOctaveLines, p.eighthOctaveLines, dBoffset)
		}
	}
}

func seedChase(seeds []float32, linesper, n int, posstack []int, ampstack []float32) {
	posstack, ampstack = posstack[:n], ampstack[:n]
	stack, pos := 0, 0

	for i := 0; i < n; i++ {
		if stack < 2 {
			posstack[stack] = i
			ampstack[stack] = seeds[i]
			stack++

			continue
		}

		for {
			if seeds[i] < ampstack[stack-1] {
				posstack[stack] = i
				ampstack[stack] = seeds[i]
				stack++

				break
			}

			if i < posstack[stack-1]+linesper && stack > 1 && ampstack[stack-1] <= ampstack[stack-2] && i < posstack[stack-2]+linesper {
				stack--

				continue
			}

			posstack[stack] = i
			ampstack[stack] = seeds[i]
			stack++

			break
		}
	}

	for i := 0; i < stack; i++ {
		var endpos int
		if i < stack-1 && ampstack[i+1] > ampstack[i] {
			endpos = posstack[i+1]
		} else {
			endpos = posstack[i] + linesper + 1
		}

		endpos = min(endpos, n)

		for ; pos < endpos; pos++ {
			seeds[pos] = ampstack[i]
		}
	}
}

func (p *psyLook) maxSeeds(seed, flr []float32, s *psyScratch) {
	n := p.totalOctaveLines
	linesper := p.eighthOctaveLines
	linpos := 0

	seedChase(seed, linesper, n, s.posstack, s.ampstack)

	pos := p.octave[0] - p.firstoc - (linesper >> 1)

	for linpos+1 < p.n {
		minV := seed[pos]
		end := ((p.octave[linpos] + p.octave[linpos+1]) >> 1) - p.firstoc

		if minV > p.vi.toneAbsLimit {
			minV = p.vi.toneAbsLimit
		}

		for pos+1 <= end {
			pos++
			if (seed[pos] > negInf && seed[pos] < minV) || minV == negInf {
				minV = seed[pos]
			}
		}

		end = pos + p.firstoc

		for ; linpos < p.n && p.octave[linpos] <= end; linpos++ {
			if flr[linpos] < minV {
				flr[linpos] = minV
			}
		}
	}

	minV := seed[p.totalOctaveLines-1]
	for ; linpos < p.n; linpos++ {
		if flr[linpos] < minV {
			flr[linpos] = minV
		}
	}
}

func barkNoiseHybridmp(n int, b []int, f, noise []float32, offset float32, fixed int, s *psyScratch) {
	N, X, XX, Y, XY := s.n[:n], s.x[:n], s.xx[:n], s.y[:n], s.xy[:n]

	var tN, tX, tXX, tY, tXY, R, A, B float32

	D := float32(1)

	y := f[0] + offset
	if y < 1 {
		y = 1
	}

	w := float32(float64(y*y) * .5)

	tN += w
	tX += w
	tY += float32(w * y)

	N[0], X[0], XX[0], Y[0], XY[0] = tN, tX, tXX, tY, tXY

	x := float32(1)
	for i := 1; i < n; i, x = i+1, x+1 {
		y = f[i] + offset
		if y < 1 {
			y = 1
		}

		w = float32(y * y)

		tN += w
		tX += float32(w * x)
		tXX += float32(float32(w*x) * x)
		tY += float32(w * y)
		tXY += float32(float32(w*x) * y)

		N[i], X[i], XX[i], Y[i], XY[i] = tN, tX, tXX, tY, tXY
	}

	solve := func() {
		A = float32(tY*tXX) - float32(tX*tXY)
		B = float32(tN*tXY) - float32(tX*tY)
		D = float32(tN*tXX) - float32(tX*tX)
		R = (A + float32(x*B)) / D
	}

	i := 0
	x = 0

	for ; i < n; i, x = i+1, x+1 {
		lo := b[i] >> 16
		hi := b[i] & 0xffff

		if lo >= 0 || -lo >= n || hi >= n {
			break
		}

		tN = N[hi] + N[-lo]
		tX = X[hi] - X[-lo]
		tXX = XX[hi] + XX[-lo]
		tY = Y[hi] + Y[-lo]
		tXY = XY[hi] - XY[-lo]

		solve()

		if R < 0 {
			R = 0
		}

		noise[i] = R - offset
	}

	for ; i < n; i, x = i+1, x+1 {
		lo := b[i] >> 16
		hi := b[i] & 0xffff

		if lo < 0 || lo >= n || hi >= n {
			break
		}

		tN = N[hi] - N[lo]
		tX = X[hi] - X[lo]
		tXX = XX[hi] - XX[lo]
		tY = Y[hi] - Y[lo]
		tXY = XY[hi] - XY[lo]

		solve()

		if R < 0 {
			R = 0
		}

		noise[i] = R - offset
	}

	for ; i < n; i, x = i+1, x+1 {
		R = (A + float32(x*B)) / D
		if R < 0 {
			R = 0
		}

		noise[i] = R - offset
	}

	if fixed <= 0 {
		return
	}

	i = 0
	x = 0

	for ; i < n; i, x = i+1, x+1 {
		hi := i + fixed/2
		lo := hi - fixed

		if hi >= n || lo >= 0 {
			break
		}

		tN = N[hi] + N[-lo]
		tX = X[hi] - X[-lo]
		tXX = XX[hi] + XX[-lo]
		tY = Y[hi] + Y[-lo]
		tXY = XY[hi] - XY[-lo]

		solve()

		if R-offset < noise[i] {
			noise[i] = R - offset
		}
	}

	for ; i < n; i, x = i+1, x+1 {
		hi := i + fixed/2
		lo := hi - fixed

		if hi >= n || lo < 0 {
			break
		}

		tN = N[hi] - N[lo]
		tX = X[hi] - X[lo]
		tXX = XX[hi] - XX[lo]
		tY = Y[hi] - Y[lo]
		tXY = XY[hi] - XY[lo]

		solve()

		if R-offset < noise[i] {
			noise[i] = R - offset
		}
	}

	for ; i < n; i, x = i+1, x+1 {
		R = (A + float32(x*B)) / D
		if R-offset < noise[i] {
			noise[i] = R - offset
		}
	}
}

type psyScratch struct {
	n, x, xx, y, xy []float32
	work            []float32
	seed            []float32
	posstack        []int
	ampstack        []float32
	temp, inmod     [256]float32
}

func newPsyScratch(n, octaves int) *psyScratch {
	return &psyScratch{
		n: make([]float32, n), x: make([]float32, n), xx: make([]float32, n), y: make([]float32, n), xy: make([]float32, n),
		work: make([]float32, n), seed: make([]float32, octaves),
		posstack: make([]int, octaves), ampstack: make([]float32, octaves),
	}
}

func (p *psyLook) ntfix(spectral, noise []float32, blockMode int, s *psyScratch) {
	n := p.n
	nx := p.tonefixEnd
	limit := float32(math.Abs(float64(p.noiseoffset[1][0])))

	if nx == 0 {
		return
	}

	temp, inmod := &s.temp, &s.inmod
	clear(temp[:])
	clear(inmod[:])

	switch {
	case blockMode <= 1:
		const upc, unc = 3, 4

		nxplus := nx + unc
		tolerance := float32(9)
		strength := float32(.6)

		if n == 256 {
			tolerance = 15
		}

		if nxplus > n {
			nx = n
			nxplus = n - unc
		}

		for i := 0; i < nxplus; i++ {
			if spectral[i] < -70 {
				inmod[i] = float32(-70 + float64(float64(spectral[i]+70)*.1))
			} else {
				inmod[i] = spectral[i]
			}
		}

		for i := unc; i < nx; i++ {
			if !(spectral[i] > spectral[i-1] && spectral[i] > spectral[i+1]) {
				continue
			}

			ps, pe := i-1, i+1
			upper, under := i-upc, i+unc

			for j := ps; j > upper; j-- {
				if spectral[j+1] < spectral[j] {
					break
				}

				ps = j
			}

			for j := pe; j < under; j++ {
				if spectral[j-1] < spectral[j] {
					break
				}

				pe = j
			}

			ss := inmod[i] - inmod[ps]
			ss = cmax(ss, inmod[i]-inmod[pe])

			if ss > tolerance {
				if spectral[i] > noise[i] {
					ss -= tolerance
					ss *= strength
				}

				for j := ps; j <= pe; j++ {
					temp[j] = cmax(ss, temp[j])
					if temp[j] < 0 {
						temp[j] = 0
					}
				}
			}

			i = pe
		}

		for i := unc - 1; i < nx; i++ {
			test := cmin(p.ntfixNoiseoffset[i], p.noiseoffset[1][i]+limit)
			if temp[i] > test {
				temp[i] = test
			}

			noise[i] -= temp[i]
		}
	case blockMode == 2:
		k := 0

		for i := 0; i < nx; i, k = i+8, k+1 {
			na := 0.

			for j := range 8 {
				na += float64(noise[i+j])
			}

			na /= 8
			temp[k] = float32(na)
		}

		nx /= 8

		for i := 3; i < nx; i++ {
			if !(temp[i] > temp[i-1] && temp[i] > temp[i+1]) {
				continue
			}

			var a int

			thres := float32(0)

			if temp[i-1] > temp[i-2] {
				thres = temp[i-2]
				a = i - 3
			} else {
				thres = temp[i-1]
				a = i - 2
			}

			b := i + 3
			thres = temp[i] - thres

			if thres > 2. {
				e := i * 8
				test := cmin(p.ntfixNoiseoffset[e], p.noiseoffset[1][e]+limit)
				thres = cmin(thres-2, test)
				a *= 8
				b *= 8

				for j := a; j <= b; j++ {
					noise[j] -= thres
				}
			}
		}
	}
}

func cmax(x, y float32) float32 {
	if x < y {
		return y
	}

	return x
}

func cmin(x, y float32) float32 {
	if x > y {
		return y
	}

	return x
}

func (p *psyLook) noisemask(compandLevelV float32, logmdct, lastmdct, epeak, npeak, logmask []float32, poste float32, blockMode int, s *psyScratch) {
	n := p.n
	partition := 16
	if p.vi.normalP != 0 {
		partition = p.vi.normalPartition
	}

	work := s.work[:n]

	barkNoiseHybridmp(n, p.bark, logmdct, logmask, 140., -1, s)

	for i := 0; i < n; i++ {
		work[i] = logmdct[i] - logmask[i]
	}

	barkNoiseHybridmp(n, p.bark, work, logmask, 0., p.vi.noisewindowfixed, s)

	for i := 0; i < n; i++ {
		work[i] = logmdct[i] - work[i]
	}

	p.ntfix(logmdct, work, blockMode, s)

	i := 0

	if compandLevelV > 0 {
		for ; i < p.n33p; i++ {
			dB := min(max(cInt(float64(logmask[i])+.5), 0), compandLevel-1)
			epeak[i] = work[i] + float32(stnCompand[dB])
			nc := p.vi.noisecompand[dB]
			logmask[i] = work[i] + nc - float32((nc-p.vi.noisecompandHigh[dB])*compandLevelV)
		}
	}

	for ; i < n; i++ {
		dB := min(max(cInt(float64(logmask[i])+.5), 0), compandLevel-1)
		epeak[i] = work[i] + float32(stnCompand[dB])
		logmask[i] = work[i] + p.vi.noisecompand[dB]
	}

	for i, k := 0, 0; i < n; i, k = i+partition, k+1 {
		npeak[k] = 0
	}

	if poste > 0 {
		for i, k := 0, 0; i < p.minNNLp; i, k = i+partition, k+1 {
			temp := cmin(cmin(poste, 30), p.noiseoffset[1][i]+30)
			if temp <= 0 {
				continue
			}

			npeak[k] = -1

			for j := 0; j < partition; j++ {
				logmask[i+j] -= temp
			}
		}
	}

	for i, k := 0, 0; i < p.minNNLp; i, k = i+partition, k+1 {
		const nt = float32(4)

		o := p.noiseoffset[1][i+partition-1] + 6
		var me, avge float32

		if o <= 0 || npeak[k] < -0.5 {
			continue
		}

		for j := 0; j < partition; j++ {
			temp := logmdct[i+j] - logmask[i+j]
			if me < temp {
				me = temp
			}

			avge += logmdct[i+j]
		}

		if avge < float32(-95*partition) {
			continue
		}

		if me < nt {
			npeak[k] = cmin(o, nt-me) / nt
		}
	}

	i = 0

	if blockMode > 1 {
		for ; i < p.tonecompEndp; i++ {
			temp := logmdct[i] - epeak[i]
			epeak[i] = 0

			if temp >= 12 {
				if mi := logmdct[i] - lastmdct[i]; mi >= 1 {
					epeak[i] = mi
				}
			}
		}
	}

	clear(epeak[i:n])
}

func (p *psyLook) tonemask(logfft, logmask []float32, globalSpecmax, localSpecmax float32, s *psyScratch) {
	seed := s.seed[:p.totalOctaveLines]
	att := localSpecmax + p.vi.athAdjatt

	for i := range seed {
		seed[i] = negInf
	}

	if att < p.vi.athMaxatt {
		att = p.vi.athMaxatt
	}

	for i := 0; i < p.n; i++ {
		logmask[i] = p.ath[i] + att
	}

	p.seedLoop(logfft, logmask, seed, globalSpecmax)
	p.maxSeeds(seed, logmask, s)
}

type mod3 struct {
	sw, mdctbufFlag                                int
	noiseRate, noiseRateLow, noiseCenter, toneRate float32
}

func setM3p(mp *mod3, lwNo, impadnum, n, hsRate int, toneatt float32, logmdct, lastmdct, tempmdct []float32,
	blockMode, lwBlockMode int, managed bool, offsetSelect int) {
	if hsRate == 0 {
		mp.sw = 0
		mp.mdctbufFlag = 0

		return
	}

	if !managed || offsetSelect == 2 {
		mp.mdctbufFlag = 1
	} else {
		mp.mdctbufFlag = 0

		if offsetSelect == 0 {
			mp.sw = 0

			return
		}
	}

	if blockMode != 0 {
		mp.sw = 0

		return
	}

	switch n {
	case 128:
		count := 3
		if toneatt < 3 {
			count = 2
		}

		if lwBlockMode == 0 {
			if lwNo < 8 {
				mp.noiseRate = float32(0.7 - float64(float32(lwNo-1)/17))
				mp.noiseCenter = float32(lwNo * count)
				mp.toneRate = float32(8 - lwNo)
			} else {
				mp.noiseRate = 0.3
				mp.noiseCenter = 25
				mp.toneRate = 0

				if lwNo*count < 24 {
					mp.noiseCenter = float32(lwNo * count)
				}
			}

			if mp.mdctbufFlag == 1 {
				for i := 0; i < n; i++ {
					tempmdct[i] -= 5
				}
			}
		} else {
			mp.noiseRate = 0.7
			mp.noiseCenter = 0
			mp.toneRate = 8

			if mp.mdctbufFlag == 1 {
				for i := 0; i < n; i++ {
					tempmdct[i] = lastmdct[i] - 5
				}
			}
		}

		mp.noiseRateLow = 0
		mp.sw = 1

		if impadnum != 0 {
			mp.noiseRate = float32(float64(mp.noiseRate) * (float64(impadnum) * 0.125))
		}

		for i := 0; i < n; i++ {
			cell := 75 / float32(freqBfn128[i])

			for j := 1; j < freqBfn128[i]; j++ {
				freqbuf := logmdct[i] - float32(cell*float32(j))
				if tempmdct[i+j] < freqbuf && mp.mdctbufFlag == 1 {
					tempmdct[i+j] = float32(float64(tempmdct[i+j]) + 5./float64(float32(freqBfn128[i+j])))
				}
			}
		}
	case 256:
		if lwBlockMode == 0 {
			count := 6

			if lwNo < 4 {
				mp.noiseRate = float32(0.4 - float64(float32(lwNo-1)/11))
				mp.noiseCenter = float32(lwNo*count + 12)
				mp.toneRate = float32(8 - lwNo*2)
			} else {
				mp.noiseRate = 0.2
				mp.noiseCenter = 30
				mp.toneRate = 0
			}

			if mp.mdctbufFlag == 1 {
				for i := 0; i < n; i++ {
					tempmdct[i] -= 10
				}
			}
		} else {
			mp.noiseRate = 0.6
			mp.noiseCenter = 12
			mp.toneRate = 8

			if mp.mdctbufFlag == 1 {
				for i := 0; i < n; i++ {
					tempmdct[i] = lastmdct[i] - 10
				}
			}
		}

		mp.noiseRateLow = 0
		mp.sw = 1

		if impadnum != 0 {
			mp.noiseRate = float32(float64(mp.noiseRate) * (float64(impadnum) * 0.0625))
		}

		for i := 0; i < n; i++ {
			cell := 75 / float32(freqBfn256[i])

			for j := 1; j < freqBfn256[i]; j++ {
				freqbuf := logmdct[i] - float32(cell*float32(j))
				if tempmdct[i+j] < freqbuf && mp.mdctbufFlag == 1 {
					tempmdct[i+j] = float32(float64(tempmdct[i+j]) + 10./float64(float32(freqBfn256[i+j])))
				}
			}
		}
	default:
		mp.sw = 0
	}

	if managed && offsetSelect == 0 && mp.sw != 0 {
		mp.noiseRate = float32(float64(mp.noiseRate) * 0.2)
	}
}

func (p *psyLook) offsetAndMix(noise, tone []float32, offsetSelect int, managed bool, logmask, mdct, logmdct, lastmdct, tempmdct []float32,
	lowCompand float32, npeak []float32, endBlock, blockMode, nWMode, lwBlockMode, lwNo, impadnum int) {
	n := p.n
	hsrate := 1
	if p.rate < 26000 {
		hsrate = 0
	}

	partition := 16
	if p.vi.normalP != 0 {
		partition = p.vi.normalPartition
	}

	toneatt := p.vi.toneMasteratt[offsetSelect]

	var mp3 mod3

	start := p.vi.normalStart
	end := p.tonecompEndp
	thres := p.tonecompThres

	if lowCompand < 0 || float64(toneatt) < 25. {
		lowCompand = 0
	} else {
		lowCompand = float32(float64(lowCompand) * (float64(toneatt) - 25.))
	}

	setM3p(&mp3, lwNo, impadnum, n, hsrate, toneatt, logmdct, lastmdct, tempmdct, blockMode, lwBlockMode, managed, offsetSelect)

	endBlock += p.vi.normalPartition
	endBlock = min(endBlock, n)

	if hsrate == 0 {
		end = endBlock
	} else if p.vi.normalThresh > 1. {
		start = 9999
	}

	for i := 0; i < n; i++ {
		val := noise[i] + p.noiseoffset[offsetSelect][i]
		tval := tone[i] + toneatt

		if i <= start {
			tval -= lowCompand
		}

		if val > p.vi.noisemaxsupp {
			val = p.vi.noisemaxsupp
		}

		if mp3.sw != 0 && val > tval && val > lastmdct[i] && logmdct[i] > tempmdct[i]+mp3.noiseCenter {
			toneac := false

			if mp3.mdctbufFlag == 1 {
				tempmdct[i] = logmdct[i]
			}

			rateMod := mp3.noiseRateLow
			if logmdct[i] > lastmdct[i] {
				rateMod = mp3.noiseRate
			}

			if impadnum == 0 && i < p.tonecompEndp && val-lastmdct[i] > 20 {
				dBsub := logmdct[i] - lastmdct[i]

				if dBsub > 25 {
					toneac = true

					if tval > -100 && logmdct[i]-tval < 48 {
						trCur := mp3.toneRate
						if dBsub < 35 {
							trCur *= (35 - dBsub) * .1
						}

						tval -= trCur

						if tval < -100 {
							tval = -100
						}

						if logmdct[i]-tval > 48 {
							tval = logmdct[i] - 48
						}
					}
				}
			}

			var mainth float32

			switch {
			case i > p.m3n[0]:
				mainth = 30
			case i > p.m3n[1]:
				mainth = 20
			case i > p.m3n[2]:
				mainth = 10
				rateMod *= .5
			default:
				mainth = 10
				rateMod *= .3
			}

			var valmask float32
			if val-tval > mainth {
				valmask = (float32((val-tval-mainth)*.1) + mainth) * rateMod
			} else {
				valmask = (val - tval) * rateMod
			}

			if val-valmask > lastmdct[i] {
				val -= valmask
			} else {
				val = lastmdct[i]
			}

			if toneac {
				lm := lastmdct[i]
				if lm < -140 {
					lm = -140
				}

				if temp := val - lm; temp > 20 {
					val -= float32((temp - 20) * .2)
				}
			}

			if toneac {
				npeak[i/partition] = -1
			} else if npeak[i/partition] > 0 {
				npeak[i/partition] = 0
			}
		}

		switch {
		case val > tval:
			logmask[i] = val
		case i > start && i < end:
			if logmdct[i] < tval {
				if logmdct[i] < val {
					tval -= float32((tval - val) * thres)
				} else {
					tval = logmdct[i]
				}
			}

			logmask[i] = tval
		default:
			logmask[i] = tval
		}

		if offsetSelect == 1 {
			const coeffi = float32(-17.2)

			val -= logmdct[i]

			var de float32

			if val > coeffi {
				de = float32(1.0 - float64(float64(float64(val-coeffi)*0.005)*float64(p.mVal)))
				if de < 0 {
					de = 0.0001
				}
			} else {
				de = float32(1.0 - float64(float64(float64(val-coeffi)*0.0003)*float64(p.mVal)))
			}

			mdct[i] *= de
		}
	}

	if mp3.mdctbufFlag != 1 {
		return
	}

	const mag = 8

	switch blockMode {
	case 0, 1:
		if nWMode != 0 {
			for i, k := 0, 0; i < n; i, k = i+1, k+mag {
				for j := range mag {
					lastmdct[k+j] = logmdct[i]
				}
			}
		} else {
			copy(lastmdct[:n], logmdct[:n])
		}
	case 2:
		if nWMode == 0 {
			for i := 0; i < n>>3; i++ {
				ni := i * mag
				lastmdct[i] = logmdct[ni]

				for j := 1; j < mag; j++ {
					if lastmdct[i] > logmdct[ni+j] {
						lastmdct[i] = logmdct[ni+j]
					}
				}
			}
		} else {
			copy(lastmdct[:n], logmdct[:n])
		}
	case 3:
		copy(lastmdct[:n], logmdct[:n])
	}
}

func ampmaxDecay(amp float32, n, rate int, attPerSec float32) float32 {
	secs := float32(n) / float32(rate)
	amp += float32(secs * attPerSec)

	if amp < -9999 {
		amp = -9999
	}

	return amp
}

func flagLossless(limit int, prepoint, postpoint, prepointR, postpointR float32, res, mdct, enpeak, floor []float32, flag []int, i, jn int) {
	ps := false
	pointlimit := limit - i

	var point1, point2, ps1, ps2 float32

	if pointlimit > 0 {
		point1 = prepoint
		point2 = prepointR

		if pointlimit-jn <= 0 {
			ps1 = (postpoint - prepoint) / float32(jn)
			ps2 = (postpointR - prepointR) / float32(jn)
			ps = true
		}
	} else {
		point1 = postpoint
		point2 = postpointR
	}

	for j := 0; j < jn; j++ {
		if ps {
			point1 += ps1
			point2 += ps2
		}

		bak := point1

		res[j] = mdct[j] / floor[j]
		r := float32(math.Abs(float64(res[j])))

		point1 -= enpeak[j]
		if point1 < prepoint {
			point1 = prepoint
		}

		switch {
		case !(r < point1):
			flag[j] = 1
		case r < point2:
			flag[j] = 0
		default:
			flag[j] = -1
		}

		point1 = bak
	}
}

func losslessCoupling(mag, ang *int) {
	a, b := int32(*mag), int32(*ang)
	m, g := a, b

	if iabs(a) > iabs(b) {
		if a > 0 {
			g = a - b
		} else {
			g = b - a
		}
	} else {
		if b > 0 {
			g = a - b
		} else {
			g = b - a
		}

		m = b
	}

	if g >= iabs(m)*2 {
		g = -g
		m = -m
	}

	*mag, *ang = int(m), int(g)
}

func losslessCouplingf(mag, ang *float32) {
	a, b := *mag, *ang

	if math.Abs(float64(a)) > math.Abs(float64(b)) {
		if a > 0 {
			*ang = a - b
		} else {
			*ang = b - a
		}
	} else {
		if b > 0 {
			*ang = a - b
		} else {
			*ang = b - a
		}

		*mag = b
	}

	if float64(*ang) >= math.Abs(float64(*mag))*2 {
		*ang = -*ang
		*mag = -*mag
	}
}

func minIndemnityDipoleHypot(a, b, threv float32) float32 {
	const thnor = float32(0.94)

	a2 := float32(math.Abs(float64(a * thnor)))
	b2 := float32(math.Abs(float64(b * thnor)))

	if a > 0 {
		if b > 0 {
			return a2 + b2
		}

		if a > -b {
			return a2 - float32(b2*threv)
		}

		return -(b2 - float32(a2*threv))
	}

	if b < 0 {
		return -(a2 + b2)
	}

	if -a > b {
		return -(a2 - float32(b2*threv))
	}

	return b2 - float32(a2*threv)
}

func ssort(rng, bthresh int, sort []int, q []float32) {
	bthresh = min(bthresh, rng)

	for i := 0; i < bthresh; i++ {
		large := i

		for j := i + 1; j < rng; j++ {
			if q[sort[large]] < q[sort[j]] {
				large = j
			}
		}

		sort[i], sort[large] = sort[large], sort[i]
	}
}

func unitnorm(x float32) float32 {
	return math.Float32frombits(math.Float32bits(x)&0x80000000 | 0x3f800000)
}

func (p *psyLook) noiseNormalize(limit int, r, q, f, res []float32, flags []int, nepeak float32, i, n int, out []int, sort []int) float32 {
	vi := p.vi

	start := n
	if vi.normalP != 0 {
		start = vi.normalStart - i
	}

	if start > n || nepeak < -0.5 {
		start = n
	}

	acc := float32(0)
	count := 0
	j := 0

	if flags == nil {
		for ; j < start; j++ {
			out[j] = rint(float64(res[j]))
		}
	} else {
		for ; j < start; j++ {
			if flags[j] != 1 {
				ve := float32(math.Sqrt(float64(q[j] / f[j])))
				if r[j] < 0 {
					out[j] = -rint(float64(ve))
					res[j] = -ve
				} else {
					out[j] = rint(float64(ve))
					res[j] = ve
				}
			}
		}
	}

	if flags != nil {
		for ; j < n; j++ {
			if flags[j] == 1 {
				continue
			}

			ve := q[j] / f[j]

			if ve < .25 && j >= limit-i {
				acc += ve
				sort[count] = j
				count++

				if r[j] < 0 {
					res[j] = float32(-math.Sqrt(float64(ve)))
				} else {
					res[j] = float32(math.Sqrt(float64(ve)))
				}
			} else {
				ve = float32(math.Sqrt(float64(ve)))

				if r[j] < 0 {
					out[j] = -rint(float64(ve))
					res[j] = -ve
				} else {
					out[j] = rint(float64(ve))
					res[j] = ve
				}

				q[j] = float32(out[j]*out[j]) * f[j]
			}
		}
	} else {
		for ; j < n; j++ {
			ve := float32(res[j] * res[j])

			if ve < .25 {
				acc += ve
				sort[count] = j
				count++
			} else {
				out[j] = rint(float64(res[j]))
				q[j] = float32(out[j]*out[j]) * f[j]
			}
		}
	}

	acc += float32(float32(acc*nepeak) * nepeak)

	if count > 0 {
		iacc := min(cInt(float64(acc))+1, n)
		ssort(count, iacc, sort[:count], q)

		for k := 0; k < count; k++ {
			e := sort[k]

			if float64(acc) >= vi.normalThresh {
				out[e] = cInt(float64(unitnorm(r[e])))
				acc -= 1
				q[e] = f[e]
			} else {
				out[e] = 0
				q[e] = 0
			}
		}
	}

	return acc
}

type coupleScratch struct {
	raw, quant, floor, res [][]float32
	flag                   [][]int
	nz                     []bool
	sort                   []int
}

func newCoupleScratch(ch, partition int) *coupleScratch {
	s := &coupleScratch{nz: make([]bool, ch), sort: make([]int, partition)}

	for range ch {
		s.raw = append(s.raw, make([]float32, partition))
		s.quant = append(s.quant, make([]float32, partition))
		s.floor = append(s.floor, make([]float32, partition))
		s.res = append(s.res, make([]float32, partition))
		s.flag = append(s.flag, make([]int, partition))
	}

	return s
}

func (p *psyLook) coupleQuantizeNormalize(blobno int, g *psyGlobal, vi *mapping, mdct, enpeak, nepeak [][]float32, iwork [][]int,
	nonzero []bool, slidingLowpass, ch, lowpassr int, s *coupleScratch) {
	n := p.n
	partition := 16
	if p.vi.normalP != 0 {
		partition = p.vi.normalPartition
	}

	limit := g.couplingPointlimit[p.vi.blockflag][blobno]
	prepoint := float32(stereoThresholds[g.couplingPrepointamp[blobno]])
	postpoint := float32(stereoThresholds[g.couplingPostpointamp[blobno]])
	prepointX := float32(stereoThresholdsX[g.couplingPrepointamp[blobno]])
	postpointX := float32(stereoThresholdsX[g.couplingPostpointamp[blobno]])

	raw, quant, floor, res, flag, nz := s.raw, s.quant, s.floor, s.res, s.flag, s.nz

	sideResdef := make([]float32, vi.couplingSteps)

	if prepointX < prepoint {
		prepointX = prepoint
	}

	if postpointX < prepoint {
		postpointX = prepoint
	}

	for i := range sideResdef {
		sideResdef[i] = -1
	}

	prae := float32(0.825)
	if vi.couplingSteps == 1 {
		prae = 0.34
	}

	for i, pi := 0, 0; i < lowpassr; i, pi = i+partition, pi+1 {
		jn := min(partition, n-i)

		copy(nz, nonzero)

		for k := range ch {
			clear(flag[k])
		}

		for k := range ch {
			iout := iwork[k][i:]

			if nz[k] {
				for j := 0; j < jn; j++ {
					floor[k][j] = floor1FromDB[iout[j]]
				}

				flagLossless(limit, prepoint, postpoint, prepointX, postpointX, res[k], mdct[k][i:], enpeak[k][i:], floor[k], flag[k], i, jn)

				for j := 0; j < jn; j++ {
					m := mdct[k][i+j]
					quant[k][j] = m * m
					raw[k][j] = m * m

					if m < 0 {
						raw[k][j] *= -1
					}

					floor[k][j] *= floor[k][j]
				}

				p.noiseNormalize(limit, raw[k], quant[k], floor[k], res[k], nil, nepeak[k][pi], i, jn, iout, s.sort)
			} else {
				for j := 0; j < jn; j++ {
					floor[k][j] = 1e-10
					raw[k][j] = 0
					quant[k][j] = 0
					res[k][j] = 0
					flag[k][j] = 0
					iout[j] = 0
				}
			}
		}

		for step := 0; step < vi.couplingSteps; step++ {
			mi, ai := vi.couplingMag[step], vi.couplingAng[step]
			iM, iA := iwork[mi][i:], iwork[ai][i:]
			reM, reA := raw[mi], raw[ai]
			qeM, qeA := quant[mi], quant[ai]
			floorM, floorA := floor[mi], floor[ai]
			resM, resA := res[mi], res[ai]
			fM, fA := flag[mi], flag[ai]
			pointflag := false

			if !nz[mi] && !nz[ai] {
				continue
			}

			nz[mi], nz[ai] = true, true

			if p.tonefixEnd > i {
				rp, pp := 0, 0
				residueDef := float32(0)

				for j := 0; j < jn; j++ {
					if existe(resM[j]) || existe(resA[j]) {
						if referPhase(reM[j], reA[j]) {
							rp++
						} else {
							pp++
						}

						residueDef = float32(float64(residueDef) + math.Abs(math.Abs(float64(resM[j]))-math.Abs(float64(resA[j]))))
					}
				}

				ap := rp + pp

				if ap != 0 {
					residueDef /= float32(ap)
					tempDef := residueDef

					if sideResdef[step] > 0 {
						residueDef = float32(float64(float64(tempDef)*0.5) + float64(float64(sideResdef[step])*0.5))
					}

					sideResdef[step] = tempDef

					if residueDef > 1 {
						for j := 0; j < jn; j++ {
							if fM[j] == -1 || fA[j] == -1 {
								fM[j] = 1
							}
						}
					}

					if float32(rp)/float32(ap) >= prae {
						for j := 0; j < jn; j++ {
							if (fM[j] == -1 || fA[j] == -1) && referPhase(reM[j], reA[j]) {
								fM[j] = 1
							}
						}
					}
				} else {
					sideResdef[step] = -1
				}
			}

			for j := 0; j < jn; j++ {
				if j < slidingLowpass-i {
					if fM[j] == 1 || fA[j] == 1 {
						reM[j] = float32(math.Abs(float64(reM[j])) + math.Abs(float64(reA[j])))
						qeM[j] = qeM[j] + qeA[j]
						fM[j], fA[j] = 1, 1

						losslessCouplingf(&resM[j], &resA[j])
						losslessCoupling(&iM[j], &iA[j])
					} else {
						hpL, hpH := float32(.18), float32(.04)
						if vi.couplingSteps == 1 || step == 3 {
							hpH = .12
						}

						if j < limit-i {
							reM[j] = minIndemnityDipoleHypot(reM[j], reA[j], hpL)
						} else {
							reM[j] = minIndemnityDipoleHypot(reM[j], reA[j], hpH)
						}

						qeM[j] = float32(math.Abs(float64(reM[j])))
						reA[j], qeA[j] = 0, 0
						fA[j] = 1
						iA[j] = 0
						resA[j] = 0

						if nepeak[mi][pi] < -0.5 || nepeak[ai][pi] < -0.5 {
							nepeak[mi][pi] = -1
						} else {
							nepeak[mi][pi] = cmin(nepeak[mi][pi], nepeak[ai][pi])
						}

						pointflag = true
					}
				}

				floorM[j] = floorM[j] + floorA[j]
				floorA[j] = floorM[j]
			}

			if pointflag {
				p.noiseNormalize(limit, raw[mi], quant[mi], floor[mi], res[mi], flag[mi], nepeak[mi][pi], i, jn, iM, s.sort)
			}
		}
	}

	if lowpassr < n {
		for j := range ch {
			clear(iwork[j][lowpassr:n])
		}
	}

	for i := 0; i < vi.couplingSteps; i++ {
		if nonzero[vi.couplingMag[i]] || nonzero[vi.couplingAng[i]] {
			nonzero[vi.couplingMag[i]] = true
			nonzero[vi.couplingAng[i]] = true
		}
	}
}

func existe(x float32) bool {
	return x < -0.5 || x >= 0.5
}

func referPhase(a, b float32) bool {
	return (a > 0 && b < 0) || (b > 0 && a < 0)
}

func (p *psyLook) loudnoiseFix(level float32, logmdct []float32, blockMode, lwBlockMode int) float32 {
	n, nq1, nq3 := p.n, p.n25p, p.n75p

	if p.mVal < 0.5 || p.vi.normalThresh > .45 {
		return -1
	}

	if !((blockMode == 2 && lwBlockMode == 3) || (blockMode == 3 && lwBlockMode == 2)) {
		return level
	}

	hi := 0.

	for i := nq1; i < nq3; i++ {
		if logmdct[i] > -130 {
			hi += float64(logmdct[i])
		} else {
			hi += -130
		}
	}

	hi /= float64(n)

	switch {
	case hi > -40.:
		return -1
	case hi < -50.:
		return 1
	}

	return float32(1. - (hi+50)/10)
}
