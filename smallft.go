package vorbis

import "math"

type drft struct {
	n    int
	wa   []float32
	ch   []float32
	ifac [32]int
}

func newDrft(n int) *drft {
	d := &drft{n: n, wa: make([]float32, n), ch: make([]float32, n)}

	if n == 1 {
		return d
	}

	ntryh := [4]int{4, 2, 3, 5}
	ifac := &d.ifac
	nl, nf, j, ntry := n, 0, -1, 0

	for {
		j++
		if j < 4 {
			ntry = ntryh[j]
		} else {
			ntry += 2
		}

		for {
			nq := nl / ntry
			if nl-ntry*nq != 0 {
				break
			}

			nf++
			ifac[nf+1] = ntry
			nl = nq

			if ntry == 2 && nf != 1 {
				for i := 1; i < nf; i++ {
					ib := nf - i + 1
					ifac[ib+1] = ifac[ib]
				}

				ifac[2] = 2
			}

			if nl == 1 {
				goto done
			}
		}
	}

done:
	ifac[0] = n
	ifac[1] = nf

	tpi := float32(6.28318530717958648)
	argh := tpi / float32(n)
	is := 0
	l1 := 1

	for k1 := 0; k1 < nf-1; k1++ {
		ip := ifac[k1+2]
		ld := 0
		l2 := l1 * ip
		ido := n / l2

		for j := 0; j < ip-1; j++ {
			ld += l1
			i := is
			argld := float32(ld) * argh
			fi := float32(0)

			for ii := 2; ii < ido; ii += 2 {
				fi += 1
				arg := fi * argld
				d.wa[i] = float32(math.Cos(float64(arg)))
				d.wa[i+1] = float32(math.Sin(float64(arg)))
				i += 2
			}

			is += ido
		}

		l1 = l2
	}

	return d
}

func dradf2(ido, l1 int, cc, ch, wa1 []float32) {
	t1 := 0
	t2 := l1 * ido
	t0 := t2
	t3 := ido << 1

	for k := 0; k < l1; k++ {
		ch[t1<<1] = cc[t1] + cc[t2]
		ch[(t1<<1)+t3-1] = cc[t1] - cc[t2]
		t1 += ido
		t2 += ido
	}

	if ido < 2 {
		return
	}

	if ido != 2 {
		t1 = 0
		t2 = t0

		for k := 0; k < l1; k++ {
			t3 = t2
			t4 := (t1 << 1) + (ido << 1)
			t5 := t1
			t6 := t1 + t1

			for i := 2; i < ido; i += 2 {
				t3 += 2
				t4 -= 2
				t5 += 2
				t6 += 2

				tr2 := float32(wa1[i-2]*cc[t3-1]) + float32(wa1[i-1]*cc[t3])
				ti2 := float32(wa1[i-2]*cc[t3]) - float32(wa1[i-1]*cc[t3-1])
				ch[t6] = cc[t5] + ti2
				ch[t4] = ti2 - cc[t5]
				ch[t6-1] = cc[t5-1] + tr2
				ch[t4-1] = cc[t5-1] - tr2
			}

			t1 += ido
			t2 += ido
		}

		if ido%2 == 1 {
			return
		}
	}

	t1 = ido
	t2 = t1 - 1
	t3 = t2
	t2 += t0

	for k := 0; k < l1; k++ {
		ch[t1] = -cc[t2]
		ch[t1-1] = cc[t3]
		t1 += ido << 1
		t2 += ido
		t3 += ido
	}
}

