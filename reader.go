package vorbis

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var errNotVorbis = errors.New("vorbis: not a Vorbis stream")

type pageEntry struct {
	off     int64
	granule int64
	ends    bool
}

type link struct {
	serial  uint32
	audio   int64
	begin   int64
	end     int64
	start   int64
	pages   []pageEntry
	headers [3][]byte
	dec     *Decoder
}

// Reader decodes an Ogg Vorbis stream to interleaved float32 samples.
type Reader struct {
	src  io.Reader
	seek io.ReadSeeker
	size int64

	pr  *pageReader
	st  *stream
	dec *Decoder

	info  *Info
	links []link
	cur   int

	pend   []float32
	pos    int64
	limit  int64
	length int64

	known   bool
	gpos    int64
	skipTo  int64
	pageBuf page
	done    bool
	err     error
}

// NewReader returns a Reader that decodes from r, seekable when r is an io.ReadSeeker.
func NewReader(r io.Reader) (*Reader, error) {
	m := &Reader{src: r, length: -1, limit: -1, skipTo: -1}

	if rs, ok := r.(io.ReadSeeker); ok {
		if size, err := rs.Seek(0, io.SeekEnd); err == nil {
			if _, err := rs.Seek(0, io.SeekStart); err == nil {
				m.seek, m.size = rs, size
			}
		}
	}

	if m.seek != nil {
		if err := m.index(); err != nil {
			return nil, err
		}

		if err := m.openLink(0); err != nil {
			return nil, err
		}

		m.known = true
		m.gpos = m.links[0].begin

		return m, nil
	}

	m.pr = newPageReader(r)

	l, err := m.nextLink(nil)
	if err != nil {
		return nil, err
	}

	m.links = append(m.links, l)
	m.cur = 0

	return m, nil
}

// Info is the identification and comment header of the current link.
func (m *Reader) Info() *Info { return m.info }

// Length is the stream length in samples per channel, or -1 when the source cannot seek.
func (m *Reader) Length() int64 { return m.length }

func (m *Reader) nextLink(first *page) (link, error) {
	var l link

	st := (*stream)(nil)
	got := 0

	for got < 3 {
		if first != nil {
			if first != &m.pageBuf {
				m.pageBuf = *first
			}

			first = nil
		} else if err := m.pr.next(&m.pageBuf); err != nil {
			if errors.Is(err, io.EOF) {
				if st == nil {
					return l, io.EOF
				}

				return l, errInvalidf("stream ends inside its headers")
			}

			return l, err
		}

		pg := &m.pageBuf

		if st == nil {
			if pg.flags&2 == 0 {
				continue
			}

			if len(pg.body) < 7 || pg.body[0] != 1 || string(pg.body[1:7]) != "vorbis" {
				continue
			}

			st = &stream{serial: pg.serial}
			l.serial = pg.serial
		}

		if pg.serial != st.serial {
			continue
		}

		st.add(pg)

		for _, pk := range st.packets {
			if got < 3 {
				l.headers[got] = pk.data
				got++
			}
		}

		st.packets = st.packets[:0]
	}

	d, err := NewDecoder(l.headers[0], l.headers[1], l.headers[2])
	if err != nil {
		return l, err
	}

	if m.info != nil && (d.info.Channels != m.info.Channels || d.info.SampleRate != m.info.SampleRate) {
		return l, fmt.Errorf("%w: a chained stream changes channels or sample rate", ErrUnsupported)
	}

	m.st = st
	m.dec = d
	m.info = d.info

	return l, nil
}

// Read decodes whole frames of interleaved samples into p and returns io.EOF at the end.
func (m *Reader) Read(p []float32) (int, error) {
	n := 0

	for n < len(p) {
		if len(m.pend) > 0 {
			ch := m.info.Channels

			k := copy(p[n:n+(len(p)-n)/ch*ch], m.pend)
			if k == 0 {
				break
			}

			m.pend = m.pend[k:]
			n += k
			m.pos += int64(k / ch)

			continue
		}

		if m.err != nil {
			break
		}

		if err := m.fill(); err != nil {
			m.err = err
		}
	}

	if n == 0 && m.err != nil {
		return 0, m.err
	}

	return n, nil
}

