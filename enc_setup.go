package vorbis

import "errors"

const (
	packetBlobs = 15
	lfeLimit    = 250
)

type encResidue struct {
	typ          int
	begin, end   int
	grouping     int
	partitions   int
	partvals     int
	groupbook    int
	secondstages [64]int
	booklist     [512]int
	classmetric1 [64]int
	classmetric2 [64]int
}

type blockSettings struct {
	toneMask, tonePeaklimit, noiseBias, noiseCompand float64
}

type highlevel struct {
	setup            *setupTemplate
	baseSetting      float64
	impulseNoisetune float64

	req              float32
	managed          bool
	bitrateMin       int
	bitrateAv        int
	bitrateAvDamp    float64
	bitrateMax       int
	bitrateReservoir int
	reservoirBias    float64

	impulseBlock   bool
	noiseNormalize bool
	coupling       bool

	stereoPoint    float64
	lowpasskHz     float64
	athFloatingdB  float64
	athAbsolutedB  float64
	ampTrackdBsec  float64
	triggerSetting float64
	preAmplitude   float32
	block          [4]blockSettings
}

type encSetup struct {
	channels, rate int
	blocksizes     [2]int

	bitrateUpper, bitrateNominal, bitrateLower int

	books    []*staticBook
	floors   []floor1Template
	residues []encResidue
	maps     []mapping
	modes    []mode

	psy      [4]*vorbisInfoPsy
	psys     int
	psyG     psyGlobal
	hi       highlevel
	lowpassr [2]int

	bi bitrateInfo
}

type bitrateInfo struct {
	avgRate, minRate, maxRate int
	reservoirBits             int
	reservoirBias             float64
	slewDamp                  float64
}

func lerp(a, b, ds float64) float64 {
	return float64(a*(1-ds)) + float64(b*ds)
}

func setupTemplateFor(ch, rate int, req float64, bitrate bool) (*setupTemplate, float64) {
	if bitrate {
		req /= float64(ch)
	}

	for _, t := range setupList {
		if t.couplingRestriction != -1 && t.couplingRestriction != ch {
			continue
		}

		if rate < t.samplerateMin || rate > t.samplerateMax {
			continue
		}

		m := t.qualityMapping
		if bitrate {
			m = t.rateMapping
		}

		if req < m[0] || req > m[t.mappings] {
			continue
		}

		j := 0
		for ; j < t.mappings; j++ {
			if req >= m[j] && req < m[j+1] {
				break
			}
		}

		if j == t.mappings {
			return t, float64(j) - .001
		}

		low := float32(m[j])
		high := float32(m[j+1])
		del := float32((req - float64(low)) / float64(high-low))

		return t, float64(float32(j) + del)
	}

	return nil, 0
}

func (c *encSetup) setting(channels, rate int) {
	hi := &c.hi
	t := hi.setup

	c.channels = channels
	c.rate = rate

	hi.impulseBlock = true
	hi.noiseNormalize = true

	is := int(hi.baseSetting)
	ds := hi.baseSetting - float64(is)

	hi.stereoPoint = hi.baseSetting
	hi.lowpasskHz = lerp(t.lowpass[is], t.lowpass[is+1], ds)
	hi.preAmplitude = float32(lerp(float64(t.preAmp[is]), float64(t.preAmp[is+1]), ds))
	hi.athFloatingdB = lerp(float64(t.athFloat[is]), float64(t.athFloat[is+1]), ds)
	hi.athAbsolutedB = lerp(float64(t.athAbs[is]), float64(t.athAbs[is+1]), ds)
	hi.ampTrackdBsec = -6
	hi.triggerSetting = hi.baseSetting

	for i := range hi.block {
		hi.block[i] = blockSettings{hi.baseSetting, hi.baseSetting, hi.baseSetting, hi.baseSetting}
	}
}

var errNoMode = errors.New("vorbis: no encoder mode for this sample rate, channel count and quality")

func newVBRSetup(channels, rate int, quality float32) (*encSetup, error) {
	if rate <= 0 || channels < 1 || channels > 255 {
		return nil, errNoMode
	}

	quality = float32(float64(quality) + .0000001)
	if quality >= 1 {
		quality = .9999
	}

	c := &encSetup{}
	c.hi.req = quality

	c.hi.setup, c.hi.baseSetting = setupTemplateFor(channels, rate, float64(quality), false)
	if c.hi.setup == nil {
		return nil, errNoMode
	}

	c.setting(channels, rate)
	c.hi.coupling = true
	c.init()

	return c, nil
}

