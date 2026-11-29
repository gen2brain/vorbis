package vorbis

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type vfileResult struct {
	length   int64
	channels int
	all      []uint32
	seeks    map[int64][]uint32
}

func runVfile(t *testing.T, path string, seeks []int64, count int64) vfileResult {
	t.Helper()

	bin := os.Getenv("VORBIS_VFILE")
	if bin == "" {
		bin = filepath.Join("tools", "oracle", "vfile")
	}

	if _, err := os.Stat(bin); err != nil {
		t.Skip("no vfile oracle")
	}

	run := func(args ...string) []byte {
		out, err := exec.Command(bin, append([]string{path}, args...)...).Output()
		if err != nil {
			t.Fatalf("vfile %s %v: %v", path, args, err)
		}

		return out
	}

	res := vfileResult{seeks: map[int64][]uint32{}}

	parse := func(out []byte, seek bool) {
		var (
			cur *[]uint32
			key int64
		)

		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			f := strings.Fields(sc.Text())

			switch f[0] {
			case "L":
				res.length, _ = strconv.ParseInt(f[1], 10, 64)
			case "S":
				res.channels, _ = strconv.Atoi(f[1])
			case "D":
				cur = &res.all
			case "K":
				key, _ = strconv.ParseInt(f[1], 10, 64)
				if f[2] != "0" {
					cur = nil

					continue
				}

				s := []uint32{}
				res.seeks[key] = s
				cur = &s
			default:
				v, _ := strconv.ParseUint(f[0], 16, 32)
				*cur = append(*cur, uint32(v))

				if seek {
					res.seeks[key] = *cur
				}
			}
		}
	}

	parse(run(), false)

	var args []string
	for _, s := range seeks {
		args = append(args, fmt.Sprint(s), fmt.Sprint(count))
	}

	if len(args) > 0 {
		parse(run(args...), true)
	}

	return res
}

func readAll(t *testing.T, r *Reader, limit int64) []float32 {
	t.Helper()

	var out []float32

	buf := make([]float32, 4096*r.Info().Channels)

	for limit < 0 || int64(len(out)) < limit*int64(r.Info().Channels) {
		n, err := r.Read(buf)
		out = append(out, buf[:n]...)

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	if limit >= 0 && int64(len(out)) > limit*int64(r.Info().Channels) {
		out = out[:limit*int64(r.Info().Channels)]
	}

	return out
}

func equalBits(t *testing.T, what string, got []float32, want []uint32, ch int) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("%s: %d samples, oracle %d", what, len(got)/ch, len(want)/ch)
	}

	for i, v := range got {
		if math.Float32bits(v) != want[i] {
			t.Fatalf("%s: sample %d ch %d: %g, oracle %g", what, i/ch, i%ch, v, math.Float32frombits(want[i]))
		}
	}
}

func TestReaderOracle(t *testing.T) {
	files := strings.Fields(os.Getenv("VORBIS_FILES"))
	if len(files) == 0 {
		t.Skip("VORBIS_FILES not set")
	}

	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()

			r, err := NewReader(f)
			if err != nil {
				t.Fatal(err)
			}

			total := r.Length()
			seeks := []int64{0, 1, total / 3, total / 2, total - 5000, total - 1, 777, 4095}
			want := runVfile(t, path, seeks, 3000)

			if total != want.length {
				t.Fatalf("length %d, oracle %d", total, want.length)
			}

			ch := r.Info().Channels
			equalBits(t, "linear", readAll(t, r, -1), want.all, ch)

			for _, at := range seeks {
				w, ok := want.seeks[at]
				if !ok {
					continue
				}

				if _, err := r.Seek(at, io.SeekStart); err != nil {
					t.Fatal(err)
				}

				equalBits(t, fmt.Sprintf("seek %d", at), readAll(t, r, 3000), w, ch)
			}

			if _, err := f.Seek(0, io.SeekStart); err != nil {
				t.Fatal(err)
			}

			s, err := NewReader(struct{ io.Reader }{f})
			if err != nil {
				t.Fatal(err)
			}

			equalBits(t, "unseekable", readAll(t, s, -1), want.all, ch)
		})
	}
}

func FuzzReader(f *testing.F) {
	files, _ := filepath.Glob(filepath.Join("testdata", "*.ogg"))
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			f.Fatal(err)
		}

		f.Add(b)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		buf := make([]float32, 4096)

		if r, err := NewReader(bytes.NewReader(data)); err == nil {
			for range 64 {
				if _, err := r.Read(buf); err != nil {
					break
				}
			}

			if n := r.Length(); n > 0 {
				r.Seek(n/2, io.SeekStart)
				r.Read(buf)
				r.Seek(n-1, io.SeekStart)
				r.Read(buf)
			}
		}

		if r, err := NewReader(struct{ io.Reader }{bytes.NewReader(data)}); err == nil {
			for range 64 {
				if _, err := r.Read(buf); err != nil {
					break
				}
			}
		}
	})
}

func BenchmarkReader(b *testing.B) {
	path := os.Getenv("VORBIS_BENCH")
	if path == "" {
		path = filepath.Join("testdata", "stereo_q5.ogg")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}

	buf := make([]float32, 8192)
	samples := 0

	b.ResetTimer()

	for b.Loop() {
		r, err := NewReader(bytes.NewReader(data))
		if err != nil {
			b.Fatal(err)
		}

		samples = 0

		for {
			n, err := r.Read(buf)
			samples += n / r.Info().Channels

			if err != nil {
				break
			}
		}
	}

	b.ReportMetric(float64(samples)*float64(b.N)/b.Elapsed().Seconds()/44100, "x_realtime")
}
