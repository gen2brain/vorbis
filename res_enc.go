package vorbis

type resEnc struct {
	r         *encResidue
	phrase    *encBook
	partbooks [][]*encBook
	stages    int
}

func newResEnc(r *encResidue, books []*encBook) *resEnc {
	e := &resEnc{r: r, phrase: books[r.groupbook], partbooks: make([][]*encBook, r.partitions)}
	acc := 0

	for j := 0; j < r.partitions; j++ {
		stages := ilog(uint32(r.secondstages[j]))
		if stages == 0 {
			continue
		}

		e.stages = max(e.stages, stages)
		e.partbooks[j] = make([]*encBook, stages)

		for k := range stages {
			if r.secondstages[j]&(1<<k) != 0 {
				e.partbooks[j][k] = books[r.booklist[acc]]
				acc++
			}
		}
	}

	return e
}

func (b *encBook) besterror(a []int) int {
	dim := b.s.dim
	minval := b.minval
	del := b.delta
	qv := b.quantvals
	ze := qv >> 1
	index := 0

	var p [8]int

	for i, o := 0, dim; i < dim; i++ {
		o--

		var v int
		if del != 1 {
			v = (a[o] - minval + (del >> 1)) / del
		} else {
			v = a[o] - minval
		}

		m := (v - ze) << 1
		if v < ze {
			m = ((ze - v) << 1) - 1
		}

		index = index*qv + min(max(m, 0), qv-1)
		p[o] = v*del + minval
	}

	if b.s.lengths[index] <= 0 {
		var e [8]int

		best := -1
		maxval := b.minval + b.delta*(b.quantvals-1)

		for i := 0; i < b.s.entries; i++ {
			if b.s.lengths[i] > 0 {
				this := 0
				for j := 0; j < dim; j++ {
					v := e[j] - a[j]
					this += v * v
				}

				if best == -1 || this < best {
					p = e
					best = this
					index = i
				}
			}

			j := 0
			for e[j] >= maxval {
				e[j] = 0
				j++
			}

			if e[j] >= 0 {
				e[j] += b.delta
			}

			e[j] = -e[j]
		}
	}

	if index > -1 {
		for i := 0; i < dim; i++ {
			a[i] -= p[i]
		}
	}

	return index
}

func (b *encBook) encodePart(w *bitWriter, vec []int, n int) {
	dim := b.s.dim

	for i := 0; i < n/dim; i++ {
		b.encode(b.besterror(vec[i*dim:]), w)
	}
}

func (e *resEnc) class01(in [][]int) [][]int {
	r := e.r
	spp := r.grouping
	n := r.end - r.begin
	partvals := n / spp
	scale := float32(100. / float64(spp))

	partword := make([][]int, len(in))
	for i := range partword {
		partword[i] = make([]int, partvals)
	}

	for i := 0; i < partvals; i++ {
		offset := i*spp + r.begin

		for j := range in {
			mx, ent := 0, 0

			for k := 0; k < spp; k++ {
				v := abs(in[j][offset+k])
				if v > mx {
					mx = v
				}

				ent += v
			}

			ent = cInt(float64(float32(ent) * scale))

			k := 0
			for ; k < r.partitions-1; k++ {
				if mx <= r.classmetric1[k] && (r.classmetric2[k] < 0 || ent < r.classmetric2[k]) {
					break
				}
			}

			partword[j][i] = k
		}
	}

	return partword
}

func (e *resEnc) class2(in [][]int) [][]int {
	r := e.r
	ch := len(in)
	spp := r.grouping
	n := r.end - r.begin
	partvals := n / spp
	partword := [][]int{make([]int, partvals)}

	l := r.begin / ch

	for i := 0; i < partvals; i++ {
		magmax, angmax := 0, 0

		for j := 0; j < spp; j += ch {
			if v := abs(in[0][l]); v > magmax {
				magmax = v
			}

			for k := 1; k < ch; k++ {
				if v := abs(in[k][l]); v > angmax {
					angmax = v
				}
			}

			l++
		}

		j := 0
		for ; j < r.partitions-1; j++ {
			if magmax <= r.classmetric1[j] && angmax <= r.classmetric2[j] {
				break
			}
		}

		partword[0][i] = j
	}

	return partword
}

func (e *resEnc) forward01(w *bitWriter, in [][]int, partword [][]int) {
	r := e.r
	spp := r.grouping
	ppw := e.phrase.s.dim
	n := r.end - r.begin
	partvals := n / spp

	for s := 0; s < e.stages; s++ {
		for i := 0; i < partvals; {
			if s == 0 {
				for j := range in {
					val := partword[j][i]

					for k := 1; k < ppw; k++ {
						val *= r.partitions
						if i+k < partvals {
							val += partword[j][i+k]
						}
					}

					if val < e.phrase.s.entries {
						e.phrase.encode(val, w)
					}
				}
			}

			for k := 0; k < ppw && i < partvals; k, i = k+1, i+1 {
				offset := i*spp + r.begin

				for j := range in {
					pw := partword[j][i]

					if r.secondstages[pw]&(1<<s) != 0 {
						if b := e.partbooks[pw][s]; b != nil {
							b.encodePart(w, in[j][offset:], spp)
						}
					}
				}
			}
		}
	}
}

func (e *resEnc) class(in [][]int, nonzero []bool) [][]int {
	if e.r.typ == 2 {
		for _, z := range nonzero {
			if z {
				return e.class2(in)
			}
		}

		return nil
	}

	used := 0

	for i := range in {
		if nonzero[i] {
			in[used] = in[i]
			used++
		}
	}

	if used == 0 {
		return nil
	}

	return e.class01(in[:used])
}

func (e *resEnc) forward(w *bitWriter, in [][]int, nonzero []bool, partword [][]int, n int, work []int) {
	if e.r.typ == 2 {
		ch := len(in)
		work = work[:ch*n]
		used := false

		for i, pcm := range in {
			used = used || nonzero[i]

			for j, k := 0, i; j < n; j, k = j+1, k+ch {
				work[k] = pcm[j]
			}
		}

		if used {
			e.forward01(w, [][]int{work}, partword)
		}

		return
	}

	used := 0

	for i := range in {
		if nonzero[i] {
			in[used] = in[i]
			used++
		}
	}

	if used > 0 {
		e.forward01(w, in[:used], partword)
	}
}