func newManagedSetup(channels, rate, maxBitrate, nominal, minBitrate int) (*encSetup, error) {
	if rate <= 0 || channels < 1 || channels > 255 {
		return nil, errNoMode
	}

	tnominal := nominal

	if nominal <= 0 {
		switch {
		case maxBitrate > 0 && minBitrate > 0:
			nominal = int(float64(maxBitrate+minBitrate) * .5)
		case maxBitrate > 0:
			nominal = int(float64(maxBitrate) * .875)
		case minBitrate > 0:
			nominal = minBitrate
		default:
			return nil, errors.New("vorbis: no bitrate given")
		}
	}

	c := &encSetup{}
	c.hi.req = float32(nominal)

	c.hi.setup, c.hi.baseSetting = setupTemplateFor(channels, rate, float64(nominal), true)
	if c.hi.setup == nil {
		return nil, errNoMode
	}

	c.setting(channels, rate)

	hi := &c.hi
	hi.coupling = true
	hi.managed = true
	hi.bitrateMin = minBitrate
	hi.bitrateMax = maxBitrate
	hi.bitrateAv = tnominal
	hi.bitrateAvDamp = float64(float32(1.5))
	hi.bitrateReservoir = nominal * 2
	hi.reservoirBias = .1

	c.init()

	return c, nil
}

func (c *encSetup) init() {
	hi := &c.hi
	t := hi.setup
	i0 := 0

	if !hi.impulseBlock {
		i0 = 1
	}

	hi.athFloatingdB = min(max(hi.athFloatingdB, -200), -80)
	hi.ampTrackdBsec = min(max(hi.ampTrackdBsec, -99999), 0)

	is := int(hi.baseSetting)
	c.blocksizes = [2]int{t.blocksizeShort[is], t.blocksizeLong[is]}
	single := c.blocksizes[0] == c.blocksizes[1]

	for i := 0; i < t.floorMappings; i++ {
		c.floorSetup(int(hi.baseSetting), t.floorBooks, t.floorParams, t.floorMappingList[i])
	}

	c.globalPsych(hi.triggerSetting, t.globalParams, t.globalMapping)
	c.globalStereo(t.stereoModes)

	c.psyset(hi.baseSetting, t.noiseNormalStart[0], t.noiseNormalPartition[0], t.noiseNormalThresh, 0)
	c.psyset(hi.baseSetting, t.noiseNormalStart[0], t.noiseNormalPartition[0], t.noiseNormalThresh, 1)

	if !single {
		c.psyset(hi.baseSetting, t.noiseNormalStart[1], t.noiseNormalPartition[1], t.noiseNormalThresh, 2)
		c.psyset(hi.baseSetting, t.noiseNormalStart[1], t.noiseNormalPartition[1], t.noiseNormalThresh, 3)
	}

	c.tonemask(hi.block[i0].toneMask, 0, t.toneMasteratt, t.tone0dB, t.toneAdjImpulse)
	c.tonemask(hi.block[1].toneMask, 1, t.toneMasteratt, t.tone0dB, t.toneAdjOther)

	if !single {
		c.tonemask(hi.block[2].toneMask, 2, t.toneMasteratt, t.tone0dB, t.toneAdjOther)
		c.tonemask(hi.block[3].toneMask, 3, t.toneMasteratt, t.tone0dB, t.toneAdjLong)
	}

	c.compand(hi.block[i0].noiseCompand, 0, t.noiseCompand, t.noiseCompandShortMapping, t.mappings)
	c.compand(hi.block[1].noiseCompand, 1, t.noiseCompand, t.noiseCompandShortMapping, t.mappings)

	if !single {
		c.compand(hi.block[2].noiseCompand, 2, t.noiseCompand, t.noiseCompandLongMapping, t.mappings)
		c.compand(hi.block[3].noiseCompand, 3, t.noiseCompand, t.noiseCompandLongMapping, t.mappings)
	}

	c.peak(hi.block[i0].tonePeaklimit, 0, t.toneDBsuppress)
	c.peak(hi.block[1].tonePeaklimit, 1, t.toneDBsuppress)

	if !single {
		c.peak(hi.block[2].tonePeaklimit, 2, t.toneDBsuppress)
		c.peak(hi.block[3].tonePeaklimit, 3, t.toneDBsuppress)
	}

	bias := 0.
	if i0 == 0 {
		bias = hi.impulseNoisetune
	}

	c.noisebias(hi.block[i0].noiseBias, 0, t.noiseDBsuppress, t.noiseBiasImpulse, t.noiseguards, bias)
	c.noisebias(hi.block[1].noiseBias, 1, t.noiseDBsuppress, t.noiseBiasPadding, t.noiseguards, 0)

	if !single {
		c.noisebias(hi.block[2].noiseBias, 2, t.noiseDBsuppress, t.noiseBiasTrans, t.noiseguards, 0)
		c.noisebias(hi.block[3].noiseBias, 3, t.noiseDBsuppress, t.noiseBiasLong, t.noiseguards, 0)
	}

	for b := 0; b < 4; b++ {
		if !single || b < 2 {
			c.psy[b].athAdjatt = float32(hi.athFloatingdB)
			c.psy[b].athMaxatt = float32(hi.athAbsolutedB)
		}
	}

	c.mapNRes(hi.baseSetting, t.maps)

	if hi.bitrateAv > 0 {
		c.bitrateNominal = hi.bitrateAv
	} else {
		c.bitrateNominal = c.approxBitrate()
	}

	c.bitrateLower = hi.bitrateMin
	c.bitrateUpper = hi.bitrateMax

	if hi.managed {
		c.bi = bitrateInfo{
			avgRate:       hi.bitrateAv,
			minRate:       hi.bitrateMin,
			maxRate:       hi.bitrateMax,
			reservoirBits: hi.bitrateReservoir,
			reservoirBias: hi.reservoirBias,
			slewDamp:      hi.bitrateAvDamp,
		}
	}
}

