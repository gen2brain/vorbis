package vorbis

const vendor = "AO; aoTuV [20110424] (based on libvorbis 1.3.7)"

type bitWriter struct {
	b    []byte
	acc  uint64
	bits uint
}

func (w *bitWriter) write(v uint64, n int) {
	if n == 0 {
		return
	}

	v &= 1<<uint(n) - 1
	w.acc |= v << w.bits
	w.bits += uint(n)

	for w.bits >= 8 {
		w.b = append(w.b, byte(w.acc))
		w.acc >>= 8
		w.bits -= 8
	}
}

func (w *bitWriter) writeInt(v, n int) {
	w.write(uint64(int64(v)), n)
}

func (w *bitWriter) bytes() []byte {
	if w.bits > 0 {
		return append(w.b, byte(w.acc))
	}

	return w.b
}

func (w *bitWriter) truncate(bits int) {
	b := w.bytes()
	n := (bits + 7) >> 3
	keep := append([]byte(nil), b[:n]...)

	if r := bits & 7; r != 0 {
		keep[n-1] &= byte(1<<r - 1)
	}

	w.reset()
	w.b = append(w.b, keep[:bits>>3]...)

	if r := bits & 7; r != 0 {
		w.acc = uint64(keep[n-1])
		w.bits = uint(r)
	}
}

func (w *bitWriter) reset() {
	w.b = w.b[:0]
	w.acc = 0
	w.bits = 0
}

func (w *bitWriter) writeString(s string) {
	for i := 0; i < len(s); i++ {
		w.write(uint64(s[i]), 8)
	}
}

func (c *encSetup) packInfo() []byte {
	var w bitWriter

	w.write(1, 8)
	w.writeString("vorbis")
	w.write(0, 32)
	w.writeInt(c.channels, 8)
	w.writeInt(c.rate, 32)
	w.writeInt(c.bitrateUpper, 32)
	w.writeInt(c.bitrateNominal, 32)
	w.writeInt(c.bitrateLower, 32)
	w.writeInt(ilog(uint32(c.blocksizes[0]-1)), 4)
	w.writeInt(ilog(uint32(c.blocksizes[1]-1)), 4)
	w.write(1, 1)

	return w.bytes()
}

func packComment(comments []string) []byte {
	var w bitWriter

	w.write(3, 8)
	w.writeString("vorbis")
	w.writeInt(len(vendor), 32)
	w.writeString(vendor)
	w.writeInt(len(comments), 32)

	for _, c := range comments {
		w.writeInt(len(c), 32)
		w.writeString(c)
	}

	w.write(1, 1)

	return w.bytes()
}

func (b *staticBook) pack(w *bitWriter) {
	w.write(0x564342, 24)
	w.writeInt(b.dim, 16)
	w.writeInt(b.entries, 24)

	l := b.lengths

	i := 1
	for ; i < b.entries; i++ {
		if l[i-1] == 0 || l[i] < l[i-1] {
			break
		}
	}

	if i == b.entries {
		count := 0

		w.write(1, 1)
		w.writeInt(int(l[0])-1, 5)

		for i = 1; i < b.entries; i++ {
			if l[i] > l[i-1] {
				for j := l[i-1]; j < l[i]; j++ {
					w.writeInt(i-count, ilog(uint32(b.entries-count)))
					count = i
				}
			}
		}

		w.writeInt(i-count, ilog(uint32(b.entries-count)))
	} else {
		w.write(0, 1)

		unused := false
		for _, v := range l {
			if v == 0 {
				unused = true

				break
			}
		}

		if !unused {
			w.write(0, 1)

			for _, v := range l {
				w.writeInt(int(v)-1, 5)
			}
		} else {
			w.write(1, 1)

			for _, v := range l {
				if v == 0 {
					w.write(0, 1)
				} else {
					w.write(1, 1)
					w.writeInt(int(v)-1, 5)
				}
			}
		}
	}

	w.writeInt(b.maptype, 4)

	if b.maptype == 1 || b.maptype == 2 {
		w.write(uint64(b.qMin), 32)
		w.write(uint64(b.qDelta), 32)
		w.writeInt(b.qQuant-1, 4)
		w.writeInt(b.qSequencep, 1)

		n := b.entries * b.dim
		if b.maptype == 1 {
			n = b.maptype1Quantvals()
		}

		for _, q := range b.quantlist[:n] {
			if q < 0 {
				q = -q
			}

			w.write(uint64(q), b.qQuant)
		}
	}
}