func (m *Reader) fill() error {
	for len(m.pend) == 0 || !m.known {
		if len(m.st.packets) == 0 {
			if err := m.pr.next(&m.pageBuf); err != nil {
				if errors.Is(err, io.ErrUnexpectedEOF) {
					return io.EOF
				}

				return err
			}

			pg := &m.pageBuf

			if pg.flags&2 != 0 {
				if err := m.chain(pg); err != nil {
					return err
				}

				continue
			}

			if pg.serial != m.st.serial {
				continue
			}

			m.st.add(pg)

			continue
		}

		pk := m.st.packets[0]
		m.st.packets = m.st.packets[1:]

		ch := m.info.Channels
		before := len(m.pend)

		if m.dec.synthesize(pk.data, pk.granule, pk.no, pk.eos) != nil {
			continue
		}

		m.pend = m.dec.appendPCM(m.pend)
		count := int64((len(m.pend) - before) / ch)

		if pk.granule != -1 && !m.known {
			m.known = true
			m.gpos = pk.granule
		} else if m.known {
			m.gpos += count
		}

		if !m.known {
			continue
		}

		l := &m.links[m.cur]

		if m.skipTo >= 0 {
			start := m.gpos - int64(len(m.pend)/ch)
			if m.gpos <= m.skipTo {
				m.pend = m.pend[:0]

				continue
			}

			if start < m.skipTo {
				m.pend = m.pend[(m.skipTo-start)*int64(ch):]
			}

			m.skipTo = -1
		}

		if l.end > 0 && m.gpos > l.end {
			over := m.gpos - l.end
			keep := max(int64(len(m.pend)/ch)-over, 0)
			m.pend = m.pend[:keep*int64(ch)]
			m.gpos = l.end
		}
	}

	return nil
}

func (m *Reader) chain(pg *page) error {
	if m.seek != nil {
		if m.cur+1 >= len(m.links) {
			return io.EOF
		}

		if err := m.openLink(m.cur + 1); err != nil {
			return err
		}

		m.known = true
		m.gpos = m.links[m.cur].begin

		return nil
	}

	l, err := m.nextLink(pg)
	if err != nil {
		return err
	}

	m.links = append(m.links, l)
	m.cur++
	m.known = false

	return nil
}

func (m *Reader) openLink(i int) error {
	l := &m.links[i]

	if _, err := m.seek.Seek(l.audio, io.SeekStart); err != nil {
		return err
	}

	d := l.dec
	d.Reset()

	if m.info != nil && (d.info.Channels != m.info.Channels || d.info.SampleRate != m.info.SampleRate) {
		return fmt.Errorf("%w: a chained stream changes channels or sample rate", ErrUnsupported)
	}

	m.dec = d
	m.info = d.info
	m.cur = i
	m.pr = newPageReader(m.seek)
	m.pr.offset = l.audio
	m.st = &stream{serial: l.serial, no: 3}
	m.pend = m.pend[:0]

	return nil
}

// Seek sets the position in samples per channel for the next Read, as io.Seeker does in bytes.
func (m *Reader) Seek(offset int64, whence int) (int64, error) {
	if m.seek == nil {
		return 0, errors.New("vorbis: Seek on a source that cannot seek")
	}

	switch whence {
	case io.SeekCurrent:
		offset += m.pos
	case io.SeekEnd:
		offset += m.length
	}

	if offset < 0 {
		return 0, errors.New("vorbis: negative position")
	}

	offset = min(offset, m.length)

	i := len(m.links) - 1
	for i > 0 && m.links[i].start > offset {
		i--
	}

	if err := m.openLink(i); err != nil {
		return 0, err
	}

	l := &m.links[i]
	target := l.begin + offset - l.start

	best := -1
	for k, p := range l.pages {
		if p.granule != -1 && p.ends && p.granule <= target {
			best = k
		}
	}

	if best >= 0 {
		if _, err := m.seek.Seek(l.pages[best].off, io.SeekStart); err != nil {
			return 0, err
		}

		m.pr = newPageReader(m.seek)
		m.st = &stream{serial: l.serial, no: 1 << 32}
		m.known = false
	} else {
		m.known = true
		m.gpos = l.begin
	}

	m.skipTo = target
	m.pos = offset
	m.err = nil

	if target <= l.begin {
		m.skipTo = -1
	}

	return offset, nil
}

