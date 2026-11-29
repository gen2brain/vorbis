## vorbis
[![Status](https://github.com/gen2brain/vorbis/actions/workflows/test.yml/badge.svg)](https://github.com/gen2brain/vorbis/actions)
[![Go Reference](https://pkg.go.dev/badge/github.com/gen2brain/vorbis.svg)](https://pkg.go.dev/github.com/gen2brain/vorbis)

[Vorbis](https://xiph.org/vorbis/) audio decoder and encoder in pure Go. No CGo, no
dependencies.

### Decoding

From an Ogg file or stream:

```go
r, err := vorbis.NewReader(f)

buf := make([]float32, 4096)
for {
    n, err := r.Read(buf)
    ...
}
```

`r.Info()` gives the channels, sample rate and comments, `r.Length()` the length in samples per
channel. With an `io.ReadSeeker`, `r.Seek` seeks to a sample. Chained streams are read link
after link.

From Matroska, WebM or another container, with the codec private data and one packet at a time:

```go
h, err := vorbis.SplitHeaders(private)
dec, err := vorbis.NewDecoder(h[0], h[1], h[2])

var pcm []float32
for _, p := range packets {
    pcm, err = dec.Decode(pcm[:0], p)
    ...
}
```

Samples are float32, interleaved, in Vorbis channel order.

### Encoding

To an Ogg file:

```go
w, err := vorbis.NewWriter(f, vorbis.Options{SampleRate: 44100, Channels: 2, Quality: 4})

_, err = w.Write(pcm)
...
err = w.Close()
```

`Quality` runs from -2 to 10 (variable bitrate). `Bitrate`, `MinBitrate` and `MaxBitrate`, in
bits per second, select managed bitrate instead. For another container, `vorbis.NewEncoder` gives
the three header packets (`Headers`) and the audio packets with their granule positions
(`Encode`, `Flush`).

### Supported

The decoder reads all of Vorbis I: floor 0 and 1, residue 0, 1 and 2, any channel count and
sample rate. Its output is equal, to the bit, to libvorbis. Chained links that change the channel
count or sample rate are refused.

The encoder is a port of [aoTuV](https://github.com/AO-Yumi/vorbis_aotuv) b6.03 (libvorbis 1.3.7
with Aoyumi's tuning). Its output is equal, byte for byte, to the C encoder at every quality,
in managed bitrate mode, from 8 to 192 kHz and with 1 to 8 channels.

### Performance

Assembly kernels cover amd64 (SSE), arm64 (NEON) and riscv64 (RVV, with `GORISCV64=rva23u64`).
The `noasm` build tag selects pure Go.

Speed on one core, in multiples of realtime, for 44.1 kHz stereo at quality 4. FFmpeg decodes with
its native decoder and encodes with libvorbis.

| Machine                         | Decode | Encode |
|---------------------------------|-------:|-------:|
| Intel i5-7300U, SSE             |    539 |     54 |
| Intel i5-7300U, pure Go         |    388 |     52 |
| Intel i5-7300U, FFmpeg 9.1      |    508 |     66 |
| Raspberry Pi 5, NEON            |    432 |     40 |
| Raspberry Pi 5, FFmpeg 7.1      |    423 |     54 |
| Banana Pi BPI-F3, RVV           |     79 |      7 |
| Banana Pi BPI-F3, FFmpeg 6.1    |     57 |     10 |

### License

BSD-3-Clause, in [LICENSE](LICENSE). The encoder is ported from aoTuV (Copyright Aoyumi) and
libvorbis (Copyright Xiph.org Foundation), and the decoder follows libvorbis; their notices are
in LICENSE.
