package hide

import (
	"bytes"
	"io"
	"slices"
)

const readChunk = 32 << 10

type Escapes func(state, b byte, length int) (next byte, shown, opened bool)

type Keys struct {
	Secrets func() []string
	Mark    string
	Escapes Escapes
}

type Writer struct {
	keys     Keys
	secrets  [][]byte
	mark     []byte
	trackers []*tracker
	keep     func([]byte)
	held     []byte
}

func (k Keys) known() []string {
	if k.Secrets == nil {
		return nil
	}
	return k.Secrets()
}

func (k Keys) Writer(keep func([]byte)) *Writer {
	w := &Writer{keys: k, mark: []byte(k.Mark), keep: keep}
	w.learn()
	return w
}

func (w *Writer) learn() {
	for _, s := range w.keys.known() {
		if s == "" || slices.ContainsFunc(w.secrets, func(known []byte) bool { return string(known) == s }) {
			continue
		}
		w.secrets = append(w.secrets, []byte(s))
		w.trackers = append(w.trackers, w.keys.tracker(s))
	}
}

func (w *Writer) Write(p []byte) {
	w.learn()
	if len(w.secrets) == 0 {
		w.keep(p)
		return
	}
	data, held := w.replace(append(w.held, p...))
	held = min(held, len(data)-w.unfinished(data))
	for _, t := range w.trackers {
		t.forget(held)
	}
	if held > 0 {
		w.keep(data[:held])
	}
	w.held = append(data[:0], data[held:]...)
}

func (w *Writer) replace(data []byte) ([]byte, int) {
	for _, s := range w.secrets {
		if bytes.Contains(data, s) {
			data = bytes.ReplaceAll(data, s, w.mark)
			w.restart()
		}
	}
	unfinished := len(data)
	for i := 0; i < len(w.trackers); i++ {
		if found := w.trackers[i].scan(data); len(found) > 0 {
			data = cutOut(data, found, w.mark)
			w.restart()
			unfinished, i = len(data), -1
			continue
		}
		unfinished = min(unfinished, w.trackers[i].unfinished())
	}
	return data, unfinished
}

func (w *Writer) restart() {
	for _, t := range w.trackers {
		t.restart()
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
	w.restart()
}

func (k Keys) Bytes(data []byte) []byte {
	data, _ = k.Writer(nil).replace(data)
	return data
}

func (k Keys) Longest() int {
	longest := longestSplit
	for _, s := range k.known() {
		longest = max(longest, len(s))
	}
	return longest
}

func (k Keys) Before(data []byte, limit int) int {
	if len(data) <= limit {
		return len(data)
	}
	cut := limit
	for _, s := range k.known() {
		if s == "" {
			continue
		}
		from := max(limit-len(s)+1, 0)
		if at := bytes.Index(data[from:], []byte(s)); at >= 0 {
			cut = min(cut, from+at)
		}
		for _, split := range k.tracker(s).scan(data) {
			if split.start < limit && split.end > limit {
				cut = min(cut, split.start)
			}
		}
	}
	return cut
}

type reader struct {
	src   io.Reader
	w     *Writer
	ready []byte
	buf   []byte
	err   error
}

func (k Keys) Reader(src io.Reader) io.Reader {
	r := &reader{src: src, buf: make([]byte, readChunk)}
	r.w = k.Writer(func(p []byte) { r.ready = append(r.ready, p...) })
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
