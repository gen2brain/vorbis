package vorbis

import "slices"

// Decoder decodes the audio packets of one Vorbis stream.
type Decoder struct {
	info  *Info
	setup *setup
	mdct  [2]*mdct
	win   [2]int

	modebits int

	r      bitReader
	block  [][]float32
	pcm    [][]float32
	bundle [][]float32
	zero   []bool
	nz     []bool
	memo   []bool
	fits   [][]int
	lsps   [][]float32
	vals   []int

	lW, W       int
	centerW     int
	current     int
	returned    int
	granule     int64
	sequence    int64
	sampleCount int64
	eof         bool
	packets     int64
}

// NewDecoder parses the three header packets and prepares a decoder.
func NewDecoder(id, comment, setup []byte) (*Decoder, error) {
	info := &Info{}

	if err := parseIdentification(info, id); err != nil {
		return nil, err
	}

	if err := parseComment(info, comment); err != nil {
		return nil, err
	}

	s, err := parseSetup(info, setup)
	if err != nil {
		return nil, err
	}

	if !s.init() {
		return nil, errInvalidf("codebook does not describe a complete tree")
	}

	ch := info.Channels
	n1 := info.blocksizes[1]

	d := &Decoder{
		info:     info,
		setup:    s,
		mdct:     [2]*mdct{newMDCT(info.blocksizes[0]), newMDCT(n1)},
		win:      [2]int{ilog(uint32(info.blocksizes[0])) - 7, ilog(uint32(n1)) - 7},
		modebits: ilog(uint32(len(s.modes) - 1)),
		block:    make([][]float32, ch),
		pcm:      make([][]float32, ch),
		bundle:   make([][]float32, ch),
		zero:     make([]bool, ch),
		nz:       make([]bool, ch),
		memo:     make([]bool, ch),
		fits:     make([][]int, ch),
		lsps:     make([][]float32, ch),
		vals:     make([]int, n1),
	}

	for i := range ch {
		d.block[i] = make([]float32, n1)
		d.pcm[i] = make([]float32, n1)
		d.fits[i] = make([]int, 65)
		d.lsps[i] = make([]float32, 256+65)
	}

	d.Reset()

	return d, nil
}

// Info is the stream's identification and comment header.
func (d *Decoder) Info() *Info { return d.info }

// Reset forgets the previous packet, as after a seek.
func (d *Decoder) Reset() {
	for _, p := range d.pcm {
		clear(p)
	}

	d.lW, d.W = 0, 0
	d.centerW = d.info.blocksizes[1] / 2
	d.current = d.centerW
	d.returned = -1
	d.granule = -1
	d.sequence = -1
	d.sampleCount = -1
	d.eof = false
}

// Decode decodes one audio packet and appends its samples, interleaved, to dst.
func (d *Decoder) Decode(dst []float32, packet []byte) ([]float32, error) {
	d.packets++

	if err := d.synthesize(packet, -1, d.packets, false); err != nil {
		return dst, err
	}

	return d.appendPCM(dst), nil
}

func (d *Decoder) appendPCM(dst []float32) []float32 {
	if d.returned < 0 || d.returned >= d.current {
		return dst
	}

	ch := len(d.pcm)
	n := d.current - d.returned
	at := len(dst)

	dst = slices.Grow(dst, n*ch)[:at+n*ch]

	for c, p := range d.pcm {
		out := dst[at+c:]
		for i, v := range p[d.returned:d.current] {
			out[i*ch] = v
		}
	}

	d.returned = d.current

	return dst
}

func (d *Decoder) synthesize(packet []byte, granule, sequence int64, eos bool) error {
	r := &d.r
	r.init(packet)

	if r.read(1) != 0 {
		return errInvalidf("not an audio packet")
	}

	m := int(r.read(d.modebits))
	if m == -1 || m >= len(d.setup.modes) {
		return errInvalidf("audio packet mode")
	}

	md := &d.setup.modes[m]
	w, nW := md.blockflag, 0

	if w != 0 {
		r.read(1)

		if nW = int(r.read(1)); nW == -1 {
			return errInvalidf("audio packet window")
		}
	}

	n := d.info.blocksizes[w]

	d.inverse(&d.setup.mappings[md.mapping], w, n)
	d.blockin(w, granule, sequence, eos)

	return nil
}