func (f *floor1Template) pack(w *bitWriter) {
	maxposit := f.postlist[1]
	maxclass := -1

	w.writeInt(f.partitions, 5)

	for j := 0; j < f.partitions; j++ {
		w.writeInt(f.partitionClass[j], 4)
		maxclass = max(maxclass, f.partitionClass[j])
	}

	for j := 0; j < maxclass+1; j++ {
		w.writeInt(f.classDim[j]-1, 3)
		w.writeInt(f.classSubs[j], 2)

		if f.classSubs[j] != 0 {
			w.writeInt(f.classBook[j], 8)
		}

		for k := 0; k < 1<<f.classSubs[j]; k++ {
			w.writeInt(f.classSubbook[j][k]+1, 8)
		}
	}

	w.writeInt(f.mult-1, 2)

	rangebits := ilog(uint32(maxposit - 1))
	w.writeInt(rangebits, 4)

	for j, k, count := 0, 0, 0; j < f.partitions; j++ {
		count += f.classDim[f.partitionClass[j]]

		for ; k < count; k++ {
			w.writeInt(f.postlist[k+2], rangebits)
		}
	}
}

func (r *encResidue) pack(w *bitWriter) {
	w.writeInt(r.begin, 24)
	w.writeInt(r.end, 24)
	w.writeInt(r.grouping-1, 24)
	w.writeInt(r.partitions-1, 6)
	w.writeInt(r.groupbook, 8)

	acc := 0

	for j := 0; j < r.partitions; j++ {
		s := r.secondstages[j]

		if ilog(uint32(s)) > 3 {
			w.writeInt(s, 3)
			w.write(1, 1)
			w.writeInt(s>>3, 5)
		} else {
			w.writeInt(s, 4)
		}

		acc += popcount(s)
	}

	for j := range acc {
		w.writeInt(r.booklist[j], 8)
	}
}

func (c *encSetup) packMapping(w *bitWriter, m *mapping) {
	if m.submaps > 1 {
		w.write(1, 1)
		w.writeInt(m.submaps-1, 4)
	} else {
		w.write(0, 1)
	}

	if m.couplingSteps > 0 {
		w.write(1, 1)
		w.writeInt(m.couplingSteps-1, 8)

		bits := ilog(uint32(c.channels - 1))

		for i := 0; i < m.couplingSteps; i++ {
			w.writeInt(m.couplingMag[i], bits)
			w.writeInt(m.couplingAng[i], bits)
		}
	} else {
		w.write(0, 1)
	}

	w.write(0, 2)

	if m.submaps > 1 {
		for i := 0; i < c.channels; i++ {
			w.writeInt(m.chmux[i], 4)
		}
	}

	for i := 0; i < m.submaps; i++ {
		w.write(0, 8)
		w.writeInt(m.floorsub[i], 8)
		w.writeInt(m.residuesub[i], 8)
	}
}

func (c *encSetup) packBooks() []byte {
	var w bitWriter

	w.write(5, 8)
	w.writeString("vorbis")
	w.writeInt(len(c.books)-1, 8)

	for _, b := range c.books {
		b.pack(&w)
	}

	w.write(0, 6)
	w.write(0, 16)

	w.writeInt(len(c.floors)-1, 6)

	for i := range c.floors {
		w.write(1, 16)
		c.floors[i].pack(&w)
	}

	w.writeInt(len(c.residues)-1, 6)

	for i := range c.residues {
		w.writeInt(c.residues[i].typ, 16)
		c.residues[i].pack(&w)
	}

	w.writeInt(len(c.maps)-1, 6)

	for i := range c.maps {
		w.write(0, 16)
		c.packMapping(&w, &c.maps[i])
	}

	w.writeInt(len(c.modes)-1, 6)

	for _, m := range c.modes {
		w.writeInt(m.blockflag, 1)
		w.write(0, 16)
		w.write(0, 16)
		w.writeInt(m.mapping, 8)
	}

	w.write(1, 1)

	return w.bytes()
}
