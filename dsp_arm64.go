//go:build arm64 && !noasm

package vorbis

//go:noescape
func mdctStageNEON(x1, x2, t0, t1 *float32, n int)

//go:noescape
func mdctPreNEON(in, out1, out2, y1a, y2a, y1b, y2b *float32, n int)

//go:noescape
func mdctPostNEON(src, out1, out2, a, b *float32, n int)

//go:noescape
func mdctFwdPreNEON(w2, a, b, t0, t1 *float32, mode, pairs int)

//go:noescape
func mdctFwdPostNEON(out1, out2, w, te, to *float32, scale float32, n int)

//go:noescape
func coupleNEON(pm, pa *float32, n int)

//go:noescape
func overlapAddNEON(pcm, p, wf, wr *float32, n int)

//go:noescape
func interleave2NEON(dst, a, b *float32, n int)

func dspInit() {
	mdctStage = func(x1, x2, t0, t1 []float32) {
		n := len(x1)
		x2, t0, t1 = x2[:n], t0[:n], t1[:n]
		mdctStageNEON(&x1[0], &x2[0], &t0[0], &t1[0], n)
	}

	mdctPre = func(in, out1, out2 []float32, tw [4][]float32) {
		n := len(out1)
		in, out2 = in[:2*n], out2[:n]
		tw = [4][]float32{tw[0][:n], tw[1][:n], tw[2][:n], tw[3][:n]}
		mdctPreNEON(&in[0], &out1[0], &out2[n-4], &tw[0][0], &tw[1][0], &tw[2][0], &tw[3][0], n/4)
	}

	mdctPost = func(src, out1, out2 []float32, tw [2][]float32) {
		n := len(out1)
		src, out2 = src[:2*n], out2[:n]
		tw = [2][]float32{tw[0][:n], tw[1][:n]}
		mdctPostNEON(&src[0], &out1[n-4], &out2[0], &tw[0][0], &tw[1][0], n/4)
	}

	mdctFwdPre = func(w2, in []float32, x0, x1, mode int, t0, t1 []float32) {
		n := len(w2)
		pairs := n / 4
		t0, t1 = t0[:n], t1[:n]
		a := in[x0-4-8*(pairs-1) : x0+4]
		b := in[x1-1 : x1-1+8*pairs]
		mdctFwdPreNEON(&w2[0], &a[len(a)-8], &b[0], &t0[0], &t1[0], mode, pairs)
	}

	mdctFwdPost = func(out1, out2, w []float32, tw [2][]float32, scale float32) {
		n := len(out1)
		out2, w = out2[:n], w[:2*n]
		te, to := tw[0][:n], tw[1][:n]
		mdctFwdPostNEON(&out1[0], &out2[n-4], &w[0], &te[0], &to[0], scale, n/4)
	}

	couple = func(pm, pa []float32) {
		n := len(pm)
		if n == 0 {
			return
		}

		pa = pa[:n]

		if k := n &^ 3; k > 0 {
			coupleNEON(&pm[0], &pa[0], k)
			pm, pa = pm[k:], pa[k:]
		}

		coupleGo(pm, pa)
	}

	overlapAdd = func(pcm, p, wf, wr []float32) {
		n := len(pcm)
		p, wf, wr = p[:n], wf[:n], wr[:n]
		overlapAddNEON(&pcm[0], &p[0], &wf[0], &wr[0], n)
	}

	interleave2 = func(dst, a, b []float32) {
		n := len(a)
		dst, b = dst[:2*n], b[:n]

		if k := n &^ 3; k > 0 {
			interleave2NEON(&dst[0], &a[0], &b[0], k)
			dst, a, b = dst[2*k:], a[k:], b[k:]
		}

		interleave2Go(dst, a, b)
	}
}
