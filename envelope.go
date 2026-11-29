package vorbis

import "math"

const (
	veBands      = 12
	vePre        = 16
	veWin        = 4
	vePost       = 2
	veNearDC     = 15
	veMinStretch = 2
	veMaxStretch = 12
)

var (
	veBandBegin = [veBands]int{2, 4, 6, 9, 13, 17, 22, 12, 8, 3, 2, 1}
	veBandEnd   = [veBands]int{4, 5, 6, 8, 8, 8, 8, 4, 4, 3, 2, 4}
)

type veBand struct {
	begin, end int
	window     []float32
	total      float32
}

type veFilter struct {
	ampbuf        []float32
	ampptr        int
	nearDC        [veNearDC]float32
	nearDCAcc     float32
	nearDCPartial float32
	nearptr       int
}

type envelope struct {
	ch         int
	winlength  int
	searchstep int
	minenergy  float32

	mdct    *mdct
	mdctWin []float32
	band    [veBands]veBand
	filter  []veFilter
	stretch int
	mark    []int

	current, curmark, cursor int

	vec, work []float32
}

func newEnvelope(gi *psyGlobal, ch, longBlock int) *envelope {
	n := 128
	e := &envelope{
		ch:         ch,
		winlength:  n,
		searchstep: 64,
		minenergy:  gi.preechoMinenergy,
		cursor:     longBlock / 2,
		mdct:       newMDCT(n),
		mdctWin:    make([]float32, n),
		mark:       make([]int, 128),
		vec:        make([]float32, n),
		work:       make([]float32, n),
	}

	for i := 0; i < n; i++ {
		v := float32(math.Sin(float64(i) / (float64(n) - 1.) * math.Pi))
		e.mdctWin[i] = v * v
	}

	for j := range e.band {
		b := &e.band[j]
		b.begin, b.end = veBandBegin[j], veBandEnd[j]
		b.window = make([]float32, b.end)

		for i := 0; i < b.end; i++ {
			b.window[i] = float32(math.Sin((float64(i) + .5) / float64(b.end) * math.Pi))
			b.total += b.window[i]
		}

		b.total = float32(1. / float64(b.total))
	}

	ampLen := veAmpLen()
	e.filter = make([]veFilter, veBands*ch)

	for i := range e.filter {
		e.filter[i].ampbuf = make([]float32, ampLen)
	}

	return e
}

func veAmpLen() int {
	return vePre + vePost - 1
}

func todB(x float32) float32 {
	i := math.Float32bits(x) & 0x7fffffff

	return float32(float32(i)*7.17711438e-7) - 764.6161886
}

