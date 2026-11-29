package vorbis

import (
	"math"
	"math/bits"
	"slices"
)

type staticBook struct {
	dim, entries int
	lengths      []int8
	maptype      int
	qMin, qDelta int64
	qQuant       int
	qSequencep   int
	quantlist    []int64
}

type codebook struct {
	dim, entries, used int
	codelist           []uint32
	valuelist          []float32
	decIndex           []int32
	decLengths         []int8
	maxLength          int
	firstBits          int
	firstTable         []uint32
}

func unpackStaticBook(r *bitReader) (*staticBook, bool) {
	s := &staticBook{}

	if r.read(24) != 0x564342 {
		return nil, false
	}

	s.dim = int(r.read(16))
	s.entries = int(r.read(24))

	if s.entries == -1 {
		return nil, false
	}

	if ilog(uint32(s.dim))+ilog(uint32(s.entries)) > 24 {
		return nil, false
	}

	switch r.read(1) {
	case 0:
		unused := r.read(1)

		per := 5
		if unused != 0 {
			per = 1
		}

		if (s.entries*per+7)>>3 > len(r.b)-r.bytes() {
			return nil, false
		}

		s.lengths = make([]int8, s.entries)

		for i := range s.entries {
			if unused != 0 && r.read(1) == 0 {
				continue
			}

			num := r.read(5)
			if num == -1 {
				return nil, false
			}

			s.lengths[i] = int8(num + 1)
		}
	case 1:
		length := int(r.read(5)) + 1
		if length == 0 {
			return nil, false
		}

		s.lengths = make([]int8, s.entries)

		for i := 0; i < s.entries; {
			num := int(r.read(ilog(uint32(s.entries - i))))
			if num == -1 {
				return nil, false
			}

			if length > 32 || num > s.entries-i || (num > 0 && (num-1)>>(length-1) > 1) {
				return nil, false
			}

			for range num {
				s.lengths[i] = int8(length)
				i++
			}

			length++
		}
	default:
		return nil, false
	}

	s.maptype = int(r.read(4))

	switch s.maptype {
	case 0:
	case 1, 2:
		s.qMin = r.read(32)
		s.qDelta = r.read(32)
		s.qQuant = int(r.read(4)) + 1
		s.qSequencep = int(r.read(1))

		if s.qSequencep == -1 {
			return nil, false
		}

		quantvals := 0

		switch s.maptype {
		case 1:
			if s.dim != 0 {
				quantvals = s.maptype1Quantvals()
			}
		case 2:
			quantvals = s.entries * s.dim
		}

		if (quantvals*s.qQuant+7)>>3 > len(r.b)-r.bytes() {
			return nil, false
		}

		s.quantlist = make([]int64, quantvals)
		for i := range s.quantlist {
			s.quantlist[i] = r.read(s.qQuant)
		}

		if quantvals > 0 && s.quantlist[quantvals-1] == -1 {
			return nil, false
		}
	default:
		return nil, false
	}

	return s, true
}

func (s *staticBook) maptype1Quantvals() int {
	if s.entries < 1 {
		return 0
	}

	entries := int64(s.entries)

	vals := int64(math.Floor(math.Pow(float64(float32(s.entries)), float64(float32(1)/float32(s.dim)))))
	if vals < 1 {
		vals = 1
	}

	for {
		var acc, acc1 int64 = 1, 1

		i := 0
		for ; i < s.dim; i++ {
			if entries/vals < acc {
				break
			}

			acc *= vals

			if math.MaxInt64/(vals+1) < acc1 {
				acc1 = math.MaxInt64
			} else {
				acc1 *= vals + 1
			}
		}

		if i >= s.dim && acc <= entries && acc1 > entries {
			return int(vals)
		}

		if i < s.dim || acc > entries {
			vals--
		} else {
			vals++
		}
	}
}

func float32Unpack(val int64) float32 {
	mant := float64(val & 0x1fffff)
	exp := int((val & 0x7fe00000) >> 21)

	if val&0x80000000 != 0 {
		mant = -mant
	}

	exp = exp - 20 - 768
	exp = min(max(exp, -63), 63)

	return float32(math.Ldexp(mant, exp))
}