func (c *encSetup) approxBitrate() int {
	hi := &c.hi
	r := hi.setup.rateMapping
	is := int(hi.baseSetting)
	ds := hi.baseSetting - float64(is)

	return int(float64(lerp(r[is], r[is+1], ds)) * float64(c.channels))
}

func (c *encSetup) floorSetup(is int, books [][]*staticBook, in []floor1Template, x []int) {
	f := in[x[is]]

	maxclass, maxbook := -1, -1

	for i := 0; i < f.partitions; i++ {
		maxclass = max(maxclass, f.partitionClass[i])
	}

	for i := 0; i <= maxclass; i++ {
		maxbook = max(maxbook, f.classBook[i])
		f.classBook[i] += len(c.books)

		for k := 0; k < 1<<f.classSubs[i]; k++ {
			maxbook = max(maxbook, f.classSubbook[i][k])

			if f.classSubbook[i][k] >= 0 {
				f.classSubbook[i][k] += len(c.books)
			}
		}
	}

	for i := 0; i <= maxbook; i++ {
		c.books = append(c.books, books[x[is]][i])
	}

	c.floors = append(c.floors, f)
}

func (c *encSetup) globalPsych(s float64, in []psyGlobal, x []float64) {
	is := int(s)
	ds := s - float64(is)

	c.psyG = in[int(x[is])]

	ds = lerp(x[is], x[is+1], ds)
	is = int(ds)
	ds -= float64(is)

	if ds == 0 && is > 0 {
		is--
		ds = 1
	}

	for i := range 4 {
		c.psyG.preechoThresh[i] = float32(lerp(float64(in[is].preechoThresh[i]), float64(in[is+1].preechoThresh[i]), ds))
		c.psyG.postechoThresh[i] = float32(lerp(float64(in[is].postechoThresh[i]), float64(in[is+1].postechoThresh[i]), ds))
	}

	c.psyG.ampmaxAttPerSec = float32(c.hi.ampTrackdBsec)
}

