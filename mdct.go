package vorbis

import "math"

const (
	cPI3_8 = float32(.38268343236508977175)
	cPI2_8 = float32(.70710678118654752441)
	cPI1_8 = float32(.92387953251128675613)
)

type mdct struct {
	n      int
	log2n  int
	trig   []float32
	bitrev []int
	scale  float32
	stages [][2][]float32
	pre    [4][]float32
	post   [2][]float32
	fpre   [2][]float32
	fpost  [2][]float32
}

func newMDCT(n int) *mdct {
	m := &mdct{n: n, trig: make([]float32, n+n/4), bitrev: make([]int, n/4)}
	n2 := n >> 1
	m.log2n = int(math.RoundToEven(math.Log(float64(float32(n))) / math.Log(float64(float32(2)))))
	t := m.trig

	for i := 0; i < n/4; i++ {
		t[i*2] = float32(math.Cos((math.Pi / float64(n)) * float64(4*i)))
		t[i*2+1] = float32(-math.Sin((math.Pi / float64(n)) * float64(4*i)))
		t[n2+i*2] = float32(math.Cos((math.Pi / float64(2*n)) * float64(2*i+1)))
		t[n2+i*2+1] = float32(math.Sin((math.Pi / float64(2*n)) * float64(2*i+1)))
	}

	for i := 0; i < n/8; i++ {
		t[n+i*2] = float32(math.Cos((math.Pi/float64(n))*float64(4*i+2)) * .5)
		t[n+i*2+1] = float32(-math.Sin((math.Pi/float64(n))*float64(4*i+2)) * .5)
	}

	mask := (1 << (m.log2n - 1)) - 1
	msb := 1 << (m.log2n - 2)

	for i := 0; i < n/8; i++ {
		acc := 0
		for j := 0; msb>>j != 0; j++ {
			if (msb>>j)&i != 0 {
				acc |= 1 << j
			}
		}

		m.bitrev[i*2] = ((^acc) & mask) - 1
		m.bitrev[i*2+1] = acc
	}

	m.scale = float32(4) / float32(n)

	if mdctStage != nil {
		points := n >> 1
		m.stages = append(m.stages, stageTwiddles(t, points, 4))

		for i := 1; i < m.log2n-6; i++ {
			m.stages = append(m.stages, stageTwiddles(t, points>>i, 4<<i))
		}
	}

	if mdctPre != nil {
		m.prePostTwiddles()
	}

	if mdctFwdPre != nil {
		m.forwardTwiddles()
	}

	return m
}

func (m *mdct) prePostTwiddles() {
	n := m.n
	n2 := n >> 1
	t := m.trig
	chunks := n2 / 8

	for i := range m.pre {
		m.pre[i] = make([]float32, chunks*4)
	}

	for i := range m.post {
		m.post[i] = make([]float32, chunks*4)
	}

	for u := range chunks {
		o := u * 4
		a := t[n2-4-4*u:]
		copy(m.pre[0][o:], []float32{-a[3], a[3], -a[1], a[1]})
		copy(m.pre[1][o:], []float32{-a[2], -a[2], -a[0], -a[0]})

		b := t[4*u:]
		copy(m.pre[2][o:], []float32{b[3], b[2], b[1], b[0]})
		copy(m.pre[3][o:], []float32{b[2], -b[3], b[0], -b[1]})

		c := t[n2+8*u:]
		for j := range 4 {
			m.post[0][o+j] = c[2*j+1]
			m.post[1][o+j] = c[2*j]
		}
	}
}

func (m *mdct) forwardTwiddles() {
	n2, n4 := m.n>>1, m.n>>2
	t := m.trig

	m.fpre = [2][]float32{make([]float32, n2), make([]float32, n2)}
	m.fpost = [2][]float32{make([]float32, n4), make([]float32, n4)}

	for k := range n2 / 2 {
		ti := n2 - 2 - 2*k
		m.fpre[0][2*k], m.fpre[0][2*k+1] = t[ti], t[ti]
		m.fpre[1][2*k], m.fpre[1][2*k+1] = t[ti+1], -t[ti+1]
	}

	for i := range n4 {
		m.fpost[0][i] = t[n2+2*i]
		m.fpost[1][i] = t[n2+2*i+1]
	}
}

