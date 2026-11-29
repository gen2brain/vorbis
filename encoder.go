package vorbis

import (
	"errors"
)

const encChunk = 1024

// Options configures an Encoder.
type Options struct {
	SampleRate int
	Channels   int
	Quality    float32
	Bitrate    int
	MinBitrate int
	MaxBitrate int
	Comments   []string
	Serial     uint32
}

// Packet is an encoded Vorbis audio packet.
type Packet struct {
	Data    []byte
	Granule int64
}

// Encoder encodes PCM into Vorbis packets.
type Encoder struct {
	c       *encSetup
	headers [3][]byte

	books    []*encBook
	floors   []*floorEnc
	residues []*resEnc
	mdct     [2]*mdct
	fft      [2]*drft
	psy      []*psyLook
	ps       *psyScratch
	cs       []*coupleScratch
	ve       *envelope
	bm       bitrateState
	modebits int
	winno    [2]int

	pcm            [][]float32
	pcmCurrent     int
	centerW        int
	lW, W, nW      int
	eofflag        int
	preextrapolate bool
	sequence       int64
	granulepos     int64

	ampmax   float32
	vbAmpmax float32

	mblock, tblock [][]float32
	lowcomp        []float32
	impadnum       int
	lwNo           int
	lwBlockMode    int

	blobs    [packetBlobs]bitWriter
	block    [][]float32
	gmdct    [][]float32
	epeak    [][]float32
	npeak    [][]float32
	iwork    [][]int
	posts    [][packetBlobs][]int
	nonzero  []bool
	poste    []float32
	localMax []float32
	noise    []float32
	tone     []float32
	work     []float32
	reswork  []int

	vb blockState

	pending []float32
	done    bool
}

type blockState struct {
	lW, W, nW int
	blocktype int
	granule   int64
	eos       bool
}

var errEncoderDone = errors.New("vorbis: encoder flushed")

// NewEncoder returns an Encoder for the given options.
func NewEncoder(o Options) (*Encoder, error) {
	var (
		c   *encSetup
		err error
	)

	if o.Bitrate > 0 || o.MinBitrate > 0 || o.MaxBitrate > 0 {
		unset := func(v int) int {
			if v <= 0 {
				return -1
			}

			return v
		}

		c, err = newManagedSetup(o.Channels, o.SampleRate, unset(o.MaxBitrate), unset(o.Bitrate), unset(o.MinBitrate))
	} else {
		c, err = newVBRSetup(o.Channels, o.SampleRate, o.Quality/10)
	}

	if err != nil {
		return nil, err
	}

	e := &Encoder{c: c}
	e.headers = [3][]byte{c.packInfo(), packComment(o.Comments), c.packBooks()}

	for _, b := range c.books {
		e.books = append(e.books, newEncBook(b))
	}

	for i := range c.floors {
		e.floors = append(e.floors, newFloorEnc(&c.floors[i]))
	}

	for i := range c.residues {
		e.residues = append(e.residues, newResEnc(&c.residues[i], e.books))
	}

	bs := c.blocksizes
	ch := c.channels

	for i := range 2 {
		e.mdct[i] = newMDCT(bs[i])
		e.fft[i] = newDrft(bs[i])
		e.winno[i] = ilog(uint32(bs[i])) - 7
	}

	octaves := 0

	for i := 0; i < c.psys; i++ {
		p := newPsyLook(c.psy[i], &c.psyG, bs[c.psy[i].blockflag]/2, c.rate)
		e.psy = append(e.psy, p)
		octaves = max(octaves, p.totalOctaveLines)

		partition := 16
		if p.vi.normalP != 0 {
			partition = p.vi.normalPartition
		}

		e.cs = append(e.cs, newCoupleScratch(ch, partition))
	}

	e.ps = newPsyScratch(bs[1]/2, octaves)
	e.ve = newEnvelope(&c.psyG, ch, bs[1])
	e.bm = newBitrateState(c)
	e.modebits = ilog(uint32(len(c.modes) - 1))

	e.centerW = bs[1] / 2
	e.pcmCurrent = e.centerW
	e.sequence = 3
	e.ampmax = -9999
	e.vbAmpmax = -9999

	e.pcm = make([][]float32, ch)
	e.mblock = make([][]float32, ch)
	e.tblock = make([][]float32, ch)
	e.lowcomp = make([]float32, ch)
	e.block = make([][]float32, ch)
	e.gmdct = make([][]float32, ch)
	e.epeak = make([][]float32, ch)
	e.npeak = make([][]float32, ch)
	e.iwork = make([][]int, ch)
	e.posts = make([][packetBlobs][]int, ch)
	e.nonzero = make([]bool, ch)
	e.poste = make([]float32, ch)
	e.localMax = make([]float32, ch)
	e.noise = make([]float32, bs[1]/2)
	e.tone = make([]float32, bs[1]/2)
	e.work = make([]float32, bs[1])
	e.reswork = make([]int, ch*bs[1]/2)

	for i := range ch {
		e.pcm[i] = make([]float32, bs[1])
		e.mblock[i] = make([]float32, 2048)
		e.tblock[i] = make([]float32, 256)
		e.block[i] = make([]float32, bs[1])
		e.gmdct[i] = make([]float32, bs[1]/2)
		e.epeak[i] = make([]float32, bs[1]/2)
		e.npeak[i] = make([]float32, bs[1]/2)
		e.iwork[i] = make([]int, bs[1]/2)
	}

	return e, nil
}