func makeWords(l []int8, sparse int) []uint32 {
	n := len(l)

	size := n
	if sparse != 0 {
		size = sparse
	}

	r := make([]uint32, size)

	var marker [33]uint32

	count := 0

	for i := range n {
		length := int(l[i])
		if length <= 0 {
			if sparse == 0 {
				count++
			}

			continue
		}

		entry := marker[length]

		if length < 32 && entry>>length != 0 {
			return nil
		}

		r[count] = entry
		count++

		for j := length; j > 0; j-- {
			if marker[j]&1 != 0 {
				if j == 1 {
					marker[1]++
				} else {
					marker[j] = marker[j-1] << 1
				}

				break
			}

			marker[j]++
		}

		for j := length + 1; j < 33; j++ {
			if marker[j]>>1 != entry {
				break
			}

			entry = marker[j]
			marker[j] = marker[j-1] << 1
		}
	}

	if !(count == 1 && marker[2] == 2) {
		for i := 1; i < 33; i++ {
			if marker[i]&(0xffffffff>>(32-i)) != 0 {
				return nil
			}
		}
	}

	count = 0

	for i := range n {
		if sparse != 0 && l[i] <= 0 {
			continue
		}

		var temp uint32

		for j := 0; j < int(l[i]); j++ {
			temp = temp<<1 | (r[count]>>j)&1
		}

		r[count] = temp
		count++
	}

	return r
}

func (s *staticBook) unquantize(n int, sparse []int) []float32 {
	if s.maptype != 1 && s.maptype != 2 {
		return nil
	}

	mindel := float32Unpack(s.qMin)
	delta := float32Unpack(s.qDelta)
	r := make([]float32, n*s.dim)

	quant := func(q int64, last float32) float32 {
		v := math.Abs(float64(float32(q)))

		return float32(float64(v*float64(delta)) + float64(mindel) + float64(last))
	}

	count := 0

	switch s.maptype {
	case 1:
		quantvals := s.maptype1Quantvals()

		for j := range s.entries {
			if sparse != nil && s.lengths[j] == 0 {
				continue
			}

			at := count
			if sparse != nil {
				at = sparse[count]
			}

			var last float32

			indexdiv := 1

			for k := range s.dim {
				v := quant(s.quantlist[(j/indexdiv)%quantvals], last)
				if s.qSequencep != 0 {
					last = v
				}

				r[at*s.dim+k] = v
				indexdiv *= quantvals
			}

			count++
		}
	case 2:
		for j := range s.entries {
			if sparse != nil && s.lengths[j] == 0 {
				continue
			}

			at := count
			if sparse != nil {
				at = sparse[count]
			}

			var last float32

			for k := range s.dim {
				v := quant(s.quantlist[j*s.dim+k], last)
				if s.qSequencep != 0 {
					last = v
				}

				r[at*s.dim+k] = v
			}

			count++
		}
	}

	return r
}

func newDecodeBook(s *staticBook) (*codebook, bool) {
	c := &codebook{entries: s.entries, dim: s.dim}

	n := 0
	for _, l := range s.lengths {
		if l > 0 {
			n++
		}
	}

	c.used = n

	if n == 0 {
		return c, true
	}

	codes := makeWords(s.lengths, n)
	if codes == nil {
		return nil, false
	}

	keys := make([]uint64, n)
	for i := range codes {
		codes[i] = bits.Reverse32(codes[i])
		keys[i] = uint64(codes[i])<<32 | uint64(i)
	}

	slices.Sort(keys)

	sortindex := make([]int, n)
	for i, k := range keys {
		sortindex[uint32(k)] = i
	}

	c.codelist = make([]uint32, n)
	for i := range n {
		c.codelist[sortindex[i]] = codes[i]
	}

	c.valuelist = s.unquantize(n, sortindex)
	c.decIndex = make([]int32, n)
	c.decLengths = make([]int8, n)

	k := 0
	for i, l := range s.lengths {
		if l > 0 {
			c.decIndex[sortindex[k]] = int32(i)
			c.decLengths[sortindex[k]] = l
			c.maxLength = max(c.maxLength, int(l))
			k++
		}
	}

	if n == 1 && c.maxLength == 1 {
		c.firstBits = 1
		c.firstTable = []uint32{1, 1}

		return c, true
	}

	c.firstBits = min(max(ilog(uint32(c.used))-4, 5), 8)
	tabn := 1 << c.firstBits
	c.firstTable = make([]uint32, tabn)

	for i := range n {
		if l := int(c.decLengths[i]); l <= c.firstBits {
			orig := bits.Reverse32(c.codelist[i])
			for j := 0; j < 1<<(c.firstBits-l); j++ {
				c.firstTable[orig|uint32(j)<<l] = uint32(i + 1)
			}
		}
	}

	mask := uint32(0xfffffffe) << (31 - c.firstBits)
	lo, hi := 0, 0

	for i := range tabn {
		word := uint32(i) << (32 - c.firstBits)
		if c.firstTable[bits.Reverse32(word)] != 0 {
			continue
		}

		for lo+1 < n && c.codelist[lo+1] <= word {
			lo++
		}

		for hi < n && word >= c.codelist[hi]&mask {
			hi++
		}

		loval := min(uint32(lo), 0x7fff)
		hival := min(uint32(n-hi), 0x7fff)
		c.firstTable[bits.Reverse32(word)] = 0x80000000 | loval<<15 | hival
	}

	return c, true
}