func stageTwiddles(trig []float32, points, trigint int) [2][]float32 {
	iters := points / 16
	t0 := make([]float32, iters*8)
	t1 := make([]float32, iters*8)

	for u := range iters {
		ti := (iters - 1 - u) * 4 * trigint

		for p := range 4 {
			k := ti + (3-p)*trigint
			o := u*8 + p*2
			t0[o], t0[o+1] = trig[k], trig[k]
			t1[o], t1[o+1] = trig[k+1], -trig[k+1]
		}
	}

	return [2][]float32{t0, t1}
}

func butterfly8(x []float32) {
	x = x[:8]

	r0 := x[6] + x[2]
	r1 := x[6] - x[2]
	r2 := x[4] + x[0]
	r3 := x[4] - x[0]

	x[6] = r0 + r2
	x[4] = r0 - r2

	r0 = x[5] - x[1]
	r2 = x[7] - x[3]
	x[0] = r1 + r0
	x[2] = r1 - r0

	r0 = x[5] + x[1]
	r1 = x[7] + x[3]
	x[3] = r2 + r3
	x[1] = r2 - r3
	x[7] = r1 + r0
	x[5] = r1 - r0
}

func butterfly16(x []float32) {
	x = x[:16]

	r0 := x[1] - x[9]
	r1 := x[0] - x[8]

	x[8] += x[0]
	x[9] += x[1]
	x[0] = (r0 + r1) * cPI2_8
	x[1] = (r0 - r1) * cPI2_8

	r0 = x[3] - x[11]
	r1 = x[10] - x[2]
	x[10] += x[2]
	x[11] += x[3]
	x[2] = r0
	x[3] = r1

	r0 = x[12] - x[4]
	r1 = x[13] - x[5]
	x[12] += x[4]
	x[13] += x[5]
	x[4] = (r0 - r1) * cPI2_8
	x[5] = (r0 + r1) * cPI2_8

	r0 = x[14] - x[6]
	r1 = x[15] - x[7]
	x[14] += x[6]
	x[15] += x[7]
	x[6] = r0
	x[7] = r1

	butterfly8(x)
	butterfly8(x[8:])
}

func butterfly32(x []float32) {
	x = x[:32]

	r0 := x[30] - x[14]
	r1 := x[31] - x[15]

	x[30] += x[14]
	x[31] += x[15]
	x[14] = r0
	x[15] = r1

	r0 = x[28] - x[12]
	r1 = x[29] - x[13]
	x[28] += x[12]
	x[29] += x[13]
	x[12] = float32(r0*cPI1_8) - float32(r1*cPI3_8)
	x[13] = float32(r0*cPI3_8) + float32(r1*cPI1_8)

	r0 = x[26] - x[10]
	r1 = x[27] - x[11]
	x[26] += x[10]
	x[27] += x[11]
	x[10] = (r0 - r1) * cPI2_8
	x[11] = (r0 + r1) * cPI2_8

	r0 = x[24] - x[8]
	r1 = x[25] - x[9]
	x[24] += x[8]
	x[25] += x[9]
	x[8] = float32(r0*cPI3_8) - float32(r1*cPI1_8)
	x[9] = float32(r1*cPI3_8) + float32(r0*cPI1_8)

	r0 = x[22] - x[6]
	r1 = x[7] - x[23]
	x[22] += x[6]
	x[23] += x[7]
	x[6] = r1
	x[7] = r0

	r0 = x[4] - x[20]
	r1 = x[5] - x[21]
	x[20] += x[4]
	x[21] += x[5]
	x[4] = float32(r1*cPI1_8) + float32(r0*cPI3_8)
	x[5] = float32(r1*cPI3_8) - float32(r0*cPI1_8)

	r0 = x[2] - x[18]
	r1 = x[3] - x[19]
	x[18] += x[2]
	x[19] += x[3]
	x[2] = (r1 + r0) * cPI2_8
	x[3] = (r1 - r0) * cPI2_8

	r0 = x[0] - x[16]
	r1 = x[1] - x[17]
	x[16] += x[0]
	x[17] += x[1]
	x[0] = float32(r1*cPI3_8) + float32(r0*cPI1_8)
	x[1] = float32(r1*cPI1_8) - float32(r0*cPI3_8)

	butterfly16(x)
	butterfly16(x[16:])
}

