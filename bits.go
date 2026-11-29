package vorbis

type bitReader struct {
	b   []byte
	pos int
}

func (r *bitReader) init(b []byte) {
	r.b = b
	r.pos = 0
}

func (r *bitReader) fail() {
	r.pos = len(r.b)*8 + 1
}

func (r *bitReader) peek(n int) uint64 {
	i := r.pos >> 3
	var v uint64

	if i+5 <= len(r.b) {
		v = uint64(r.b[i]) | uint64(r.b[i+1])<<8 | uint64(r.b[i+2])<<16 | uint64(r.b[i+3])<<24 |
			uint64(r.b[i+4])<<32
	} else {
		for k := 0; k < 5 && i+k < len(r.b); k++ {
			v |= uint64(r.b[i+k]) << (8 * k)
		}
	}

	return (v >> (r.pos & 7)) & (1<<n - 1)
}

func (r *bitReader) look(n int) int64 {
	if n < 0 || n > 32 || r.pos+n > len(r.b)*8 {
		return -1
	}

	if n == 0 {
		return 0
	}

	return int64(r.peek(n))
}

func (r *bitReader) adv(n int) {
	if r.pos+n > len(r.b)*8 {
		r.fail()

		return
	}

	r.pos += n
}

func (r *bitReader) read(n int) int64 {
	if n < 0 || n > 32 || r.pos+n > len(r.b)*8 {
		r.fail()

		return -1
	}

	if n == 0 {
		return 0
	}

	v := r.peek(n)
	r.pos += n

	return int64(v)
}

func (r *bitReader) bytes() int {
	return (r.pos + 7) >> 3
}

func ilog(v uint32) int {
	n := 0
	for ; v != 0; v >>= 1 {
		n++
	}

	return n
}
