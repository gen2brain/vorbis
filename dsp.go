package vorbis

var (
	mdctStage func(x1, x2, t0, t1 []float32)
	mdctPre   func(in, out1, out2 []float32, tw [4][]float32)
	mdctPost  func(src, out1, out2 []float32, tw [2][]float32)

	mdctFwdPre  func(w2, in []float32, x0, x1, mode int, t0, t1 []float32)
	mdctFwdPost func(out1, out2, w []float32, tw [2][]float32, scale float32)

	overlapAdd  = overlapAddGo
	interleave2 = interleave2Go
	couple      = coupleGo
)

var windowsRev = func() (r [8][]float32) {
	for i, w := range windows {
		r[i] = make([]float32, len(w))
		for j, v := range w {
			r[i][len(w)-1-j] = v
		}
	}

	return r
}()

func init() {
	dspInit()
}

func overlapAddGo(pcm, p, wf, wr []float32) {
	n := len(pcm)
	p, wf, wr = p[:n], wf[:n], wr[:n]

	for i := range pcm {
		pcm[i] = float32(pcm[i]*wr[i]) + float32(p[i]*wf[i])
	}
}

func interleave2Go(dst, a, b []float32) {
	n := len(a)
	dst, b = dst[:2*n], b[:n]

	for i := range a {
		dst[2*i] = a[i]
		dst[2*i+1] = b[i]
	}
}

func coupleGo(pm, pa []float32) {
	pa = pa[:len(pm)]

	for j, mag := range pm {
		ang := pa[j]

		if mag > 0 {
			if ang > 0 {
				pm[j], pa[j] = mag, mag-ang
			} else {
				pa[j], pm[j] = mag, mag+ang
			}
		} else {
			if ang > 0 {
				pm[j], pa[j] = mag, mag+ang
			} else {
				pa[j], pm[j] = mag, mag-ang
			}
		}
	}
}