// Headers returns the identification, comment and setup header packets.
func (e *Encoder) Headers() [3][]byte {
	return e.headers
}

// Encode encodes interleaved samples and returns the packets completed so far.
func (e *Encoder) Encode(pcm []float32) ([]Packet, error) {
	if e.done {
		return nil, errEncoderDone
	}

	ch := e.c.channels
	if len(pcm)%ch != 0 {
		return nil, errors.New("vorbis: partial frame")
	}

	var out []Packet

	for len(pcm) > 0 {
		need := encChunk*ch - len(e.pending)
		if len(e.pending) == 0 && len(pcm) >= encChunk*ch {
			out = e.chunk(out, pcm[:encChunk*ch])
			pcm = pcm[encChunk*ch:]

			continue
		}

		take := min(need, len(pcm))
		e.pending = append(e.pending, pcm[:take]...)
		pcm = pcm[take:]

		if len(e.pending) == encChunk*ch {
			out = e.chunk(out, e.pending)
			e.pending = e.pending[:0]
		}
	}

	return out, nil
}

// Flush encodes the buffered samples, ends the stream and returns the remaining packets.
func (e *Encoder) Flush() ([]Packet, error) {
	if e.done {
		return nil, errEncoderDone
	}

	var out []Packet

	if len(e.pending) > 0 {
		out = e.chunk(out, e.pending)
		e.pending = e.pending[:0]
	}

	e.wrote(0)
	out = e.drain(out)
	e.done = true

	return out, nil
}

func (e *Encoder) chunk(out []Packet, pcm []float32) []Packet {
	ch := e.c.channels
	vals := len(pcm) / ch

	e.buffer(vals)

	for i := range ch {
		d := e.pcm[i][e.pcmCurrent:]

		for k := range vals {
			d[k] = pcm[k*ch+i]
		}
	}

	e.wrote(vals)

	return e.drain(out)
}

func (e *Encoder) drain(out []Packet) []Packet {
	for {
		if !e.blockout() {
			return out
		}

		e.analysis()

		choice := packetBlobs / 2
		if e.bm.managed {
			choice = e.bm.addBlock(e.c, e.blobs[:], e.vb.W)
		}

		data := e.blobs[choice].bytes()
		out = append(out, Packet{Data: append([]byte(nil), data...), Granule: e.vb.granule})

		if e.vb.eos {
			return out
		}
	}
}

