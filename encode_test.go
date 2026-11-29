package vorbis

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func aoenc(t *testing.T) string {
	t.Helper()

	bin := os.Getenv("VORBIS_AOENC")
	if bin == "" {
		bin = filepath.Join("tools", "oracle", "aoenc")
	}

	if _, err := os.Stat(bin); err != nil {
		t.Skip("no aoenc oracle")
	}

	return bin
}

func encodeOracle(t *testing.T, pcm []float32, rate, ch int, args ...string) []byte {
	t.Helper()

	cache := os.Getenv("VORBIS_ENC_CACHE")
	if cache != "" {
		path := filepath.Join(cache, strings.ReplaceAll(t.Name(), "/", "_")+".ogg")
		if data, err := os.ReadFile(path); err == nil {
			return data
		}

		data := runAoenc(t, pcm, rate, ch, args...)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}

		return data
	}

	return runAoenc(t, pcm, rate, ch, args...)
}

func runAoenc(t *testing.T, pcm []float32, rate, ch int, args ...string) []byte {
	t.Helper()

	dir := t.TempDir()
	in := filepath.Join(dir, "in.f32")
	out := filepath.Join(dir, "out.ogg")

	raw := make([]byte, 0, 4*len(pcm))
	for _, v := range pcm {
		u := math.Float32bits(v)
		raw = append(raw, byte(u), byte(u>>8), byte(u>>16), byte(u>>24))
	}

	if err := os.WriteFile(in, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(aoenc(t), append(append([]string{"-r", fmt.Sprint(rate), "-c", fmt.Sprint(ch)}, args...), in, out)...)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("aoenc %v: %v %s", args, err, msg)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func oggHeaders(t *testing.T, data []byte) [3][]byte {
	t.Helper()

	path := filepath.Join(t.TempDir(), "x.ogg")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	return readStreams(t, path)[0].headers
}

type encConfig struct {
	rate, ch int
	quality  float32
	managed  [3]int
}

func (c encConfig) String() string {
	if c.managed != [3]int{} {
		return fmt.Sprintf("%dHz_%dch_b%d", c.rate, c.ch, c.managed[1])
	}

	return fmt.Sprintf("%dHz_%dch_q%g", c.rate, c.ch, c.quality)
}

func (c encConfig) args() []string {
	if c.managed != [3]int{} {
		return []string{"-M", fmt.Sprint(c.managed[0]), "-b", fmt.Sprint(c.managed[1]), "-m", fmt.Sprint(c.managed[2])}
	}

	return []string{"-q", fmt.Sprint(c.quality)}
}

func (c encConfig) setup() (*encSetup, error) {
	if c.managed != [3]int{} {
		return newManagedSetup(c.ch, c.rate, c.managed[0], c.managed[1], c.managed[2])
	}

	return newVBRSetup(c.ch, c.rate, c.quality/10)
}

func headerConfigs() []encConfig {
	var out []encConfig

	for _, rate := range []int{8000, 11025, 16000, 22050, 32000, 44100, 48000, 96000, 192000} {
		for _, ch := range []int{1, 2, 6} {
			for _, q := range []float32{-2, -1, -.5, 0, 1.3, 3, 4.99, 6, 7.5, 9, 10} {
				out = append(out, encConfig{rate: rate, ch: ch, quality: q})
			}
		}
	}

	for _, ch := range []int{1, 2, 3, 4, 5, 7, 8} {
		out = append(out, encConfig{rate: 44100, ch: ch, quality: 4})
	}

	for _, br := range []int{48000, 96000, 128000, 192000, 320000} {
		out = append(out, encConfig{rate: 44100, ch: 2, managed: [3]int{br * 5 / 4, br, br * 3 / 4}})
		out = append(out, encConfig{rate: 48000, ch: 1, managed: [3]int{0, br / 2, 0}})
	}

	return out
}

func TestHeadersOracle(t *testing.T) {
	compared := 0
	defer func() { t.Logf("%d configurations compared", compared) }()

	for _, c := range headerConfigs() {
		t.Run(c.String(), func(t *testing.T) {
			got, err := c.setup()

			oracleOut := func() []byte {
				dir := t.TempDir()
				in := filepath.Join(dir, "in.f32")
				out := filepath.Join(dir, "out.ogg")

				if err := os.WriteFile(in, make([]byte, 4*c.ch*256), 0o644); err != nil {
					t.Fatal(err)
				}

				cmd := exec.Command(aoenc(t), append(append([]string{"-r", fmt.Sprint(c.rate), "-c", fmt.Sprint(c.ch)}, c.args()...), in, out)...)
				if msg, err := cmd.CombinedOutput(); err != nil {
					return msg
				}

				data, _ := os.ReadFile(out)

				return data
			}()

			if !bytes.HasPrefix(oracleOut, []byte("OggS")) {
				if err == nil {
					t.Fatalf("oracle refuses (%s), Go accepts", bytes.TrimSpace(oracleOut))
				}

				return
			}

			if err != nil {
				t.Fatalf("Go refuses: %v", err)
			}

			want := oggHeaders(t, oracleOut)
			compared++

			for i, h := range [3][]byte{got.packInfo(), packComment(nil), got.packBooks()} {
				if !bytes.Equal(h, want[i]) {
					n := 0
					for n < min(len(h), len(want[i])) && h[n] == want[i][n] {
						n++
					}

					t.Fatalf("header %d: %d bytes, oracle %d, first difference at byte %d", i, len(h), len(want[i]), n)
				}
			}
		})
	}
}

func testSignal(rate, ch, frames int) []float32 {
	pcm := make([]float32, frames*ch)
	seed := uint32(12345)

	for i := range frames {
		t := float64(i) / float64(rate)

		for c := range ch {
			seed = seed*1664525 + 1013904223
			noise := float64(int32(seed)) / (1 << 31)

			f0 := float64(220 + float64(110*float64(c)))
			f1 := float64(1000 + float64(2000*t))
			v := float64(.3*math.Sin(float64(2*math.Pi*f0)*t)) + float64(.2*math.Sin(float64(2*math.Pi*f1)*t)) + float64(.02*noise)

			if i%(rate/3) < rate/200 {
				v += float64(.5 * noise)
			}

			if (i/(rate/2))%4 == 3 {
				v *= .05
			}

			pcm[i*ch+c] = float32(v)
		}
	}

	return pcm
}

func encodeGo(t *testing.T, c encConfig, pcm []float32) []byte {
	t.Helper()

	o := Options{SampleRate: c.rate, Channels: c.ch, Quality: c.quality}
	if c.managed != [3]int{} {
		o.MaxBitrate, o.Bitrate, o.MinBitrate = c.managed[0], c.managed[1], c.managed[2]
	}

	var buf bytes.Buffer

	w, err := NewWriter(&buf, o)
	if err != nil {
		t.Fatal(err)
	}

	for len(pcm) > 0 {
		n := min(len(pcm), 3000*c.ch)
		if _, err := w.Write(pcm[:n]); err != nil {
			t.Fatal(err)
		}

		pcm = pcm[n:]
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func comparePackets(t *testing.T, got, want []byte) {
	t.Helper()

	dir := t.TempDir()
	gp, wp := filepath.Join(dir, "got.ogg"), filepath.Join(dir, "want.ogg")
	os.WriteFile(gp, got, 0o644)
	os.WriteFile(wp, want, 0o644)

	g, w := readStreams(t, gp)[0], readStreams(t, wp)[0]

	for i := range min(len(g.audio), len(w.audio)) {
		a, b := g.audio[i], w.audio[i]
		if !bytes.Equal(a.data, b.data) || a.granule != b.granule {
			n := 0
			for n < min(len(a.data), len(b.data)) && a.data[n] == b.data[n] {
				n++
			}

			t.Fatalf("packet %d: %d bytes granule %d, oracle %d bytes granule %d, first difference at byte %d", i, len(a.data), a.granule, len(b.data), b.granule, n)
		}
	}

	t.Fatalf("%d packets, oracle %d", len(g.audio), len(w.audio))
}

type testKind int

const (
	sigMusic testKind = iota
	sigSilence
	sigNoise
	sigClip
	sigImpulse
	sigTiny
	sigDC
	sigNaN
	sigInf
	sigHuge
)

var kindNames = []string{"music", "silence", "noise", "clip", "impulse", "tiny", "dc", "nan", "inf", "huge"}

func makeSignal(kind testKind, rate, ch, frames int) []float32 {
	pcm := testSignal(rate, ch, frames)
	seed := uint32(777)

	for i := range pcm {
		seed = seed*1664525 + 1013904223
		noise := float32(int32(seed)) / (1 << 31)
		frame := i / ch

		switch kind {
		case sigSilence:
			pcm[i] = 0
		case sigNoise:
			pcm[i] = noise
		case sigClip:
			pcm[i] = min(max(pcm[i]*8, -1.5), 1.5)
		case sigImpulse:
			pcm[i] = 0
			if frame%(rate/7) == 0 {
				pcm[i] = .9
			}
		case sigTiny:
			pcm[i] *= 1e-5
		case sigDC:
			pcm[i] = .5 + float32(pcm[i]*.01)
		case sigNaN:
			if seed%5000 == 0 {
				pcm[i] = float32(math.NaN())
			}
		case sigInf:
			if seed%7000 == 0 {
				pcm[i] = float32(math.Inf(int(seed>>31)*2 - 1))
			}
		case sigHuge:
			if seed%3000 == 0 {
				pcm[i] = 1e30
			}
		}
	}

	return pcm
}

func encodeOracleConfigs() []encConfig {
	return []encConfig{
		{rate: 44100, ch: 2, quality: 3},
		{rate: 44100, ch: 1, quality: 5},
		{rate: 48000, ch: 2, quality: -2},
		{rate: 44100, ch: 2, quality: 10},
		{rate: 22050, ch: 2, quality: 1},
		{rate: 8000, ch: 1, quality: 0},
		{rate: 96000, ch: 2, quality: 6},
		{rate: 44100, ch: 6, quality: 4},
		{rate: 32000, ch: 3, quality: 7.5},
		{rate: 44100, ch: 2, managed: [3]int{160000, 128000, 96000}},
		{rate: 48000, ch: 1, managed: [3]int{-1, 64000, -1}},
		{rate: 44100, ch: 2, managed: [3]int{96000, -1, -1}},
		{rate: 22050, ch: 2, managed: [3]int{-1, -1, 48000}},
		{rate: 44100, ch: 6, managed: [3]int{-1, 256000, -1}},
	}
}

func TestEncodeOracle(t *testing.T) {
	for _, c := range encodeOracleConfigs() {
		for kind, name := range kindNames {
			t.Run(c.String()+"_"+name, func(t *testing.T) {
				pcm := makeSignal(testKind(kind), c.rate, c.ch, c.rate*3+777)
				want := encodeOracle(t, pcm, c.rate, c.ch, c.args()...)
				got := encodeGo(t, c, pcm)

				if !bytes.Equal(got, want) {
					comparePackets(t, got, want)
				}
			})
		}

		for _, frames := range []int{0, 1, 63, 64, 65, 100, 1023, 1024, 1025, 2047, 2048, 2049, 4095, 5000, 9000} {
			t.Run(fmt.Sprintf("%s_%dframes", c, frames), func(t *testing.T) {
				pcm := makeSignal(sigMusic, c.rate, c.ch, frames)
				want := encodeOracle(t, pcm, c.rate, c.ch, c.args()...)
				got := encodeGo(t, c, pcm)

				if !bytes.Equal(got, want) {
					comparePackets(t, got, want)
				}
			})
		}
	}
}

func TestEncodeChunking(t *testing.T) {
	c := encConfig{rate: 44100, ch: 2, quality: 4}
	pcm := makeSignal(sigMusic, c.rate, c.ch, 50000)
	want := encodeGo(t, c, pcm)

	for _, chunk := range []int{1, 7, 512, 1023, 1024, 1025, 4096, 50000} {
		var buf bytes.Buffer

		w, err := NewWriter(&buf, Options{SampleRate: c.rate, Channels: c.ch, Quality: c.quality})
		if err != nil {
			t.Fatal(err)
		}

		for p := pcm; len(p) > 0; {
			n := min(len(p), chunk*c.ch)
			if _, err := w.Write(p[:n]); err != nil {
				t.Fatal(err)
			}

			p = p[n:]
		}

		if err := w.Close(); err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(buf.Bytes(), want) {
			t.Fatalf("chunk %d: output differs", chunk)
		}
	}
}

func readF32(t *testing.T, path string) []float32 {
	t.Helper()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	pcm := make([]float32, len(raw)/4)
	for i := range pcm {
		pcm[i] = math.Float32frombits(uint32(raw[4*i]) | uint32(raw[4*i+1])<<8 | uint32(raw[4*i+2])<<16 | uint32(raw[4*i+3])<<24)
	}

	return pcm
}

func TestEncodeCorpus(t *testing.T) {
	dir := os.Getenv("VORBIS_ENC_DIR")
	if dir == "" {
		t.Skip("VORBIS_ENC_DIR not set")
	}

	files, _ := filepath.Glob(filepath.Join(dir, "ao_*.ogg"))
	layouts := map[int]string{1: "mono", 2: "stereo", 3: "3.0", 4: "quad", 5: "5.0", 6: "5.1", 7: "6.1", 8: "7.1"}
	compared := 0

	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".ogg")

		var (
			c   encConfig
			src string
			br  int
		)

		switch {
		case fmtScan(name, "ao_managed_%d", &br):
			c = encConfig{rate: 44100, ch: 2, managed: [3]int{br * 5 / 4, br, br * 3 / 4}}
			src = "src_44100_stereo.f32"
		case fmtScan(name, "ao_44100_%dch_q%g", &c.ch, &c.quality):
			c.rate = 44100
			src = fmt.Sprintf("src_44100_%s.f32", layouts[c.ch])
		case fmtScan(name, "ao_%d_2_q%g", &c.rate, &c.quality):
			c.ch = 2
			src = fmt.Sprintf("src_%d_stereo.f32", c.rate)
		default:
			continue
		}

		t.Run(name, func(t *testing.T) {
			want, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}

			got := encodeGo(t, c, readF32(t, filepath.Join(dir, src)))
			compared++

			if !bytes.Equal(got, want) {
				comparePackets(t, got, want)
			}
		})
	}

	t.Logf("%d streams compared", compared)
}

func fmtScan(s, format string, args ...any) bool {
	n, err := fmt.Sscanf(s, format, args...)

	return err == nil && n == len(args) && fmt.Sprintf(format, deref(args)...) == s
}

func deref(args []any) []any {
	out := make([]any, len(args))

	for i, a := range args {
		switch v := a.(type) {
		case *int:
			out[i] = *v
		case *float32:
			out[i] = *v
		}
	}

	return out
}

func FuzzEncode(f *testing.F) {
	f.Add([]byte{0, 3, 1, 2, 3, 4, 5, 6, 7, 8})
	f.Add(append([]byte{1, 200}, bytes.Repeat([]byte{0, 0, 0xc0, 0x7f}, 3000)...))
	f.Add(append([]byte{0, 50}, bytes.Repeat([]byte{0, 0, 0x80, 0x7f, 0, 0, 0x80, 0xff, 0xff, 0xff, 0x7f, 0x7f}, 2000)...))

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 2 {
			return
		}

		ch := int(data[0]%3) + 1
		rates := []int{8000, 22050, 44100, 48000}
		o := Options{SampleRate: rates[data[0]/3%4], Channels: ch, Quality: float32(data[1]%13) - 2}

		if data[0]&0x80 != 0 {
			o.Bitrate = 32000 + int(data[1])*1000
		}

		raw := data[2:]
		pcm := make([]float32, len(raw)/4/ch*ch)

		for i := range pcm {
			pcm[i] = math.Float32frombits(uint32(raw[4*i]) | uint32(raw[4*i+1])<<8 | uint32(raw[4*i+2])<<16 | uint32(raw[4*i+3])<<24)
		}

		var buf bytes.Buffer

		w, err := NewWriter(&buf, o)
		if err != nil {
			return
		}

		for p := pcm; len(p) > 0; {
			n := min(len(p), 999*ch)
			if _, err := w.Write(p[:n]); err != nil {
				t.Fatal(err)
			}

			p = p[n:]
		}

		if err := w.Close(); err != nil {
			t.Fatal(err)
		}

		r, err := NewReader(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatal(err)
		}

		out := make([]float32, 4096)
		total := 0

		for {
			n, err := r.Read(out)
			total += n

			if err != nil {
				break
			}
		}

		if total != len(pcm) {
			t.Fatalf("decoded %d samples, encoded %d", total, len(pcm))
		}
	})
}

func BenchmarkEncode(b *testing.B) {
	pcm := makeSignal(sigMusic, 44100, 2, 44100*10)
	b.SetBytes(int64(len(pcm) * 4))

	for b.Loop() {
		e, err := NewEncoder(Options{SampleRate: 44100, Channels: 2, Quality: 4})
		if err != nil {
			b.Fatal(err)
		}

		if _, err := e.Encode(pcm); err != nil {
			b.Fatal(err)
		}

		if _, err := e.Flush(); err != nil {
			b.Fatal(err)
		}
	}
}