func (c *encSetup) globalStereo(p []adjStereo) {
	hi := &c.hi
	s := float32(hi.stereoPoint)
	is := int(s)
	ds := float64(s) - float64(is)
	g := &c.psyG
	rate := float64(c.rate)
	bs0, bs1 := float64(c.blocksizes[0]), float64(c.blocksizes[1])

	if p == nil {
		for i := range packetBlobs {
			g.slidingLowpass[0][i] = c.blocksizes[0]
			g.slidingLowpass[1][i] = c.blocksizes[1]
		}

		return
	}

	g.couplingPrepointamp = p[is].pre
	g.couplingPostpointamp = p[is].post

	limit := func(kHz float32, bs float64) int {
		return int(float64(kHz) * 1000 / rate * bs)
	}

	if hi.managed {
		for i := range packetBlobs {
			kHz := float32(lerp(float64(p[is].kHz[i]), float64(p[is+1].kHz[i]), ds))
			g.couplingPointlimit[0][i] = limit(kHz, bs0)
			g.couplingPointlimit[1][i] = limit(kHz, bs1)
			g.couplingPkHz[i] = int(kHz)

			kHz = float32(lerp(float64(p[is].lowpasskHz[i]), float64(p[is+1].lowpasskHz[i]), ds))
			g.slidingLowpass[0][i] = limit(kHz, bs0)
			g.slidingLowpass[1][i] = limit(kHz, bs1)
		}

		return
	}

	kHz := float32(lerp(float64(p[is].kHz[packetBlobs/2]), float64(p[is+1].kHz[packetBlobs/2]), ds))
	for i := range packetBlobs {
		g.couplingPointlimit[0][i] = limit(kHz, bs0)
		g.couplingPointlimit[1][i] = limit(kHz, bs1)
		g.couplingPkHz[i] = int(kHz)
	}

	kHz = float32(lerp(float64(p[is].lowpasskHz[packetBlobs/2]), float64(p[is+1].lowpasskHz[packetBlobs/2]), ds))
	for i := range packetBlobs {
		g.slidingLowpass[0][i] = limit(kHz, bs0)
		g.slidingLowpass[1][i] = limit(kHz, bs1)
	}
}

func (c *encSetup) psyset(s float64, start, part []int, thresh []float64, block int) {
	is := int(s)

	if block >= c.psys {
		c.psys = block + 1
	}

	p := psyInfoTemplate
	p.blockflag = block >> 1

	if c.hi.noiseNormalize {
		p.normalP = 1
		p.normalStart = start[is]
		p.normalPartition = part[is]
		p.normalThresh = thresh[is]
	}

	c.psy[block] = &p
}

func (c *encSetup) tonemask(s float64, block int, att []att3, maxdB []int, in [][17]int) {
	is := int(s)
	ds := s - float64(is)
	p := c.psy[block]

	for k := range 3 {
		p.toneMasteratt[k] = float32(lerp(float64(att[is].att[k]), float64(att[is+1].att[k]), ds))
	}

	p.toneCenterboost = float32(lerp(float64(att[is].boost), float64(att[is+1].boost), ds))
	p.toneDecay = float32(lerp(float64(att[is].decay), float64(att[is+1].decay), ds))
	p.maxCurveDB = float32(lerp(float64(maxdB[is]), float64(maxdB[is+1]), ds))

	for i := range 17 {
		p.toneatt[i] = float32(lerp(float64(in[is][i]), float64(in[is+1][i]), ds))
	}
}

func (c *encSetup) compand(s float64, block int, in [][40]int, x []float64, mappings int) {
	is := int(s)
	ds := s - float64(is)
	stop := min(5, mappings)
	p := c.psy[block]

	p.flacint = float32(ds)

	ds = lerp(x[is], x[is+1], ds)
	is = int(ds)
	ds -= float64(is)

	if ds == 0 && is > 0 {
		is--
		ds = 1
	}

	ishcm := is
	dshcm := ds + .3

	if dshcm > 1 {
		ishcm++
		dshcm--
	}

	if x[stop] < float64(ishcm)+dshcm {
		ishcm = int(x[stop])
		dshcm = x[stop] - float64(ishcm)

		if float64(ishcm)+dshcm < float64(is)+ds {
			ishcm = is
			dshcm = ds
		}
	}

	if dshcm == 0 && ishcm > 0 {
		ishcm--
		dshcm = 1
	}

	for i := range 40 {
		p.noisecompand[i] = float32(lerp(float64(in[is][i]), float64(in[is+1][i]), ds))
	}

	for i := range 40 {
		p.noisecompandHigh[i] = float32(lerp(float64(in[ishcm][i]), float64(in[ishcm+1][i]), dshcm))
	}
}

func (c *encSetup) peak(s float64, block int, suppress []int) {
	is := int(s)
	ds := s - float64(is)

	c.psy[block].toneAbsLimit = float32(lerp(float64(suppress[is]), float64(suppress[is+1]), ds))
}