func (d *Decoder) inverse(mp *mapping, w, n int) {
	s := d.setup
	r := &d.r
	ch := d.info.Channels

	for i := range ch {
		f := &s.floors[mp.floorsub[mp.chmux[i]]]

		switch f.typ {
		case 0:
			d.lsps[i], d.nz[i] = f.f0.inverse1(r, s.books, d.lsps[i])
		case 1:
			d.nz[i] = f.f1.inverse1(r, s.books, d.fits[i])
		}

		d.memo[i] = d.nz[i]
		clear(d.block[i][:n/2])
	}

	for i := 0; i < mp.couplingSteps; i++ {
		if d.nz[mp.couplingMag[i]] || d.nz[mp.couplingAng[i]] {
			d.nz[mp.couplingMag[i]] = true
			d.nz[mp.couplingAng[i]] = true
		}
	}

	for i := 0; i < mp.submaps; i++ {
		k := 0

		for j := range ch {
			if mp.chmux[j] == i {
				d.zero[k] = d.nz[j]
				d.bundle[k] = d.block[j][:n]
				k++
			}
		}

		res := &s.residues[mp.residuesub[i]]

		switch res.typ {
		case 0, 1:
			d.residue01(res, d.bundle[:k], d.zero[:k], n)
		case 2:
			d.residue2(res, d.bundle[:k], d.zero[:k], n)
		}
	}

	for i := mp.couplingSteps - 1; i >= 0; i-- {
		pm := d.block[mp.couplingMag[i]]
		pa := d.block[mp.couplingAng[i]]

		for j := 0; j < n/2; j++ {
			mag, ang := pm[j], pa[j]

			if mag > 0 {
				if ang > 0 {
					pm[j], pa[j] = mag, mag-ang
				} else {
					pa[j], pm[j] = mag, mag+ang
				}
			} else {
				if ang > 0 {
					pm[j], pa[j] = mag, mag+ang
				} else {
					pa[j], pm[j] = mag, mag-ang
				}
			}
		}
	}

	for i := range ch {
		out := d.block[i]
		f := &s.floors[mp.floorsub[mp.chmux[i]]]

		switch f.typ {
		case 0:
			f.f0.mapInit(w, n/2)

			if d.memo[i] {
				lsp := d.lsps[i]
				lspToCurve(out, f.f0.linearmap[w], n/2, f.f0.barkmap, lsp, f.f0.order, lsp[f.f0.order], float32(f.f0.ampdB))
			} else {
				clear(out[:n/2])
			}
		case 1:
			if d.memo[i] {
				f.f1.inverse2(d.fits[i], n/2, out)
			} else {
				clear(out[:n/2])
			}
		}
	}

	for i := range ch {
		d.mdct[w].backward(d.block[i], d.block[i])
	}
}

func (d *Decoder) residue01(res *residueInfo, in [][]float32, nonzero []bool, n int) {
	used := 0

	for i := range in {
		if nonzero[i] {
			in[used] = in[i]
			used++
		}
	}

	if used == 0 {
		return
	}

	in = in[:used]
	r := &d.r
	spp := res.grouping
	ppw := d.setup.books[res.groupbook].dim
	end := min(res.end, n>>1)

	count := end - res.begin
	if count <= 0 {
		return
	}

	partvals := count / spp
	partwords := (partvals + ppw - 1) / ppw
	phrase := d.setup.books[res.groupbook]

	words := make([][]int, len(in))
	for j := range words {
		words[j] = make([]int, partwords)
	}

	for s := 0; s < res.stages; s++ {
		for i, l := 0, 0; i < partvals; l++ {
			if s == 0 {
				for j := range in {
					temp := phrase.decode(r)
					if temp == -1 || temp >= res.partvals {
						return
					}

					words[j][l] = temp
				}
			}

			for k := 0; k < ppw && i < partvals; k, i = k+1, i+1 {
				for j := range in {
					offset := res.begin + i*spp
					part := words[j][l] / res.mults[k] % res.partitions

					if res.secondstages[part]&(1<<s) == 0 {
						continue
					}

					book := res.partbooks[part][s]
					if book == nil {
						continue
					}

					var ok bool

					if res.typ == 0 {
						ok = book.decodevsAdd(in[j][offset:], r, spp, d.vals)
					} else {
						ok = book.decodevAdd(in[j][offset:], r, spp)
					}

					if !ok {
						return
					}
				}
			}
		}
	}
}