func (e *envelope) amp(gi *psyGlobal, data []float32, filters []veFilter) int {
	n := e.winlength
	ret := 0
	minV := e.minenergy
	vec := e.vec

	stretch := max(veMinStretch, e.stretch/2)
	penalty := gi.stretchPenalty - float32(e.stretch/2-veMinStretch)

	if penalty < 0 {
		penalty = 0
	}

	if penalty > gi.stretchPenalty {
		penalty = gi.stretchPenalty
	}

	for i := 0; i < n; i++ {
		vec[i] = data[i] * e.mdctWin[i]
	}

	e.mdct.forward(vec, vec, e.work)

	{
		temp := float32(float64(vec[0]*vec[0]) + float64(float64(.7*float64(vec[1]))*float64(vec[1])) + float64(float64(.2*float64(vec[2]))*float64(vec[2])))
		f := &filters[0]
		ptr := f.nearptr

		var decay float32

		if ptr == 0 {
			f.nearDCAcc = f.nearDCPartial + temp
			decay = f.nearDCAcc
			f.nearDCPartial = temp
		} else {
			f.nearDCAcc += temp
			decay = f.nearDCAcc
			f.nearDCPartial += temp
		}

		f.nearDCAcc -= f.nearDC[ptr]
		f.nearDC[ptr] = temp

		decay = float32(float64(decay) * (1. / (veNearDC + 1)))
		f.nearptr++

		if f.nearptr >= veNearDC {
			f.nearptr = 0
		}

		decay = float32(float64(float64(todB(decay))*.5) - 15.)

		for i := 0; i < n/2; i += 2 {
			val := float32(vec[i]*vec[i]) + float32(vec[i+1]*vec[i+1])
			val = todB(val) * .5

			if val < decay {
				val = decay
			}

			if val < minV {
				val = minV
			}

			vec[i>>1] = val
			decay = float32(float64(decay) - 8.)
		}
	}

	for j := 0; j < veBands; j++ {
		b := &e.band[j]
		acc := float32(0)

		for i := 0; i < b.end; i++ {
			acc += float32(vec[i+b.begin] * b.window[i])
		}

		acc *= b.total

		f := &filters[j]
		this := f.ampptr
		buf := f.ampbuf
		ampLen := len(buf)

		p := this - 1
		if p < 0 {
			p += ampLen
		}

		postmax := max(acc, buf[p])
		postmin := min(acc, buf[p])

		max0, max1 := float32(-99999), float32(-99999)
		min0, min1 := float32(99999), float32(99999)

		i := 0
		for ; i+1 < stretch; i += 2 {
			p--
			if p < 0 {
				p += ampLen
			}

			a := buf[p]

			p--
			if p < 0 {
				p += ampLen
			}

			b := buf[p]

			max0, min0 = max(max0, a), min(min0, a)
			max1, min1 = max(max1, b), min(min1, b)
		}

		if i < stretch {
			p--
			if p < 0 {
				p += ampLen
			}

			max0, min0 = max(max0, buf[p]), min(min0, buf[p])
		}

		premax, premin := max(max0, max1), min(min0, min1)

		valmin := postmin - premin
		valmax := postmax - premax

		f.ampbuf[this] = acc
		f.ampptr++

		if f.ampptr >= ampLen {
			f.ampptr = 0
		}

		if valmax > gi.preechoThresh[j]+penalty {
			ret |= 1
			ret |= 4
		}

		if valmin < gi.postechoThresh[j]-penalty {
			ret |= 2
		}
	}

	return ret
}

func (e *envelope) search(gi *psyGlobal, pcm [][]float32, pcmCurrent, centerW, w int, bs [2]int) int {
	first := e.current / e.searchstep
	last := pcmCurrent/e.searchstep - veWin

	if first < 0 {
		first = 0
	}

	if need := last + veWin + vePost; need > len(e.mark) {
		e.mark = append(e.mark, make([]int, need-len(e.mark))...)
	}

	for j := first; j < last; j++ {
		ret := 0

		e.stretch++
		if e.stretch > veMaxStretch*2 {
			e.stretch = veMaxStretch * 2
		}

		for i := 0; i < e.ch; i++ {
			ret |= e.amp(gi, pcm[i][e.searchstep*j:], e.filter[i*veBands:(i+1)*veBands])
		}

		e.mark[j+vePost] = 0

		if ret&1 != 0 {
			e.mark[j] = 1
			e.mark[j+1] = 1
		}

		if ret&2 != 0 {
			e.mark[j] = 1
			if j > 0 {
				e.mark[j-1] = 1
			}
		}

		if ret&4 != 0 {
			e.stretch = -1
		}
	}

	e.current = last * e.searchstep

	testW := centerW + bs[w]/4 + bs[1]/2 + bs[0]/4

	for j := e.cursor; j < e.current-e.searchstep; j += e.searchstep {
		if j >= testW {
			return 1
		}

		e.cursor = j

		if e.mark[j/e.searchstep] != 0 && j > centerW {
			e.curmark = j

			if j >= testW {
				return 1
			}

			return 0
		}
	}

	return -1
}

func (e *envelope) marked(centerW, lW, w, nW int, bs [2]int) bool {
	beginW := centerW - bs[w]/4
	endW := centerW + bs[w]/4

	if w != 0 {
		beginW -= bs[lW] / 4
		endW += bs[nW] / 4
	} else {
		beginW -= bs[0] / 4
		endW += bs[0] / 4
	}

	if e.curmark >= beginW && e.curmark < endW {
		return true
	}

	for i := beginW / e.searchstep; i < endW/e.searchstep; i++ {
		if e.mark[i] != 0 {
			return true
		}
	}

	return false
}

func (e *envelope) shift(shift int) {
	smallsize := e.current/e.searchstep + vePost
	smallshift := shift / e.searchstep

	copy(e.mark, e.mark[smallshift:smallsize])

	e.current -= shift

	if e.curmark >= 0 {
		e.curmark -= shift
	}

	e.cursor -= shift
}