func butterflyStep(x1, x2 []float32, t0, t1 float32) {
	r0 := x1[0] - x2[0]
	r1 := x1[1] - x2[1]
	x1[0] += x2[0]
	x1[1] += x2[1]
	x2[0] = float32(r1*t1) + float32(r0*t0)
	x2[1] = float32(r1*t0) - float32(r0*t1)
}

func butterflyFirst(t, x []float32, points int) {
	x1 := points - 8
	x2 := (points >> 1) - 8

	for ti := 0; ; ti += 16 {
		butterflyStep(x[x1+6:], x[x2+6:], t[ti+0], t[ti+1])
		butterflyStep(x[x1+4:], x[x2+4:], t[ti+4], t[ti+5])
		butterflyStep(x[x1+2:], x[x2+2:], t[ti+8], t[ti+9])
		butterflyStep(x[x1:], x[x2:], t[ti+12], t[ti+13])

		x1 -= 8
		x2 -= 8

		if x2 < 0 {
			return
		}
	}
}

func butterflyGeneric(t, x []float32, points, trigint int) {
	x1 := points - 8
	x2 := (points >> 1) - 8
	ti := 0

	for {
		butterflyStep(x[x1+6:], x[x2+6:], t[ti], t[ti+1])
		ti += trigint
		butterflyStep(x[x1+4:], x[x2+4:], t[ti], t[ti+1])
		ti += trigint
		butterflyStep(x[x1+2:], x[x2+2:], t[ti], t[ti+1])
		ti += trigint
		butterflyStep(x[x1:], x[x2:], t[ti], t[ti+1])
		ti += trigint

		x1 -= 8
		x2 -= 8

		if x2 < 0 {
			return
		}
	}
}

func (m *mdct) butterflies(x []float32, points int) {
	stages := m.log2n - 5

	if stages--; stages > 0 {
		if m.stages != nil {
			mdctStage(x[points>>1:points], x[:points>>1], m.stages[0][0], m.stages[0][1])
		} else {
			butterflyFirst(m.trig, x, points)
		}
	}

	for i := 1; ; i++ {
		if stages--; stages <= 0 {
			break
		}

		p := points >> i

		for j := 0; j < 1<<i; j++ {
			if m.stages != nil {
				b := x[p*j:]
				mdctStage(b[p>>1:p], b[:p>>1], m.stages[i][0], m.stages[i][1])
			} else {
				butterflyGeneric(m.trig, x[p*j:], p, 4<<i)
			}
		}
	}

	for j := 0; j < points; j += 32 {
		butterfly32(x[j:])
	}
}

func (m *mdct) bitreverse(x []float32) {
	n := m.n
	bit := m.bitrev
	w0 := 0
	w1 := n >> 1
	xo := n >> 1
	t := m.trig[n:]

	for b, ti := 0, 0; ; b, ti = b+4, ti+4 {
		x0 := xo + bit[b]
		x1 := xo + bit[b+1]

		r0 := x[x0+1] - x[x1+1]
		r1 := x[x0] + x[x1]
		r2 := float32(r1*t[ti]) + float32(r0*t[ti+1])
		r3 := float32(r1*t[ti+1]) - float32(r0*t[ti])

		w1 -= 4

		r0 = float32((x[x0+1] + x[x1+1]) * .5)
		r1 = float32((x[x0] - x[x1]) * .5)

		x[w0] = r0 + r2
		x[w1+2] = r0 - r2
		x[w0+1] = r1 + r3
		x[w1+3] = r3 - r1

		x0 = xo + bit[b+2]
		x1 = xo + bit[b+3]

		r0 = x[x0+1] - x[x1+1]
		r1 = x[x0] + x[x1]
		r2 = float32(r1*t[ti+2]) + float32(r0*t[ti+3])
		r3 = float32(r1*t[ti+3]) - float32(r0*t[ti+2])

		r0 = float32((x[x0+1] + x[x1+1]) * .5)
		r1 = float32((x[x0] - x[x1]) * .5)

		x[w0+2] = r0 + r2
		x[w1] = r0 - r2
		x[w0+3] = r1 + r3
		x[w1+1] = r3 - r1

		w0 += 4

		if w0 >= w1 {
			return
		}
	}
}