func (d *Decoder) residue2(res *residueInfo, in [][]float32, nonzero []bool, n int) {
	ch := len(in)
	r := &d.r
	spp := res.grouping
	phrase := d.setup.books[res.groupbook]
	ppw := phrase.dim
	end := min(res.end, (n*ch)>>1)

	count := end - res.begin
	if count <= 0 {
		return
	}

	partvals := count / spp
	partwords := (partvals + ppw - 1) / ppw

	any := false
	for _, z := range nonzero {
		any = any || z
	}

	if !any {
		return
	}

	words := make([]int, partwords)

	for s := 0; s < res.stages; s++ {
		for i, l := 0, 0; i < partvals; l++ {
			if s == 0 {
				temp := phrase.decode(r)
				if temp == -1 || temp >= res.partvals {
					return
				}

				words[l] = temp
			}

			for k := 0; k < ppw && i < partvals; k, i = k+1, i+1 {
				part := words[l] / res.mults[k] % res.partitions
				if res.secondstages[part]&(1<<s) == 0 {
					continue
				}

				book := res.partbooks[part][s]
				if book != nil && !book.decodevvAdd(in, i*spp+res.begin, ch, r, spp) {
					return
				}
			}
		}
	}
}

func (d *Decoder) blockin(w int, granule, sequence int64, eos bool) {
	bs := d.info.blocksizes
	d.lW = d.W
	d.W = w

	if d.sequence == -1 || d.sequence+1 != sequence {
		d.granule = -1
		d.sampleCount = -1
	}

	d.sequence = sequence

	n := bs[w] >> 1
	n0 := bs[0] >> 1
	n1 := bs[1] >> 1

	thisCenter, prevCenter := 0, n1
	if d.centerW != 0 {
		thisCenter, prevCenter = n1, 0
	}

	for j := range d.pcm {
		p := d.block[j]
		pcm := d.pcm[j]

		switch {
		case d.lW != 0 && w != 0:
			win := windows[d.win[1]]
			pcm := pcm[prevCenter:]

			for i := range n1 {
				pcm[i] = float32(pcm[i]*win[n1-i-1]) + float32(p[i]*win[i])
			}
		case d.lW != 0:
			win := windows[d.win[0]]
			pcm := pcm[prevCenter+n1/2-n0/2:]

			for i := range n0 {
				pcm[i] = float32(pcm[i]*win[n0-i-1]) + float32(p[i]*win[i])
			}
		case w != 0:
			win := windows[d.win[0]]
			pcm := pcm[prevCenter:]
			p := p[n1/2-n0/2:]

			i := 0
			for ; i < n0; i++ {
				pcm[i] = float32(pcm[i]*win[n0-i-1]) + float32(p[i]*win[i])
			}

			for ; i < n1/2+n0/2; i++ {
				pcm[i] = p[i]
			}
		default:
			win := windows[d.win[0]]
			pcm := pcm[prevCenter:]

			for i := range n0 {
				pcm[i] = float32(pcm[i]*win[n0-i-1]) + float32(p[i]*win[i])
			}
		}

		copy(pcm[thisCenter:thisCenter+n], p[n:n+n])
	}

	if d.centerW != 0 {
		d.centerW = 0
	} else {
		d.centerW = n1
	}

	if d.returned == -1 {
		d.returned = thisCenter
		d.current = thisCenter
	} else {
		d.returned = prevCenter
		d.current = prevCenter + bs[d.lW]/4 + bs[w]/4
	}

	step := int64(bs[d.lW]/4 + bs[w]/4)

	if d.sampleCount == -1 {
		d.sampleCount = 0
	} else {
		d.sampleCount += step
	}

	switch {
	case d.granule == -1:
		if granule == -1 {
			break
		}

		d.granule = granule

		if d.sampleCount <= granule {
			break
		}

		extra := max(d.sampleCount-granule, 0)

		if eos {
			extra = min(extra, int64(d.current-d.returned))
			d.current -= int(extra)
		} else {
			d.returned = min(d.returned+int(extra), d.current)
		}
	default:
		d.granule += step

		if granule == -1 || d.granule == granule {
			break
		}

		if d.granule > granule && eos {
			extra := min(d.granule-granule, int64(d.current-d.returned))
			d.current -= int(max(extra, 0))
		}

		d.granule = granule
	}

	if eos {
		d.eof = true
	}
}
