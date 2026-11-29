package vorbis

import (
	"errors"
	"io"
)

// Writer writes an Ogg Vorbis stream.
type Writer struct {
	w   io.Writer
	enc *Encoder
	pw  pageWriter
	err error
}

// NewWriter returns a Writer that encodes to w and writes the header pages.
func NewWriter(w io.Writer, o Options) (*Writer, error) {
	enc, err := NewEncoder(o)
	if err != nil {
		return nil, err
	}

	wr := &Writer{w: w, enc: enc, pw: pageWriter{serial: o.Serial}}

	for _, h := range enc.Headers() {
		wr.pw.packetIn(h, 0, false)
	}

	for pg := wr.pw.flush(); pg != nil; pg = wr.pw.flush() {
		if _, err := w.Write(pg); err != nil {
			return nil, err
		}
	}

	return wr, nil
}

// Write encodes interleaved samples and returns the number of samples consumed.
func (w *Writer) Write(pcm []float32) (int, error) {
	if w.err != nil {
		return 0, w.err
	}

	packets, err := w.enc.Encode(pcm)
	if err != nil {
		return 0, err
	}

	if err := w.packets(packets, false); err != nil {
		return 0, err
	}

	return len(pcm), nil
}

// Close flushes the encoder and writes the last pages.
func (w *Writer) Close() error {
	if w.err != nil {
		if errors.Is(w.err, errEncoderDone) {
			return nil
		}

		return w.err
	}

	packets, err := w.enc.Flush()
	if err != nil {
		return err
	}

	if err := w.packets(packets, true); err != nil {
		return err
	}

	w.err = errEncoderDone

	return nil
}

func (w *Writer) packets(packets []Packet, last bool) error {
	for i, p := range packets {
		w.pw.packetIn(p.Data, p.Granule, last && i == len(packets)-1)

		for pg := w.pw.pageOut(); pg != nil; pg = w.pw.pageOut() {
			if _, err := w.w.Write(pg); err != nil {
				w.err = err

				return err
			}
		}
	}

	return nil
}
