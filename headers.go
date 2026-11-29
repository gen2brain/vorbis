package vorbis

import (
	"errors"
	"fmt"
	"slices"
)

var (
	ErrInvalid     = errors.New("vorbis: invalid data")
	ErrUnsupported = errors.New("vorbis: unsupported feature")
)

func errInvalidf(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

// Info is the identification and comment header of a stream.
type Info struct {
	Channels   int
	SampleRate int

	// BitrateMax, BitrateNominal and BitrateMin are the header's hints in bits per second, 0 when unset.
	BitrateMax, BitrateNominal, BitrateMin int

	// Vendor and Comments are from the comment header.
	Vendor   string
	Comments []string

	blocksizes [2]int
}

type floor1Info struct {
	partitions     int
	partitionClass [31]int
	classDim       [16]int
	classSubs      [16]int
	classBook      [16]int
	classSubbook   [16][8]int
	mult           int
	postlist       [65]int
	posts          int

	n           int
	forward     [65]int
	sortedIndex [65]int
	loNeighbor  [63]int
	hiNeighbor  [63]int
	quantQ      int
	quantQBits  int
}

type floor0Info struct {
	order, rate, barkmap, ampbits, ampdB, numbooks int
	books                                          [16]int
	linearmap                                      [2][]int
}

type floor struct {
	typ int
	f0  *floor0Info
	f1  *floor1Info
}

type residueInfo struct {
	typ          int
	begin, end   int
	grouping     int
	partitions   int
	partvals     int
	groupbook    int
	secondstages [64]int
	booklist     [512]int

	stages    int
	partbooks [][]*codebook
	mults     []int
}

type mapping struct {
	submaps       int
	chmux         []int
	floorsub      [16]int
	residuesub    [16]int
	couplingSteps int
	couplingMag   [256]int
	couplingAng   [256]int
}

type mode struct {
	blockflag int
	mapping   int
}

type setup struct {
	static   []*staticBook
	books    []*codebook
	floors   []floor
	residues []residueInfo
	mappings []mapping
	modes    []mode
}

const maxBookValues = 1 << 22

func readString(r *bitReader, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.read(8))
	}

	return string(b)
}

func checkMagic(r *bitReader, kind int64) bool {
	return r.read(8) == kind && readString(r, 6) == "vorbis"
}

func parseIdentification(info *Info, b []byte) error {
	var r bitReader

	r.init(b)

	if !checkMagic(&r, 1) {
		return errInvalidf("not a Vorbis identification header")
	}

	if r.read(32) != 0 {
		return fmt.Errorf("%w: Vorbis version", ErrUnsupported)
	}

	info.Channels = int(r.read(8))
	info.SampleRate = int(r.read(32))
	info.BitrateMax = int(int32(r.read(32)))
	info.BitrateNominal = int(int32(r.read(32)))
	info.BitrateMin = int(int32(r.read(32)))

	bs0, bs1 := r.read(4), r.read(4)
	if bs0 < 0 || bs1 < 0 {
		return errInvalidf("identification header is short")
	}

	info.blocksizes = [2]int{1 << bs0, 1 << bs1}

	if info.SampleRate < 1 || info.Channels < 1 || info.blocksizes[0] < 64 ||
		info.blocksizes[1] < info.blocksizes[0] || info.blocksizes[1] > 8192 || r.read(1) != 1 {
		return errInvalidf("identification header")
	}

	return nil
}

func parseComment(info *Info, b []byte) error {
	var r bitReader

	r.init(b)

	if !checkMagic(&r, 3) {
		return errInvalidf("not a Vorbis comment header")
	}

	vendor := int(int32(r.read(32)))
	if vendor < 0 || vendor > len(r.b)-8 {
		return errInvalidf("vendor length")
	}

	info.Vendor = readString(&r, vendor)

	n := int(int32(r.read(32)))
	if n < 0 || n > (len(r.b)-r.bytes())>>2 {
		return errInvalidf("comment count")
	}

	info.Comments = make([]string, n)

	for i := range n {
		l := int(int32(r.read(32)))
		if l < 0 || l > len(r.b)-r.bytes() {
			return errInvalidf("comment length")
		}

		info.Comments[i] = readString(&r, l)
	}

	if r.read(1) != 1 {
		return errInvalidf("comment header framing")
	}

	return nil
}

