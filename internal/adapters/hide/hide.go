package hide

import (
	"bytes"
	"io"
)

const readChunk = 32 << 10

type Writer struct {
	secrets [][]byte
	mark    []byte
	keep    func([]byte)
	held    []byte
}

func NewWriter(secrets []string, mark string, keep func([]byte)) *Writer {
	w := &Writer{mark: []byte(mark), keep: keep}
	for _, s := range secrets {
		if s != "" {
			w.secrets = append(w.secrets, []byte(s))
		}
	}
	return w
}

func (w *Writer) Write(p []byte) {
	if len(w.secrets) == 0 {
		w.keep(p)
		return
	}
	data := append(w.held, p...)
	for _, s := range w.secrets {
		data = bytes.ReplaceAll(data, s, w.mark)
	}
	ready := len(data) - w.unfinished(data)
	w.held = append([]byte(nil), data[ready:]...)
	if ready > 0 {
		w.keep(data[:ready])
	}
}

func (w *Writer) unfinished(data []byte) int {
	longest := 0
	for _, s := range w.secrets {
		for n := min(len(s)-1, len(data)); n > longest; n-- {
			if bytes.HasSuffix(data, s[:n]) {
				longest = n
				break
			}
		}
	}
	return longest
}

func (w *Writer) Flush() {
	if len(w.held) > 0 {
		w.keep(w.held)
		w.held = nil
	}
}

func Bytes(data []byte, secrets []string, mark string) []byte {
	for _, s := range secrets {
		if s != "" && bytes.Contains(data, []byte(s)) {
			data = bytes.ReplaceAll(data, []byte(s), []byte(mark))
		}
	}
	return data
}

type reader struct {
	src   io.Reader
	w     *Writer
	ready []byte
	buf   []byte
	err   error
}

func NewReader(src io.Reader, secrets []string, mark string) io.Reader {
	r := &reader{src: src, buf: make([]byte, readChunk)}
	r.w = NewWriter(secrets, mark, func(p []byte) { r.ready = append(r.ready, p...) })
	if len(r.w.secrets) == 0 {
		return src
	}
	return r
}

func (r *reader) Read(p []byte) (int, error) {
	for len(r.ready) == 0 && r.err == nil {
		n, err := r.src.Read(r.buf)
		r.w.Write(r.buf[:n])
		if err != nil {
			r.w.Flush()
			r.err = err
		}
	}
	if len(r.ready) == 0 {
		return 0, r.err
	}
	n := copy(p, r.ready)
	r.ready = r.ready[n:]
	return n, nil
}