func (m *mdct) backward(in, out []float32) {
	n := m.n
	n2 := n >> 1
	n4 := n >> 2

	if m.pre[0] != nil {
		mdctPre(in[:n2], out[n2:n2+n4], out[n2+n4:n], m.pre)
	} else {
		m.backwardPre(in, out)
	}

	m.butterflies(out[n2:], n2)
	m.bitreverse(out)

	if m.post[0] != nil {
		mdctPost(out[:n2], out[n2:n2+n4], out[n2+n4:n], m.post)
	} else {
		m.backwardPost(out)
	}

	m.backwardTail(out)
}

func (m *mdct) backwardPre(in, out []float32) {
	n := m.n
	n2 := n >> 1
	n4 := n >> 2
	t := m.trig

	ix := n2 - 7
	ox := n2 + n4
	ti := n4

	for {
		ox -= 4
		out[ox] = float32(-in[ix+2]*t[ti+3]) - float32(in[ix]*t[ti+2])
		out[ox+1] = float32(in[ix]*t[ti+3]) - float32(in[ix+2]*t[ti+2])
		out[ox+2] = float32(-in[ix+6]*t[ti+1]) - float32(in[ix+4]*t[ti])
		out[ox+3] = float32(in[ix+4]*t[ti+1]) - float32(in[ix+6]*t[ti])
		ix -= 8
		ti += 4

		if ix < 0 {
			break
		}
	}

	ix = n2 - 8
	ox = n2 + n4
	ti = n4

	for {
		ti -= 4
		out[ox] = float32(in[ix+4]*t[ti+3]) + float32(in[ix+6]*t[ti+2])
		out[ox+1] = float32(in[ix+4]*t[ti+2]) - float32(in[ix+6]*t[ti+3])
		out[ox+2] = float32(in[ix]*t[ti+1]) + float32(in[ix+2]*t[ti])
		out[ox+3] = float32(in[ix]*t[ti]) - float32(in[ix+2]*t[ti+1])
		ix -= 8
		ox += 4

		if ix < 0 {
			break
		}
	}

}

func (m *mdct) backwardPost(out []float32) {
	n := m.n
	n2 := n >> 1
	n4 := n >> 2
	t := m.trig

	ox1 := n2 + n4
	ox2 := n2 + n4
	ix := 0
	ti := n2

	for {
		ox1 -= 4

		out[ox1+3] = float32(out[ix]*t[ti+1]) - float32(out[ix+1]*t[ti])
		out[ox2] = -(float32(out[ix]*t[ti]) + float32(out[ix+1]*t[ti+1]))

		out[ox1+2] = float32(out[ix+2]*t[ti+3]) - float32(out[ix+3]*t[ti+2])
		out[ox2+1] = -(float32(out[ix+2]*t[ti+2]) + float32(out[ix+3]*t[ti+3]))

		out[ox1+1] = float32(out[ix+4]*t[ti+5]) - float32(out[ix+5]*t[ti+4])
		out[ox2+2] = -(float32(out[ix+4]*t[ti+4]) + float32(out[ix+5]*t[ti+5]))

		out[ox1] = float32(out[ix+6]*t[ti+7]) - float32(out[ix+7]*t[ti+6])
		out[ox2+3] = -(float32(out[ix+6]*t[ti+6]) + float32(out[ix+7]*t[ti+7]))

		ox2 += 4
		ix += 8
		ti += 8

		if ix >= ox1 {
			break
		}
	}
}