func dradf4(ido, l1 int, cc, ch, wa1, wa2, wa3 []float32) {
	const hsqt2 = float32(.70710678118654752)

	t0 := l1 * ido
	t1 := t0
	t4 := t1 << 1
	t2 := t1 + (t1 << 1)
	t3 := 0

	for k := 0; k < l1; k++ {
		tr1 := cc[t1] + cc[t2]
		tr2 := cc[t3] + cc[t4]

		t5 := t3 << 2
		ch[t5] = tr1 + tr2
		ch[(ido<<2)+t5-1] = tr2 - tr1
		t5 += ido << 1
		ch[t5-1] = cc[t3] - cc[t4]
		ch[t5] = cc[t2] - cc[t1]

		t1 += ido
		t2 += ido
		t3 += ido
		t4 += ido
	}

	if ido < 2 {
		return
	}

	if ido != 2 {
		t1 = 0

		for k := 0; k < l1; k++ {
			t2 = t1
			t4 = t1 << 2
			t6 := ido << 1
			t5 := t6 + t4

			for i := 2; i < ido; i += 2 {
				t2 += 2
				t3 = t2
				t4 += 2
				t5 -= 2

				t3 += t0
				cr2 := float32(wa1[i-2]*cc[t3-1]) + float32(wa1[i-1]*cc[t3])
				ci2 := float32(wa1[i-2]*cc[t3]) - float32(wa1[i-1]*cc[t3-1])
				t3 += t0
				cr3 := float32(wa2[i-2]*cc[t3-1]) + float32(wa2[i-1]*cc[t3])
				ci3 := float32(wa2[i-2]*cc[t3]) - float32(wa2[i-1]*cc[t3-1])
				t3 += t0
				cr4 := float32(wa3[i-2]*cc[t3-1]) + float32(wa3[i-1]*cc[t3])
				ci4 := float32(wa3[i-2]*cc[t3]) - float32(wa3[i-1]*cc[t3-1])

				tr1 := cr2 + cr4
				tr4 := cr4 - cr2
				ti1 := ci2 + ci4
				ti4 := ci2 - ci4

				ti2 := cc[t2] + ci3
				ti3 := cc[t2] - ci3
				tr2 := cc[t2-1] + cr3
				tr3 := cc[t2-1] - cr3

				ch[t4-1] = tr1 + tr2
				ch[t4] = ti1 + ti2

				ch[t5-1] = tr3 - ti4
				ch[t5] = tr4 - ti3

				ch[t4+t6-1] = ti4 + tr3
				ch[t4+t6] = tr4 + ti3

				ch[t5+t6-1] = tr2 - tr1
				ch[t5+t6] = ti1 - ti2
			}

			t1 += ido
		}

		if ido&1 != 0 {
			return
		}
	}

	t1 = t0 + ido - 1
	t2 = t1 + (t0 << 1)
	t3 = ido << 2
	t4 = ido
	t5 := ido << 1
	t6 := ido

	for k := 0; k < l1; k++ {
		ti1 := float32(-hsqt2 * (cc[t1] + cc[t2]))
		tr1 := float32(hsqt2 * (cc[t1] - cc[t2]))

		ch[t4-1] = tr1 + cc[t6-1]
		ch[t4+t5-1] = cc[t6-1] - tr1

		ch[t4] = ti1 - cc[t1+t0]
		ch[t4+t5] = ti1 + cc[t1+t0]

		t1 += ido
		t2 += ido
		t4 += t3
		t6 += ido
	}
}

func (d *drft) forward(c []float32) {
	n := d.n
	if n == 1 {
		return
	}

	ch, wa := d.ch, d.wa
	nf := d.ifac[1]
	na := 1
	l2 := n
	iw := n

	for k1 := 0; k1 < nf; k1++ {
		kh := nf - k1
		ip := d.ifac[kh+1]
		l1 := l2 / ip
		ido := n / l2
		iw -= (ip - 1) * ido
		na = 1 - na

		switch ip {
		case 4:
			ix2 := iw + ido
			ix3 := ix2 + ido

			if na != 0 {
				dradf4(ido, l1, ch, c, wa[iw-1:], wa[ix2-1:], wa[ix3-1:])
			} else {
				dradf4(ido, l1, c, ch, wa[iw-1:], wa[ix2-1:], wa[ix3-1:])
			}
		case 2:
			if na != 0 {
				dradf2(ido, l1, ch, c, wa[iw-1:])
			} else {
				dradf2(ido, l1, c, ch, wa[iw-1:])
			}
		default:
			panic("vorbis: FFT size is not a power of two")
		}

		l2 = l1
	}

	if na == 1 {
		return
	}

	copy(c[:n], ch[:n])
}