func parseSetup(info *Info, b []byte) (*setup, error) {
	var r bitReader

	r.init(b)

	if !checkMagic(&r, 5) {
		return nil, errInvalidf("not a Vorbis setup header")
	}

	s := &setup{}

	n := int(r.read(8)) + 1
	if n <= 0 {
		return nil, errInvalidf("codebook count")
	}

	budget := 0

	for range n {
		book, ok := unpackStaticBook(&r)
		if !ok {
			return nil, errInvalidf("codebook %d", len(s.static))
		}

		if budget += book.entries * max(book.dim, 1); budget > maxBookValues {
			return nil, fmt.Errorf("%w: codebooks of more than %d values", ErrUnsupported, maxBookValues)
		}

		s.static = append(s.static, book)
	}

	times := int(r.read(6)) + 1
	if times <= 0 {
		return nil, errInvalidf("time count")
	}

	for range times {
		if t := r.read(16); t != 0 {
			return nil, errInvalidf("time type")
		}
	}

	if n = int(r.read(6)) + 1; n <= 0 {
		return nil, errInvalidf("floor count")
	}

	for range n {
		var f floor

		f.typ = int(r.read(16))

		ok := false

		switch f.typ {
		case 0:
			f.f0, ok = s.unpackFloor0(&r)
		case 1:
			f.f1, ok = s.unpackFloor1(&r)
		}

		if !ok {
			return nil, errInvalidf("floor %d", len(s.floors))
		}

		s.floors = append(s.floors, f)
	}

	if n = int(r.read(6)) + 1; n <= 0 {
		return nil, errInvalidf("residue count")
	}

	for range n {
		typ := int(r.read(16))
		if typ < 0 || typ > 2 {
			return nil, errInvalidf("residue type %d", typ)
		}

		res, ok := s.unpackResidue(&r)
		if !ok {
			return nil, errInvalidf("residue %d", len(s.residues))
		}

		res.typ = typ
		s.residues = append(s.residues, *res)
	}

	if n = int(r.read(6)) + 1; n <= 0 {
		return nil, errInvalidf("mapping count")
	}

	for range n {
		if typ := r.read(16); typ != 0 {
			return nil, errInvalidf("mapping type %d", typ)
		}

		m, ok := s.unpackMapping(&r, info.Channels)
		if !ok {
			return nil, errInvalidf("mapping %d", len(s.mappings))
		}

		s.mappings = append(s.mappings, *m)
	}

	if n = int(r.read(6)) + 1; n <= 0 {
		return nil, errInvalidf("mode count")
	}

	for range n {
		var m mode

		m.blockflag = int(r.read(1))
		window := r.read(16)
		transform := r.read(16)
		m.mapping = int(r.read(8))

		if window >= 1 || transform >= 1 || m.mapping >= len(s.mappings) || m.mapping < 0 {
			return nil, errInvalidf("mode %d", len(s.modes))
		}

		s.modes = append(s.modes, m)
	}

	if r.read(1) != 1 {
		return nil, errInvalidf("setup header framing")
	}

	return s, nil
}

func (s *setup) unpackFloor0(r *bitReader) (*floor0Info, bool) {
	f := &floor0Info{
		order:    int(r.read(8)),
		rate:     int(r.read(16)),
		barkmap:  int(r.read(16)),
		ampbits:  int(r.read(6)),
		ampdB:    int(r.read(8)),
		numbooks: int(r.read(4)) + 1,
	}

	if f.order < 1 || f.rate < 1 || f.barkmap < 1 || f.numbooks < 1 {
		return nil, false
	}

	for j := range f.numbooks {
		b := int(r.read(8))
		if b < 0 || b >= len(s.static) || s.static[b].maptype == 0 || s.static[b].dim < 1 {
			return nil, false
		}

		f.books[j] = b
	}

	return f, true
}

