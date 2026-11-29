package vorbis

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type oracleStream struct {
	channels, rate int
	packets        []oraclePacket
}

type oraclePacket struct {
	no      int64
	ok      bool
	granule int64
	samples []uint32
}

func runOracle(t *testing.T, path string) []oracleStream {
	t.Helper()

	bin := os.Getenv("VORBIS_VDUMP")
	if bin == "" {
		bin = filepath.Join("tools", "oracle", "vdump")
	}

	if _, err := os.Stat(bin); err != nil {
		t.Skip("no vdump oracle")
	}

	out, err := exec.Command(bin, path).Output()
	if err != nil {
		t.Fatalf("vdump %s: %v", path, err)
	}

	var (
		streams []oracleStream
		cur     *oraclePacket
	)

	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<20)

	for sc.Scan() {
		f := strings.Fields(sc.Text())

		switch {
		case f[0] == "I":
			ch, _ := strconv.Atoi(f[1])
			rate, _ := strconv.Atoi(f[2])
			streams = append(streams, oracleStream{channels: ch, rate: rate})
		case f[0] == "P":
			no, _ := strconv.ParseInt(f[1], 10, 64)
			r, _ := strconv.Atoi(f[2])
			g, _ := strconv.ParseInt(f[3], 10, 64)
			s := &streams[len(streams)-1]
			s.packets = append(s.packets, oraclePacket{no: no, ok: r == 0, granule: g})
			cur = &s.packets[len(s.packets)-1]
		default:
			v, err := strconv.ParseUint(f[0], 16, 32)
			if err != nil {
				t.Fatal(err)
			}

			cur.samples = append(cur.samples, uint32(v))
		}
	}

	return streams
}

type oggStream struct {
	headers [3][]byte
	audio   []packet
}

func readStreams(t testing.TB, path string) []oggStream {
	t.Helper()

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	pr := newPageReader(f)

	var (
		out []oggStream
		st  *stream
		pg  page
	)

	for {
		err := pr.next(&pg)
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatal(err)
		}

		if pg.flags&2 != 0 {
			st = &stream{serial: pg.serial}
			out = append(out, oggStream{})
		}

		if st == nil || pg.serial != st.serial {
			continue
		}

		st.add(&pg)

		cur := &out[len(out)-1]

		for _, pk := range st.packets {
			if pk.no < 3 {
				cur.headers[pk.no] = pk.data
			} else {
				cur.audio = append(cur.audio, pk)
			}
		}

		st.packets = st.packets[:0]
	}

	return out
}

func compareWithOracle(t *testing.T, path string) {
	t.Helper()

	want := runOracle(t, path)
	got := readStreams(t, path)

	if len(got) != len(want) {
		t.Fatalf("%d streams, oracle has %d", len(got), len(want))
	}

	for si, s := range got {
		d, err := NewDecoder(s.headers[0], s.headers[1], s.headers[2])
		if err != nil {
			t.Fatalf("stream %d: %v", si, err)
		}

		w := want[si]
		if d.info.Channels != w.channels || d.info.SampleRate != w.rate {
			t.Fatalf("stream %d: %d ch %d Hz, oracle %d ch %d Hz", si, d.info.Channels, d.info.SampleRate, w.channels, w.rate)
		}

		if len(s.audio) != len(w.packets) {
			t.Fatalf("stream %d: %d audio packets, oracle %d", si, len(s.audio), len(w.packets))
		}

		var buf []float32

		for pi, pk := range s.audio {
			err := d.synthesize(pk.data, pk.granule, pk.no, pk.eos)
			if (err == nil) != w.packets[pi].ok {
				t.Fatalf("stream %d packet %d: %v, oracle ok %v", si, pi, err, w.packets[pi].ok)
			}

			buf = d.appendPCM(buf[:0])

			ws := w.packets[pi].samples
			if len(buf) != len(ws) {
				t.Fatalf("stream %d packet %d: %d samples, oracle %d", si, pi, len(buf), len(ws))
			}

			for i, v := range buf {
				if math.Float32bits(v) != ws[i] {
					t.Fatalf("stream %d packet %d sample %d (ch %d): %08x (%g), oracle %08x (%g)", si, pi, i/w.channels, i%w.channels,
						math.Float32bits(v), v, ws[i], math.Float32frombits(ws[i]))
				}
			}
		}
	}
}

func TestOracle(t *testing.T) {
	files := strings.Fields(os.Getenv("VORBIS_FILES"))
	if len(files) == 0 {
		t.Skip("VORBIS_FILES not set")
	}

	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			compareWithOracle(t, path)
		})
	}
}