func (m *mdct) backwardTail(out []float32) {
	n := m.n
	n2 := n >> 1
	n4 := n >> 2

	ix := n2 + n4
	ox1 := n4
	ox2 := ox1

	for {
		ox1 -= 4
		ix -= 4

		out[ox1+3] = out[ix+3]
		out[ox2] = -out[ix+3]
		out[ox1+2] = out[ix+2]
		out[ox2+1] = -out[ix+2]
		out[ox1+1] = out[ix+1]
		out[ox2+2] = -out[ix+1]
		out[ox1] = out[ix]
		out[ox2+3] = -out[ix]

		ox2 += 4

		if ox2 >= ix {
			break
		}
	}

	ix = n2 + n4
	ox1 = n2 + n4
	ox2 = n2

	for {
		ox1 -= 4
		out[ox1] = out[ix+3]
		out[ox1+1] = out[ix+2]
		out[ox1+2] = out[ix+1]
		out[ox1+3] = out[ix]
		ix += 4

		if ox1 <= ox2 {
			break
		}
	}
}

func (m *mdct) forward(in, out, w []float32) {
	n := m.n
	n2 := n >> 1
	n4 := n >> 2
	n8 := n >> 3
	t := m.trig
	w = w[:n]
	w2 := w[n2:]

	if m.fpre[0] != nil {
		t0, t1 := m.fpre[0], m.fpre[1]
		mdctFwdPre(w2[:n8], in, n2+n4-4, n2+n4+1, 0, t0[:n8], t1[:n8])
		mdctFwdPre(w2[n8:n2-n8], in, n2-4, 1, 1, t0[n8:n2-n8], t1[n8:n2-n8])
		mdctFwdPre(w2[n2-n8:n2], in, n-4, n2+1, 2, t0[n2-n8:], t1[n2-n8:])
		m.butterflies(w[n2:], n2)
		m.bitreverse(w)
		mdctFwdPost(out[:n4], out[n4:n2], w[:n2], m.fpost, m.scale)

		return
	}

	x0 := n2 + n4
	x1 := x0 + 1
	ti := n2
	i := 0

	for ; i < n8; i += 2 {
		x0 -= 4
		ti -= 2
		r0 := in[x0+2] + in[x1]
		r1 := in[x0] + in[x1+2]
		w2[i] = float32(r1*t[ti+1]) + float32(r0*t[ti])
		w2[i+1] = float32(r1*t[ti]) - float32(r0*t[ti+1])
		x1 += 4
	}

	x1 = 1

	for ; i < n2-n8; i += 2 {
		ti -= 2
		x0 -= 4
		r0 := in[x0+2] - in[x1]
		r1 := in[x0] - in[x1+2]
		w2[i] = float32(r1*t[ti+1]) + float32(r0*t[ti])
		w2[i+1] = float32(r1*t[ti]) - float32(r0*t[ti+1])
		x1 += 4
	}

	x0 = n

	for ; i < n2; i += 2 {
		ti -= 2
		x0 -= 4
		r0 := -in[x0+2] - in[x1]
		r1 := -in[x0] - in[x1+2]
		w2[i] = float32(r1*t[ti+1]) + float32(r0*t[ti])
		w2[i+1] = float32(r1*t[ti]) - float32(r0*t[ti+1])
		x1 += 4
	}

	m.butterflies(w[n2:], n2)
	m.bitreverse(w)

	ti = n2
	x0 = n2
	wi := 0

	for i := 0; i < n4; i++ {
		x0--
		out[i] = (float32(w[wi]*t[ti]) + float32(w[wi+1]*t[ti+1])) * m.scale
		out[x0] = (float32(w[wi]*t[ti+1]) - float32(w[wi+1]*t[ti])) * m.scale
		wi += 2
		ti += 2
	}
}
