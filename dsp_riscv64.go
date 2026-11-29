//go:build riscv64 && riscv64.rva23u64 && go1.26 && !noasm

package vorbis

//go:noescape
func mdctStageRVV(x1, x2, t0, t1 *float32, n int)

//go:noescape
func mdctPreRVV(in, out1, out2, y1a, y2a, y1b, y2b *float32, n int)

//go:noescape
func mdctPostRVV(src, out1, out2, a, b *float32, n int)

//go:noescape
func coupleRVV(pm, pa *float32, n int)

//go:noescape
func overlapAddRVV(pcm, p, wf, wr *float32, n int)

//go:noescape
func interleave2RVV(dst, a, b *float32, n int)

func dspInit() {
	mdctStage = func(x1, x2, t0, t1 []float32) {
		n := len(x1)
		x2, t0, t1 = x2[:n], t0[:n], t1[:n]
		mdctStageRVV(&x1[0], &x2[0], &t0[0], &t1[0], n)
	}

	mdctPre = func(in, out1, out2 []float32, tw [4][]float32) {
		n := len(out1)
		in, out2 = in[:2*n], out2[:n]
		tw = [4][]float32{tw[0][:n], tw[1][:n], tw[2][:n], tw[3][:n]}
		mdctPreRVV(&in[0], &out1[0], &out2[n-4], &tw[0][0], &tw[1][0], &tw[2][0], &tw[3][0], n/4)
	}

	mdctPost = func(src, out1, out2 []float32, tw [2][]float32) {
		n := len(out1)
		src, out2 = src[:2*n], out2[:n]
		tw = [2][]float32{tw[0][:n], tw[1][:n]}
		mdctPostRVV(&src[0], &out1[n-4], &out2[0], &tw[0][0], &tw[1][0], n/4)
	}

	couple = func(pm, pa []float32) {
		n := len(pm)
		if n == 0 {
			return
		}

		pa = pa[:n]
		coupleRVV(&pm[0], &pa[0], n)
	}

	overlapAdd = func(pcm, p, wf, wr []float32) {
		n := len(pcm)
		p, wf, wr = p[:n], wf[:n], wr[:n]
		overlapAddRVV(&pcm[0], &p[0], &wf[0], &wr[0], n)
	}

	interleave2 = func(dst, a, b []float32) {
		n := len(a)
		if n == 0 {
			return
		}

		dst, b = dst[:2*n], b[:n]
		interleave2RVV(&dst[0], &a[0], &b[0], n)
	}
}