func (s *setup) unpackFloor1(r *bitReader) (*floor1Info, bool) {
	f := &floor1Info{}
	maxclass := -1

	f.partitions = int(r.read(5))

	for j := 0; j < f.partitions; j++ {
		c := int(r.read(4))
		if c < 0 {
			return nil, false
		}

		f.partitionClass[j] = c
		maxclass = max(maxclass, c)
	}

	for j := 0; j < maxclass+1; j++ {
		f.classDim[j] = int(r.read(3)) + 1
		f.classSubs[j] = int(r.read(2))

		if f.classSubs[j] < 0 {
			return nil, false
		}

		if f.classSubs[j] != 0 {
			f.classBook[j] = int(r.read(8))
		}

		if f.classBook[j] < 0 || f.classBook[j] >= len(s.static) {
			return nil, false
		}

		for k := 0; k < 1<<f.classSubs[j]; k++ {
			f.classSubbook[j][k] = int(r.read(8)) - 1
			if f.classSubbook[j][k] < -1 || f.classSubbook[j][k] >= len(s.static) {
				return nil, false
			}
		}
	}

	f.mult = int(r.read(2)) + 1

	rangebits := int(r.read(4))
	if rangebits < 0 {
		return nil, false
	}

	count, k := 0, 0

	for j := 0; j < f.partitions; j++ {
		count += f.classDim[f.partitionClass[j]]
		if count > 63 {
			return nil, false
		}

		for ; k < count; k++ {
			t := int(r.read(rangebits))
			if t < 0 || t >= 1<<rangebits {
				return nil, false
			}

			f.postlist[k+2] = t
		}
	}

	f.postlist[1] = 1 << rangebits
	f.posts = count + 2

	sorted := slices.Clone(f.postlist[:f.posts])
	slices.Sort(sorted)

	for j := 1; j < len(sorted); j++ {
		if sorted[j-1] == sorted[j] {
			return nil, false
		}
	}

	f.look()

	return f, true
}

func (f *floor1Info) look() {
	n := f.posts
	f.n = f.postlist[1]

	order := make([]int, n)
	for i := range order {
		order[i] = i
	}

	slices.SortStableFunc(order, func(a, b int) int { return f.postlist[a] - f.postlist[b] })

	for i := range n {
		f.forward[i] = order[i]
		f.sortedIndex[i] = f.postlist[order[i]]
	}

	f.quantQ = [5]int{0, 256, 128, 86, 64}[f.mult]
	f.quantQBits = ilog(uint32(f.quantQ - 1))

	for i := 0; i < n-2; i++ {
		lo, hi := 0, 1
		lx, hx := 0, f.n
		current := f.postlist[i+2]

		for j := 0; j < i+2; j++ {
			x := f.postlist[j]
			if x > lx && x < current {
				lo, lx = j, x
			}

			if x < hx && x > current {
				hi, hx = j, x
			}
		}

		f.loNeighbor[i] = lo
		f.hiNeighbor[i] = hi
	}
}

func (s *setup) unpackResidue(r *bitReader) (*residueInfo, bool) {
	res := &residueInfo{
		begin:      int(r.read(24)),
		end:        int(r.read(24)),
		grouping:   int(r.read(24)) + 1,
		partitions: int(r.read(6)) + 1,
		groupbook:  int(r.read(8)),
	}

	if res.groupbook < 0 {
		return nil, false
	}

	acc := 0

	for j := 0; j < res.partitions; j++ {
		cascade := int(r.read(3))

		cflag := r.read(1)
		if cflag < 0 {
			return nil, false
		}

		if cflag != 0 {
			c := int(r.read(5))
			if c < 0 {
				return nil, false
			}

			cascade |= c << 3
		}

		res.secondstages[j] = cascade
		acc += popcount(cascade)
	}

	for j := range acc {
		b := int(r.read(8))
		if b < 0 {
			return nil, false
		}

		res.booklist[j] = b
	}

	if res.groupbook >= len(s.static) {
		return nil, false
	}

	for j := range acc {
		if res.booklist[j] >= len(s.static) || s.static[res.booklist[j]].maptype == 0 {
			return nil, false
		}
	}

	entries := s.static[res.groupbook].entries
	dim := s.static[res.groupbook].dim

	if dim < 1 {
		return nil, false
	}

	partvals := 1
	for ; dim > 0; dim-- {
		partvals *= res.partitions
		if partvals > entries {
			return nil, false
		}
	}

	res.partvals = partvals

	return res, true
}