func (c *codebook) decodePacked(r *bitReader) int {
	read := c.maxLength

	var lo, hi int

	if lok := r.look(c.firstBits); lok >= 0 {
		entry := c.firstTable[lok]
		if entry&0x80000000 == 0 {
			r.adv(int(c.decLengths[entry-1]))

			return int(entry - 1)
		}

		lo = int(entry>>15) & 0x7fff
		hi = c.used - int(entry&0x7fff)
	} else {
		hi = c.used
	}

	lok := r.look(read)
	for lok < 0 && read > 1 {
		read--
		lok = r.look(read)
	}

	if lok < 0 {
		return -1
	}

	test := bits.Reverse32(uint32(lok))

	for hi-lo > 1 {
		p := (hi - lo) >> 1
		if c.codelist[lo+p] > test {
			hi -= p
		} else {
			lo += p
		}
	}

	if int(c.decLengths[lo]) <= read {
		r.adv(int(c.decLengths[lo]))

		return lo
	}

	r.adv(read)

	return -1
}

func (c *codebook) decode(r *bitReader) int {
	if c.used > 0 {
		if e := c.decodePacked(r); e >= 0 {
			return int(c.decIndex[e])
		}
	}

	return -1
}

func (c *codebook) decodevsAdd(a []float32, r *bitReader, n int, scratch []int) bool {
	if c.used == 0 {
		return true
	}

	step := n / c.dim
	entries := scratch[:step]

	for i := range entries {
		e := c.decodePacked(r)
		if e == -1 {
			return false
		}

		entries[i] = e * c.dim
	}

	for i, o := 0, 0; i < c.dim; i, o = i+1, o+step {
		for j := 0; o+j < n && j < step; j++ {
			a[o+j] += c.valuelist[entries[j]+i]
		}
	}

	return true
}

func (c *codebook) decodevAdd(a []float32, r *bitReader, n int) bool {
	if c.used == 0 {
		return true
	}

	for i := 0; i < n; {
		e := c.decodePacked(r)
		if e == -1 {
			return false
		}

		t := c.valuelist[e*c.dim:]
		for j := 0; i < n && j < c.dim; j++ {
			a[i] += t[j]
			i++
		}
	}

	return true
}

func (c *codebook) decodevSet(a []float32, r *bitReader, n int) bool {
	if c.used == 0 {
		clear(a[:n])

		return true
	}

	for i := 0; i < n; {
		e := c.decodePacked(r)
		if e == -1 {
			return false
		}

		t := c.valuelist[e*c.dim:]
		for j := 0; i < n && j < c.dim; j++ {
			a[i] = t[j]
			i++
		}
	}

	return true
}

func (c *codebook) decodevvAdd(a [][]float32, offset, ch int, r *bitReader, n int) bool {
	if c.used == 0 {
		return true
	}

	m := (offset + n) / ch
	dim := c.dim

	switch {
	case ch == 2 && dim%2 == 0:
		a0, a1 := a[0][:m], a[1][:m]

		for i := offset / 2; i < m; {
			e := c.decodePacked(r)
			if e == -1 {
				return false
			}

			t := c.valuelist[e*dim : e*dim+dim]

			for j := 0; j < dim && i < m; j += 2 {
				a0[i] += t[j]
				a1[i] += t[j+1]
				i++
			}
		}

		return true
	case ch == 1:
		a0 := a[0][:m]

		for i := offset; i < m; {
			e := c.decodePacked(r)
			if e == -1 {
				return false
			}

			t := c.valuelist[e*dim : e*dim+dim]

			for j := 0; j < dim && i < m; j++ {
				a0[i] += t[j]
				i++
			}
		}

		return true
	}

	return c.decodevvAddFrom(a, offset/ch, ch, r, m)
}

func (c *codebook) decodevvAddFrom(a [][]float32, i, ch int, r *bitReader, m int) bool {
	chptr := 0

	for i < m {
		e := c.decodePacked(r)
		if e == -1 {
			return false
		}

		t := c.valuelist[e*c.dim:]
		for j := 0; i < m && j < c.dim; j++ {
			a[chptr][i] += t[j]
			chptr++

			if chptr == ch {
				chptr = 0
				i++
			}
		}
	}

	return true
}
