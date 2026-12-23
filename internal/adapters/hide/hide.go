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
	return &Writer{secrets: known(secrets), mark: []byte(mark), keep: keep}
}

func known(secrets []string) [][]byte {
	var out [][]byte
	for _, s := range secrets {
		if s != "" {
			out = append(out, []byte(s))
		}
	}
	return out
}

func (w *Writer) Write(p []byte) {
	if len(w.secrets) == 0 {
		w.keep(p)
		return
	}
	data := replaceWhole(append(w.held, p...), w.secrets, w.mark)
	data, held := replaceSplit(data, w.secrets, w.mark)
	held = min(held, len(data)-w.unfinished(data))
	w.held = append([]byte(nil), data[held:]...)
	if held > 0 {
		w.keep(data[:held])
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
	list := known(secrets)
	data, _ = replaceSplit(replaceWhole(data, list, []byte(mark)), list, []byte(mark))
	return data
}

func Longest(secrets []string) int {
	longest := longestSplit
	for _, s := range secrets {
		longest = max(longest, len(s))
	}
	return longest
}

func Before(data []byte, limit int, secrets []string) int {
	if len(data) <= limit {
		return len(data)
	}
	cut := limit
	for _, s := range known(secrets) {
		from := max(limit-len(s)+1, 0)
		if at := bytes.Index(data[from:], s); at >= 0 {
			cut = min(cut, from+at)
		}
		found, _ := splits(data, s)
		for _, split := range found {
			if split.start < limit && split.end > limit {
				cut = min(cut, split.start)
			}
		}
	}
	return cut
}

func replaceWhole(data []byte, secrets [][]byte, mark []byte) []byte {
	for _, s := range secrets {
		if bytes.Contains(data, s) {
			data = bytes.ReplaceAll(data, s, mark)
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
