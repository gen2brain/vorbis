package vorbis

func lpcFromData(data, lpci []float32, n, m int) float32 {
	aut := make([]float64, m+1)
	lpc := make([]float64, m)

	for j := m; j >= 0; j-- {
		d := 0.
		for i := j; i < n; i++ {
			d += float64(float64(data[i]) * float64(data[i-j]))
		}

		aut[j] = d
	}

	errv := float64(aut[0] * (1. + 1e-10))
	epsilon := float64(1e-9*aut[0]) + 1e-10

	for i := 0; i < m; i++ {
		r := -aut[i+1]

		if errv < epsilon {
			clear(lpc[i:])

			break
		}

		for j := 0; j < i; j++ {
			r -= float64(lpc[j] * aut[i-j])
		}

		r /= errv
		lpc[i] = r

		j := 0
		for ; j < i/2; j++ {
			tmp := lpc[j]
			lpc[j] += float64(r * lpc[i-1-j])
			lpc[i-1-j] += float64(r * tmp)
		}

		if i&1 != 0 {
			lpc[j] += float64(lpc[j] * r)
		}

		errv *= 1. - float64(r*r)
	}

	damp := .99
	for j := 0; j < m; j++ {
		lpc[j] *= damp
		damp *= .99
	}

	for j := 0; j < m; j++ {
		lpci[j] = float32(lpc[j])
	}

	return float32(errv)
}

func lpcPredict(coeff, prime []float32, m int, data []float32, n int) {
	work := make([]float32, m+n)

	if prime != nil {
		copy(work, prime[:m])
	}

	for i := 0; i < n; i++ {
		y := float32(0)
		o := i
		p := m

		for j := 0; j < m; j++ {
			p--
			y -= float32(work[o] * coeff[p])
			o++
		}

		data[i] = y
		work[o] = y
	}
}