func popcount(v int) int {
	n := 0
	for ; v != 0; v >>= 1 {
		n += v & 1
	}

	return n
}

func (s *setup) unpackMapping(r *bitReader, channels int) (*mapping, bool) {
	m := &mapping{chmux: make([]int, channels)}

	b := r.read(1)
	if b < 0 {
		return nil, false
	}

	m.submaps = 1

	if b != 0 {
		m.submaps = int(r.read(4)) + 1
		if m.submaps <= 0 {
			return nil, false
		}
	}

	if b = r.read(1); b < 0 {
		return nil, false
	}

	if b != 0 {
		m.couplingSteps = int(r.read(8)) + 1
		if m.couplingSteps <= 0 {
			return nil, false
		}

		bits := ilog(uint32(channels - 1))

		for i := range m.couplingSteps {
			mag, ang := int(r.read(bits)), int(r.read(bits))
			m.couplingMag[i], m.couplingAng[i] = mag, ang

			if mag < 0 || ang < 0 || mag == ang || mag >= channels || ang >= channels {
				return nil, false
			}
		}
	}

	if r.read(2) != 0 {
		return nil, false
	}

	if m.submaps > 1 {
		for i := range channels {
			m.chmux[i] = int(r.read(4))
			if m.chmux[i] >= m.submaps || m.chmux[i] < 0 {
				return nil, false
			}
		}
	}

	for i := range m.submaps {
		r.read(8)

		m.floorsub[i] = int(r.read(8))
		if m.floorsub[i] >= len(s.floors) || m.floorsub[i] < 0 {
			return nil, false
		}

		m.residuesub[i] = int(r.read(8))
		if m.residuesub[i] >= len(s.residues) || m.residuesub[i] < 0 {
			return nil, false
		}
	}

	return m, true
}

func (s *setup) init() bool {
	s.books = make([]*codebook, len(s.static))

	for i, sb := range s.static {
		b, ok := newDecodeBook(sb)
		if !ok {
			return false
		}

		s.books[i] = b
	}

	for i := range s.residues {
		s.residues[i].look(s)
	}

	return true
}

func (res *residueInfo) look(s *setup) {
	dim := s.books[res.groupbook].dim
	acc := 0

	res.partbooks = make([][]*codebook, res.partitions)

	for j := 0; j < res.partitions; j++ {
		stages := ilog(uint32(res.secondstages[j]))
		if stages == 0 {
			continue
		}

		res.stages = max(res.stages, stages)
		res.partbooks[j] = make([]*codebook, stages)

		for k := range stages {
			if res.secondstages[j]&(1<<k) != 0 {
				res.partbooks[j][k] = s.books[res.booklist[acc]]
				acc++
			}
		}
	}

	res.mults = make([]int, dim)

	mult := 1
	for k := dim - 1; k >= 0; k-- {
		res.mults[k] = mult
		mult *= res.partitions
	}
}

// ParseHeaders checks the three header packets of a stream and returns its parameters.
func ParseHeaders(id, comment, setup []byte) (*Info, error) {
	info := &Info{}

	if err := parseIdentification(info, id); err != nil {
		return nil, err
	}

	if err := parseComment(info, comment); err != nil {
		return nil, err
	}

	if _, err := parseSetup(info, setup); err != nil {
		return nil, err
	}

	return info, nil
}

// SplitHeaders splits Xiph-laced codec private data, as Matroska and WebM carry it, into the three header packets.
func SplitHeaders(private []byte) ([3][]byte, error) {
	var h [3][]byte

	if len(private) < 1 || private[0] != 2 {
		return h, errInvalidf("codec private data is not three Xiph-laced packets")
	}

	at := 1

	var sizes [2]int

	for i := range sizes {
		for {
			if at >= len(private) {
				return h, errInvalidf("codec private data is short")
			}

			b := int(private[at])
			at++
			sizes[i] += b

			if b < 255 {
				break
			}
		}
	}

	if sizes[0]+sizes[1] > len(private)-at {
		return h, errInvalidf("codec private data is short")
	}

	h[0] = private[at : at+sizes[0]]
	h[1] = private[at+sizes[0] : at+sizes[0]+sizes[1]]
	h[2] = private[at+sizes[0]+sizes[1]:]

	return h, nil
}