func oracleDigest(streams []oracleStream) string {
	var b strings.Builder

	for _, s := range streams {
		h := md5.New()
		n := 0

		for _, p := range s.packets {
			for _, v := range p.samples {
				binary.Write(h, binary.LittleEndian, v)
			}

			n += len(p.samples)
		}

		fmt.Fprintf(&b, "%d %d %d %x\n", s.channels, s.rate, n/s.channels, h.Sum(nil))
	}

	return b.String()
}

func decodeDigest(t testing.TB, path string) string {
	t.Helper()

	var b strings.Builder

	for si, s := range readStreams(t, path) {
		d, err := NewDecoder(s.headers[0], s.headers[1], s.headers[2])
		if err != nil {
			t.Fatalf("stream %d: %v", si, err)
		}

		h := md5.New()
		n := 0

		var buf []float32

		for _, pk := range s.audio {
			d.synthesize(pk.data, pk.granule, pk.no, pk.eos)
			buf = d.appendPCM(buf[:0])

			for _, v := range buf {
				binary.Write(h, binary.LittleEndian, math.Float32bits(v))
			}

			n += len(buf)
		}

		fmt.Fprintf(&b, "%d %d %d %x\n", d.info.Channels, d.info.SampleRate, n/d.info.Channels, h.Sum(nil))
	}

	return b.String()
}

func goldenFiles(t *testing.T) []string {
	var files []string

	for _, dir := range append([]string{"testdata"}, strings.Fields(os.Getenv("VORBIS_DIRS"))...) {
		m, _ := filepath.Glob(filepath.Join(dir, "*.ogg"))
		files = append(files, m...)
	}

	return files
}

func TestGolden(t *testing.T) {
	update := os.Getenv("VORBIS_GOLDEN") != ""
	files := goldenFiles(t)

	if len(files) == 0 {
		t.Skip("no streams")
	}

	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			golden := strings.TrimSuffix(path, ".ogg") + ".golden"

			if update {
				if err := os.WriteFile(golden, []byte(oracleDigest(runOracle(t, path))), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}

			if got := decodeDigest(t, path); got != string(want) {
				t.Fatalf("decoded %q, golden %q", got, want)
			}
		})
	}
}

func seedHeaders(t testing.TB) [][3][]byte {
	t.Helper()

	files, _ := filepath.Glob(filepath.Join("testdata", "*.ogg"))

	var out [][3][]byte

	for _, f := range files {
		for _, s := range readStreams(t, f) {
			out = append(out, s.headers)
		}
	}

	return out
}

func joinHeaders(h [3][]byte) []byte {
	var b []byte

	for _, p := range h[:2] {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(p)))
	}

	for _, p := range h {
		b = append(b, p...)
	}

	return b
}

func splitFuzz(data []byte) ([3][]byte, bool) {
	var h [3][]byte

	if len(data) < 8 {
		return h, false
	}

	a := int(binary.LittleEndian.Uint32(data))
	b := int(binary.LittleEndian.Uint32(data[4:]))
	data = data[8:]

	if a < 0 || b < 0 || a > len(data) || b > len(data)-a {
		return h, false
	}

	return [3][]byte{data[:a], data[a : a+b], data[a+b:]}, true
}

func FuzzHeaders(f *testing.F) {
	for _, h := range seedHeaders(f) {
		f.Add(joinHeaders(h))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		h, ok := splitFuzz(data)
		if !ok {
			return
		}

		ParseHeaders(h[0], h[1], h[2])

		if d, err := NewDecoder(h[0], h[1], h[2]); err == nil {
			d.Decode(nil, []byte{0, 0xff, 0x55, 0xaa})
		}
	})
}

func FuzzDecode(f *testing.F) {
	path := filepath.Join("testdata", "surround_51_q3.ogg")
	streams := readStreams(f, path)
	h := streams[0].headers

	for _, name := range []string{"surround_51_q3.ogg", "stereo_q5.ogg", "mono_8k_q2.ogg"} {
		s := readStreams(f, filepath.Join("testdata", name))[0]

		var b []byte

		for _, pk := range s.audio[:min(len(s.audio), 8)] {
			b = binary.LittleEndian.AppendUint16(b, uint16(len(pk.data)))
			b = append(b, pk.data...)
		}

		f.Add(b)
	}

	d, err := NewDecoder(h[0], h[1], h[2])
	if err != nil {
		f.Fatal(err)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		d.Reset()

		var out []float32

		for len(data) >= 2 {
			n := min(int(binary.LittleEndian.Uint16(data)), len(data)-2)
			out, _ = d.Decode(out[:0], data[2:2+n])
			data = data[2+n:]

			for _, v := range out {
				if v != v {
					return
				}
			}
		}
	})
}

