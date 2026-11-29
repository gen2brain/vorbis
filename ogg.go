package vorbis

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

var crcTable = func() (t [256]uint32) {
	for i := range t {
		r := uint32(i) << 24
		for range 8 {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04c11db7
			} else {
				r <<= 1
			}
		}

		t[i] = r
	}

	return t
}()

func crc32(crc uint32, b []byte) uint32 {
	for _, c := range b {
		crc = crc<<8 ^ crcTable[byte(crc>>24)^c]
	}

	return crc
}

type page struct {
	flags   byte
	granule int64
	serial  uint32
	seq     uint32
	lacing  []byte
	body    []byte
}

type pageReader struct {
	r      *bufio.Reader
	body   []byte
	lacing [255]byte
	offset int64
}

func newPageReader(r io.Reader) *pageReader {
	return &pageReader{r: bufio.NewReaderSize(r, 1<<17)}
}

func (p *pageReader) next(pg *page) error {
	for {
		if err := p.sync(); err != nil {
			return err
		}

		h, err := p.r.Peek(27)
		if err != nil {
			return eofOrUnexpected(err)
		}

		n := int(h[26])

		full, err := p.r.Peek(27 + n)
		if err != nil {
			return eofOrUnexpected(err)
		}

		size := 0
		for _, l := range full[27:] {
			size += int(l)
		}

		full, err = p.r.Peek(27 + n + size)
		if err != nil {
			return eofOrUnexpected(err)
		}

		want := binary.LittleEndian.Uint32(full[22:])
		crc := crc32(0, full[:22])
		crc = crc32(crc, []byte{0, 0, 0, 0})
		crc = crc32(crc, full[26:])

		if full[4] != 0 || crc != want {
			p.r.Discard(1)
			p.offset++

			continue
		}

		if cap(p.body) < size {
			p.body = make([]byte, size)
		}

		*pg = page{
			flags:   full[5],
			granule: int64(binary.LittleEndian.Uint64(full[6:])),
			serial:  binary.LittleEndian.Uint32(full[14:]),
			seq:     binary.LittleEndian.Uint32(full[18:]),
			lacing:  p.lacing[:n],
			body:    p.body[:size],
		}

		copy(pg.lacing, full[27:27+n])
		copy(pg.body, full[27+n:])

		p.r.Discard(27 + n + size)
		p.offset += int64(27 + n + size)

		return nil
	}
}

func (p *pageReader) sync() error {
	for {
		b, err := p.r.Peek(4)
		if len(b) < 4 {
			if err == nil || err == io.EOF {
				return io.EOF
			}

			return err
		}

		if bytes.Equal(b, []byte("OggS")) {
			return nil
		}

		i := bytes.IndexByte(b[1:], 'O')
		if i < 0 {
			i = 3
		}

		p.r.Discard(i + 1)
		p.offset += int64(i + 1)
	}
}

func eofOrUnexpected(err error) error {
	if errors.Is(err, bufio.ErrBufferFull) {
		return io.ErrUnexpectedEOF
	}

	return err
}

type packet struct {
	data    []byte
	granule int64
	no      int64
	bos     bool
	eos     bool
}

type stream struct {
	serial  uint32
	seq     uint32
	started bool
	partial []byte
	pending bool
	packets []packet
	no      int64
}

func (s *stream) add(pg *page) {
	skip := false

	if s.started && pg.seq != s.seq+1 {
		s.partial, s.pending = nil, false
		s.no++
	}

	if pg.flags&1 != 0 {
		skip = !s.pending
	} else {
		s.partial, s.pending = nil, false
	}

	s.started = true
	s.seq = pg.seq

	start, at := 0, 0
	end := len(pg.lacing) - 1

	for i, l := range pg.lacing {
		at += int(l)

		if l == 255 {
			if i == end && !skip {
				s.partial = append(s.partial, pg.body[start:at]...)
				s.pending = true
			}

			continue
		}

		if skip {
			skip = false
			start = at

			continue
		}

		pk := packet{data: append(s.partial, pg.body[start:at]...), granule: -1, no: s.no}
		pk.bos = pg.flags&2 != 0 && s.no == 0
		s.partial, s.pending = nil, false
		s.no++
		start = at

		if i == end {
			pk.granule = pg.granule
			pk.eos = pg.flags&4 != 0
		}

		s.packets = append(s.packets, pk)
	}
}

type pageWriter struct {
	serial  uint32
	pageno  uint32
	bos     bool
	eos     bool
	lacing  []uint16
	granule []int64
	body    []byte
	page    []byte
}

func (p *pageWriter) packetIn(data []byte, granule int64, eos bool) {
	n := len(data)/255 + 1

	p.body = append(p.body, data...)

	for range n - 1 {
		p.lacing = append(p.lacing, 255)
		p.granule = append(p.granule, -1)
	}

	p.lacing = append(p.lacing, uint16(len(data)%255))
	p.granule = append(p.granule, granule)
	p.lacing[len(p.lacing)-n] |= 0x100

	if eos {
		p.eos = true
	}
}

func (p *pageWriter) pageOut() []byte {
	return p.out(p.eos && len(p.lacing) > 0 || len(p.lacing) > 0 && !p.bos)
}

func (p *pageWriter) flush() []byte {
	return p.out(true)
}

func (p *pageWriter) out(force bool) []byte {
	maxvals := min(len(p.lacing), 255)
	if maxvals == 0 {
		return nil
	}

	vals := 0
	granule := int64(-1)

	if !p.bos {
		granule = 0

		for ; vals < maxvals; vals++ {
			if p.lacing[vals]&0xff < 255 {
				vals++

				break
			}
		}
	} else {
		acc, done, justDone := 0, 0, 0

		for ; vals < maxvals; vals++ {
			if acc > 4096 && justDone >= 4 {
				force = true

				break
			}

			acc += int(p.lacing[vals] & 0xff)

			if p.lacing[vals]&0xff < 255 {
				granule = p.granule[vals]
				done++
				justDone = done
			} else {
				justDone = 0
			}
		}

		if vals == 255 {
			force = true
		}
	}

	if !force {
		return nil
	}

	var flags byte

	if p.lacing[0]&0x100 == 0 {
		flags |= 1
	}

	if !p.bos {
		flags |= 2
	}

	if p.eos && len(p.lacing) == vals {
		flags |= 4
	}

	p.bos = true

	h := append(p.page[:0], 'O', 'g', 'g', 'S', 0, flags)
	h = binary.LittleEndian.AppendUint64(h, uint64(granule))
	h = binary.LittleEndian.AppendUint32(h, p.serial)
	h = binary.LittleEndian.AppendUint32(h, p.pageno)
	h = append(h, 0, 0, 0, 0, byte(vals))
	p.pageno++

	bytes := 0

	for _, l := range p.lacing[:vals] {
		h = append(h, byte(l))
		bytes += int(l & 0xff)
	}

	h = append(h, p.body[:bytes]...)
	binary.LittleEndian.PutUint32(h[22:], crc32(0, h))

	p.body = p.body[:copy(p.body, p.body[bytes:])]
	p.lacing = p.lacing[:copy(p.lacing, p.lacing[vals:])]
	p.granule = p.granule[:copy(p.granule, p.granule[vals:])]
	p.page = h

	return h
}