func (e *Encoder) buffer(vals int) {
	if need := e.pcmCurrent + vals; need > len(e.pcm[0]) {
		for i := range e.pcm {
			e.pcm[i] = append(e.pcm[i], make([]float32, need+vals-len(e.pcm[i]))...)
		}
	}
}

func (e *Encoder) preextrapolateHelper() {
	const order = 16

	e.preextrapolate = true

	n := e.pcmCurrent
	if n-e.centerW <= order*2 {
		return
	}

	var lpc [order]float32

	work := make([]float32, n)

	for _, pcm := range e.pcm {
		for j := range n {
			work[j] = pcm[n-j-1]
		}

		lpcFromData(work, lpc[:], n-e.centerW, order)
		lpcPredict(lpc[:], work[n-e.centerW-order:], order, work[n-e.centerW:], e.centerW)

		for j := range n {
			pcm[n-j-1] = work[j]
		}
	}
}

func (e *Encoder) wrote(vals int) {
	bs := e.c.blocksizes

	if vals <= 0 {
		const order = 32

		if !e.preextrapolate {
			e.preextrapolateHelper()
		}

		e.buffer(bs[1] * 3)
		e.eofflag = e.pcmCurrent
		e.pcmCurrent += bs[1] * 3

		var lpc [order]float32

		for _, pcm := range e.pcm {
			if e.eofflag > order*2 {
				n := min(e.eofflag, bs[1])
				lpcFromData(pcm[e.eofflag-n:], lpc[:], n, order)
				lpcPredict(lpc[:], pcm[e.eofflag-order:], order, pcm[e.eofflag:], e.pcmCurrent-e.eofflag)
			} else {
				clear(pcm[e.eofflag:e.pcmCurrent])
			}
		}

		return
	}

	amp := e.c.hi.preAmplitude

	for _, pcm := range e.pcm {
		d := pcm[e.pcmCurrent : e.pcmCurrent+vals]
		for i := range d {
			d[i] *= amp
		}
	}

	e.pcmCurrent += vals

	if !e.preextrapolate && e.pcmCurrent-e.centerW > bs[1] {
		e.preextrapolateHelper()
	}
}

func (e *Encoder) blockout() bool {
	if !e.preextrapolate || e.eofflag == -1 {
		return false
	}

	c := e.c
	bs := c.blocksizes
	beginW := e.centerW - bs[e.W]/2

	bp := e.ve.search(&c.psyG, e.pcm, e.pcmCurrent, e.centerW, e.W, bs)

	switch {
	case bp == -1:
		if e.eofflag == 0 {
			return false
		}

		e.nW = 0
	case bs[0] == bs[1]:
		e.nW = 0
	default:
		e.nW = bp
	}

	centerNext := e.centerW + bs[e.W]/4 + bs[e.nW]/4

	if e.pcmCurrent < centerNext+bs[e.nW]/2 {
		return false
	}

	vb := &e.vb
	vb.lW, vb.W, vb.nW = e.lW, e.W, e.nW
	vb.eos = false

	switch {
	case e.W != 0 && (e.lW == 0 || e.nW == 0):
		vb.blocktype = 0
	case e.W != 0:
		vb.blocktype = 1
	case e.ve.marked(e.centerW, e.lW, e.W, e.nW, bs):
		vb.blocktype = 0
	default:
		vb.blocktype = 1
	}

	vb.granule = e.granulepos
	e.sequence++

	if e.vbAmpmax > e.ampmax {
		e.ampmax = e.vbAmpmax
	}

	e.ampmax = ampmaxDecay(e.ampmax, bs[e.W]/2, c.rate, c.psyG.ampmaxAttPerSec)
	e.vbAmpmax = e.ampmax

	n := bs[e.W]

	for i, pcm := range e.pcm {
		copy(e.block[i][:n], pcm[beginW:beginW+n])
	}

	if e.eofflag != 0 && e.centerW >= e.eofflag {
		e.eofflag = -1
		vb.eos = true

		return true
	}

	newCenterNext := bs[1] / 2
	movementW := centerNext - newCenterNext

	if movementW > 0 {
		e.ve.shift(movementW)
		e.pcmCurrent -= movementW

		for _, pcm := range e.pcm {
			copy(pcm, pcm[movementW:movementW+e.pcmCurrent])
		}

		e.lW = e.W
		e.W = e.nW
		e.centerW = newCenterNext

		if e.eofflag != 0 {
			e.eofflag -= movementW
			if e.eofflag <= 0 {
				e.eofflag = -1
			}

			if e.centerW >= e.eofflag {
				e.granulepos += int64(movementW - (e.centerW - e.eofflag))
			} else {
				e.granulepos += int64(movementW)
			}
		} else {
			e.granulepos += int64(movementW)
		}
	}

	return true
}