func sameBits(a, b []float32) int {
	for i := range a {
		if math.Float32bits(a[i]) != math.Float32bits(b[i]) {
			return i
		}
	}

	return -1
}

func TestMDCTKernels(t *testing.T) {
	if mdctStage == nil && mdctPre == nil && mdctFwdPre == nil {
		t.Skip("no kernel")
	}

	rng := rand.New(rand.NewPCG(1, 2))

	for n := 64; n <= 8192; n <<= 1 {
		m := newMDCT(n)
		ref := *m
		ref.stages = nil
		ref.pre = [4][]float32{}
		ref.post = [2][]float32{}
		ref.fpre = [2][]float32{}
		ref.fpost = [2][]float32{}

		in := make([]float32, n)
		for i := range in {
			switch rng.IntN(4) {
			case 0:
				in[i] = 0
			case 1:
				in[i] = float32(math.Copysign(0, -1))
			default:
				in[i] = float32(rng.NormFloat64() * 1000)
			}
		}

		got, want := make([]float32, n), make([]float32, n)
		copy(got, in)
		copy(want, in)
		m.backward(got, got)
		ref.backward(want, want)

		if i := sameBits(got, want); i >= 0 {
			t.Fatalf("backward n=%d index %d: %g, want %g", n, i, got[i], want[i])
		}

		w := make([]float32, n)
		m.forward(in, got[:n/2], w)
		ref.forward(in, want[:n/2], w)

		if i := sameBits(got[:n/2], want[:n/2]); i >= 0 {
			t.Fatalf("forward n=%d index %d: %g, want %g", n, i, got[i], want[i])
		}

		copy(got, in)
		copy(want, in)
		m.forward(got, got[:n/2], w)
		ref.forward(want, want[:n/2], w)

		if i := sameBits(got[:n/2], want[:n/2]); i >= 0 {
			t.Fatalf("forward n=%d index %d: %g, want %g", n, i, got[i], want[i])
		}
	}
}

func TestOverlapKernels(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))

	for wi, w := range windows {
		n := len(w)
		pcm := make([]float32, n)
		p := make([]float32, n)

		for i := range pcm {
			pcm[i], p[i] = float32(rng.NormFloat64()), float32(rng.NormFloat64())
		}

		got, want := slices.Clone(pcm), slices.Clone(pcm)
		overlapAdd(got, p, w, windowsRev[wi])
		overlapAddGo(want, p, w, windowsRev[wi])

		if i := sameBits(got, want); i >= 0 {
			t.Fatalf("n=%d index %d: %g, want %g", n, i, got[i], want[i])
		}
	}
}

func TestInterleaveKernels(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))

	for n := 0; n <= 70; n++ {
		a, b := make([]float32, n), make([]float32, n)
		for i := range a {
			a[i], b[i] = rng.Float32(), rng.Float32()
		}

		got, want := make([]float32, 2*n+1), make([]float32, 2*n+1)
		got[2*n], want[2*n] = 7, 7
		interleave2(got, a, b)
		interleave2Go(want, a, b)

		if i := sameBits(got, want); i >= 0 {
			t.Fatalf("n=%d index %d: %g, want %g", n, i, got[i], want[i])
		}
	}
}

func TestCoupleKernels(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	special := []float32{0, float32(math.Copysign(0, -1)), float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1)), 1, -1}

	for n := 0; n <= 67; n++ {
		pm, pa := make([]float32, n), make([]float32, n)
		for i := range pm {
			pm[i], pa[i] = float32(rng.NormFloat64()), float32(rng.NormFloat64())
			if rng.IntN(3) == 0 {
				pm[i] = special[rng.IntN(len(special))]
			}

			if rng.IntN(3) == 0 {
				pa[i] = special[rng.IntN(len(special))]
			}
		}

		gm, ga := slices.Clone(pm), slices.Clone(pa)
		couple(gm, ga)
		coupleGo(pm, pa)

		if i := sameBits(gm, pm); i >= 0 {
			t.Fatalf("n=%d mag %d: %g, want %g", n, i, gm[i], pm[i])
		}

		if i := sameBits(ga, pa); i >= 0 {
			t.Fatalf("n=%d ang %d: %g, want %g", n, i, ga[i], pa[i])
		}
	}
}