func (c *encSetup) noisebias(s float64, block int, suppress []int, in [][3][17]int, guard []noiseguard, userbias float64) {
	is := int(s)
	ds := s - float64(is)
	p := c.psy[block]

	p.noisemaxsupp = float32(lerp(float64(suppress[is]), float64(suppress[is+1]), ds))
	p.noisewindowlomin = guard[block].lo
	p.noisewindowhimin = guard[block].hi
	p.noisewindowfixed = guard[block].fixed

	for j := range 3 {
		for i := range 17 {
			p.noiseoff[j][i] = float32(lerp(float64(in[is][j][i]), float64(in[is+1][j][i]), ds))
		}
	}

	for j := range 3 {
		lowest := p.noiseoff[j][0] + 6

		for i := range 17 {
			p.noiseoff[j][i] = float32(float64(p.noiseoff[j][i]) + userbias)
			if p.noiseoff[j][i] < lowest {
				p.noiseoff[j][i] = lowest
			}
		}
	}
}

func (c *encSetup) bookIndex(b *staticBook) int {
	for i, x := range c.books {
		if x == b {
			return i
		}
	}

	c.books = append(c.books, b)

	return len(c.books) - 1
}

func (c *encSetup) residueSetup(number, block int, res *residueTemplate) {
	for len(c.residues) <= number {
		c.residues = append(c.residues, encResidue{})
	}

	t := res.res
	r := &c.residues[number]
	*r = encResidue{
		typ:          res.resType,
		begin:        t.begin,
		end:          t.end,
		grouping:     res.grouping,
		partitions:   t.partitions,
		partvals:     t.partvals,
		groupbook:    t.groupbook,
		secondstages: t.secondstages,
		classmetric1: t.classmetric1,
		classmetric2: t.classmetric2,
	}

	aux, base := res.bookAux, res.booksBase
	if c.hi.managed {
		aux, base = res.bookAuxManaged, res.booksBaseManaged
	}

	for i := 0; i < r.partitions; i++ {
		for k := range 4 {
			if base[i][k] != nil {
				r.secondstages[i] |= 1 << k
			}
		}
	}

	r.groupbook = c.bookIndex(aux)
	booklist := 0

	for i := 0; i < r.partitions; i++ {
		for k := range 4 {
			if base[i][k] != nil {
				r.booklist[booklist] = c.bookIndex(base[i][k])
				booklist++
			}
		}
	}

	freq := c.hi.lowpasskHz * 1000
	f := &c.floors[block]
	nyq := float64(c.rate) / 2
	blocksize := c.blocksizes[block] >> 1

	if freq > nyq {
		freq = nyq
	}

	f.n = int(freq / nyq * float64(blocksize))

	switch res.limitType {
	case 1:
		if c.hi.managed {
			freq = float64(c.psyG.couplingPkHz[packetBlobs-1]) * 1000
		} else {
			freq = float64(c.psyG.couplingPkHz[packetBlobs/2]) * 1000
		}

		freq = min(freq, nyq)
	case 2:
		freq = lfeLimit
	}

	if r.typ == 2 {
		ch := 0

		for i := 0; i < len(c.maps) && ch == 0; i++ {
			m := &c.maps[i]
			for j := 0; j < m.submaps && ch == 0; j++ {
				if m.residuesub[j] == number {
					for k := 0; k < c.channels; k++ {
						if m.chmux[k] == j {
							ch++
						}
					}
				}
			}
		}

		r.end = int(float64(freq/nyq*float64(blocksize)*float64(ch))/float64(r.grouping)+.9) * r.grouping

		if r.end > blocksize*ch {
			r.end = blocksize * ch / r.grouping * r.grouping
		}

		if freq != lfeLimit {
			c.lowpassr[block] = r.end / ch
		}
	} else {
		r.end = int(float64(freq/nyq*float64(blocksize))/float64(r.grouping)+.9) * r.grouping

		if r.end > blocksize {
			r.end = blocksize / r.grouping * r.grouping
		}

		if freq != lfeLimit {
			c.lowpassr[block] = r.end
		}
	}

	if r.end == 0 {
		r.end = r.grouping
	}
}

func (c *encSetup) mapNRes(s float64, maps []mappingTemplate) {
	is := int(s)
	modes := 2

	if c.blocksizes[0] == c.blocksizes[1] {
		modes = 1
	}

	tmpl := &maps[is]

	for i := range modes {
		c.modes = append(c.modes, mode{blockflag: [2]int{0, 1}[i], mapping: [2]int{0, 1}[i]})

		m := tmpl.maps[i]
		m.chmux = append([]int(nil), m.chmux...)
		c.maps = append(c.maps, m)

		for j := 0; j < m.submaps; j++ {
			c.residueSetup(m.residuesub[j], i, &tmpl.res[m.residuesub[j]])
		}
	}
}