func (e *Encoder) applyWindow(d []float32, lW, W, nW int) {
	bs := e.c.blocksizes

	if W == 0 {
		lW, nW = 0, 0
	}

	winL := windows[e.winno[lW]]
	winN := windows[e.winno[nW]]
	n := bs[W]
	ln := bs[lW]
	rn := bs[nW]

	leftbegin := n/4 - ln/4
	leftend := leftbegin + ln/2
	rightbegin := n/2 + n/4 - rn/4
	rightend := rightbegin + rn/2

	i := 0
	for ; i < leftbegin; i++ {
		d[i] = 0
	}

	for p := 0; i < leftend; i, p = i+1, p+1 {
		d[i] *= winL[p]
	}

	for i, p := rightbegin, rn/2-1; i < rightend; i, p = i+1, p-1 {
		d[i] *= winN[p]
	}

	for i = rightend; i < n; i++ {
		d[i] = 0
	}
}

func (e *Encoder) analysis() {
	c := e.c
	vb := &e.vb
	ch := c.channels
	n := c.blocksizes[vb.W]
	n2 := n / 2
	managed := e.bm.managed

	for k := range e.blobs {
		e.blobs[k].reset()
	}

	vif := &c.floors[vb.W]
	info := &c.maps[vb.W]
	psy := e.psy[vb.blocktype+2*vb.W]
	cs := e.cs[vb.blocktype+2*vb.W]
	globalAmpmax := e.vbAmpmax

	blockMode := vb.blocktype | vb.W<<1

	lowpassr := c.lowpassr[vb.W]
	if np := psy.vi.normalPartition; lowpassr%np != 0 {
		lowpassr = (lowpassr/np + 1) * np
	}

	scale := float32(4) / float32(n)
	scaledB := float32(float64(todB(scale)) + .345)

	for i := range ch {
		pcm := e.block[i][:n]
		logfft := pcm

		e.poste[i] = postnoiseDetection(pcm, n, blockMode, e.lwBlockMode)
		e.applyWindow(pcm, vb.lW, vb.W, vb.nW)
		e.mdct[vb.W].forward(pcm, e.gmdct[i][:n2], e.work)
		e.fft[vb.W].forward(pcm)

		logfft[0] = float32(float64(scaledB+todB(pcm[0])) + .345)
		local := logfft[0]

		for j := 1; j < n-1; j += 2 {
			temp := float32(pcm[j]*pcm[j]) + float32(pcm[j+1]*pcm[j+1])
			temp = float32(float64(scaledB+float32(.5*todB(temp))) + .345)
			logfft[(j+1)>>1] = temp

			if temp > local {
				local = temp
			}
		}

		if local > 0 {
			local = 0
		}

		if local > globalAmpmax {
			globalAmpmax = local
		}

		e.localMax[i] = local
	}

	noise := e.noise[:n2]
	tone := e.tone[:n2]

	for i := range ch {
		submap := info.chmux[i]
		fl := e.floors[info.floorsub[submap]]
		mdct := e.gmdct[i][:n2]
		logfft := e.block[i][:n2]
		logmdct := e.block[i][n2:n]
		logmask := logfft
		enpeak := e.epeak[i][:n2]
		nepeak := e.npeak[i]
		lastmdct := e.mblock[i]
		tempmdct := e.tblock[i]
		posts := &e.posts[i]

		*posts = [packetBlobs][]int{}

		for j := range n2 {
			logmdct[j] = float32(float64(todB(mdct[j])) + .345)
		}

		e.lowcomp[i] = psy.loudnoiseFix(e.lowcomp[i], logmdct, blockMode, e.lwBlockMode)
		psy.noisemask(e.lowcomp[i], logmdct, lastmdct, enpeak, nepeak, noise, e.poste[i], blockMode, e.ps)
		psy.tonemask(logfft, tone, globalAmpmax, e.localMax[i], e.ps)

		mix := func(sel int) {
			psy.offsetAndMix(noise, tone, sel, managed, logmask, mdct, logmdct, lastmdct, tempmdct,
				e.lowcomp[i], nepeak, vif.n, blockMode, vb.nW, e.lwBlockMode, e.lwNo, e.impadnum)
		}

		mix(1)
		posts[packetBlobs/2] = fl.fit(logmdct, logmask)

		if managed && posts[packetBlobs/2] != nil {
			mix(2)
			posts[packetBlobs-1] = fl.fit(logmdct, logmask)
			mix(0)
			posts[0] = fl.fit(logmdct, logmask)

			for k := 1; k < packetBlobs/2; k++ {
				posts[k] = fl.interpolateFit(posts[0], posts[packetBlobs/2], k*65536/(packetBlobs/2))
			}

			for k := packetBlobs/2 + 1; k < packetBlobs-1; k++ {
				posts[k] = fl.interpolateFit(posts[packetBlobs/2], posts[packetBlobs-1], (k-packetBlobs/2)*65536/(packetBlobs/2))
			}
		}
	}

	e.vbAmpmax = globalAmpmax

	lo, hi := packetBlobs/2, packetBlobs/2
	if managed {
		lo, hi = 0, packetBlobs-1
	}

	bundle := make([][]int, 0, ch)
	zero := make([]bool, 0, ch)

	for k := lo; k <= hi; k++ {
		w := &e.blobs[k]

		w.write(0, 1)
		w.writeInt(vb.W, e.modebits)

		if vb.W != 0 {
			w.writeInt(vb.lW, 1)
			w.writeInt(vb.nW, 1)
		}

		for i := range ch {
			fl := e.floors[info.floorsub[info.chmux[i]]]
			e.nonzero[i] = fl.encode(w, e.books, e.posts[i][k], e.iwork[i][:n2], n2, n2)
		}

		psy.coupleQuantizeNormalize(k, &c.psyG, info, e.gmdct, e.epeak, e.npeak, e.iwork, e.nonzero,
			c.psyG.slidingLowpass[vb.W][k], ch, lowpassr, cs)

		for s := 0; s < info.submaps; s++ {
			res := e.residues[info.residuesub[s]]

			bundle, zero = bundle[:0], zero[:0]

			for j := range ch {
				if info.chmux[j] == s {
					zero = append(zero, e.nonzero[j])
					bundle = append(bundle, e.iwork[j][:n2])
				}
			}

			part := res.class(bundle, zero)

			bundle = bundle[:0]

			for j := range ch {
				if info.chmux[j] == s {
					bundle = append(bundle, e.iwork[j][:n2])
				}
			}

			res.forward(w, bundle, zero, part, n2, e.reswork)
		}

		if blockMode >= 2 {
			e.impadnum = 0
		}

		if e.lwBlockMode == 0 && blockMode == 1 {
			e.impadnum = 1
		} else if e.impadnum != 0 && e.impadnum < 8 {
			e.impadnum++
		}

		if e.lwBlockMode == blockMode {
			e.lwNo++
		} else {
			e.lwNo = 1
		}

		e.lwBlockMode = blockMode
	}
}