func (m *Reader) index() error {
	rs := m.seek
	var head [27 + 255]byte

	group := map[uint32]int{}
	data := false

	for off := int64(0); off+27 <= m.size; {
		h := head[:27]
		if _, err := rs.Seek(off, io.SeekStart); err != nil {
			return err
		}

		if _, err := io.ReadFull(rs, h); err != nil {
			break
		}

		if string(h[:4]) != "OggS" || h[4] != 0 {
			next, err := m.resync(off + 1)
			if err != nil || next < 0 {
				break
			}

			off = next

			continue
		}

		n := int(h[26])
		lacing := head[27 : 27+n]

		if _, err := io.ReadFull(rs, lacing); err != nil {
			break
		}

		size := 0
		for _, l := range lacing {
			size += int(l)
		}

		end := off + 27 + int64(n) + int64(size)
		if end > m.size {
			break
		}

		flags := h[5]
		granule := int64(binary.LittleEndian.Uint64(h[6:]))
		serial := binary.LittleEndian.Uint32(h[14:])

		if flags&2 != 0 {
			if data {
				clear(group)
				data = false
			}

			group[serial] = len(m.links)
			m.links = append(m.links, link{serial: serial, audio: -1})
		} else {
			data = true
		}

		if i, ok := group[serial]; ok {
			ends := n > 0 && lacing[n-1] < 255
			m.links[i].pages = append(m.links[i].pages, pageEntry{off: off, granule: granule, ends: ends})
		}

		off = end
	}

	if len(m.links) == 0 {
		return errInvalidf("no Ogg Vorbis stream")
	}

	var total int64

	keep := m.links[:0]

	for i := range m.links {
		l := &m.links[i]

		if err := m.headers(l); err != nil {
			if !errors.Is(err, errNotVorbis) {
				return err
			}

			continue
		}

		l.start = total
		total += max(l.end-l.begin, 0)
		keep = append(keep, *l)
	}

	if len(keep) == 0 {
		return errInvalidf("no Vorbis stream")
	}

	m.links = keep
	m.length = total

	_, err := rs.Seek(0, io.SeekStart)

	return err
}

func (m *Reader) resync(from int64) (int64, error) {
	buf := make([]byte, 1<<16)

	for at := from; at < m.size; at += int64(len(buf)) - 3 {
		if _, err := m.seek.Seek(at, io.SeekStart); err != nil {
			return -1, err
		}

		n, _ := io.ReadFull(m.seek, buf)
		if n < 4 {
			return -1, nil
		}

		for i := 0; i+4 <= n; i++ {
			if string(buf[i:i+4]) == "OggS" {
				return at + int64(i), nil
			}
		}
	}

	return -1, nil
}

func (m *Reader) headers(l *link) error {
	if _, err := m.seek.Seek(l.pages[0].off, io.SeekStart); err != nil {
		return err
	}

	pr := newPageReader(m.seek)
	pr.offset = l.pages[0].off
	st := &stream{serial: l.serial}
	got := 0

	var pg page

	for got < 3 {
		if err := pr.next(&pg); err != nil {
			return errInvalidf("stream ends inside its headers")
		}

		if got == 0 && pg.serial == l.serial && (len(pg.body) < 7 || pg.body[0] != 1 || string(pg.body[1:7]) != "vorbis") {
			return errNotVorbis
		}

		if pg.serial != l.serial {
			continue
		}

		st.add(&pg)

		for _, pk := range st.packets {
			if got < 3 {
				l.headers[got] = pk.data
				got++
			}
		}

		st.packets = st.packets[:0]
	}

	d, err := NewDecoder(l.headers[0], l.headers[1], l.headers[2])
	if err != nil {
		return err
	}

	l.dec = d
	l.audio = pr.offset

	for len(l.pages) > 0 && l.pages[0].off < l.audio {
		l.pages = l.pages[1:]
	}

	for _, p := range l.pages {
		if p.granule != -1 {
			l.end = p.granule
		}
	}

	var (
		acc  int64
		last = -1
	)

	for {
		if err := pr.next(&pg); err != nil || pg.flags&2 != 0 {
			break
		}

		if pg.serial != l.serial {
			continue
		}

		st.add(&pg)

		for _, pk := range st.packets {
			if b := d.blocksize(pk.data); b >= 0 {
				if last != -1 {
					acc += int64((last + b) >> 2)
				}

				last = b
			}
		}

		st.packets = st.packets[:0]

		if pg.granule != -1 {
			acc = pg.granule - acc
			break
		}
	}

	l.begin = max(acc, 0)

	return nil
}

func (d *Decoder) blocksize(packet []byte) int {
	var r bitReader

	r.init(packet)

	if r.read(1) != 0 {
		return -1
	}

	md := int(r.read(d.modebits))
	if md == -1 || md >= len(d.setup.modes) {
		return -1
	}

	return d.info.blocksizes[d.setup.modes[md].blockflag]
}
