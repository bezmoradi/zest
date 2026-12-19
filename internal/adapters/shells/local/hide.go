package local

import "bytes"

type hider struct {
	secrets [][]byte
	mark    []byte
	keep    func([]byte)
	held    []byte
}

func newHider(secrets []string, mark string, keep func([]byte)) *hider {
	h := &hider{mark: []byte(mark), keep: keep}
	for _, s := range secrets {
		if s != "" {
			h.secrets = append(h.secrets, []byte(s))
		}
	}
	return h
}

func (h *hider) write(p []byte) {
	if len(h.secrets) == 0 {
		h.keep(p)
		return
	}
	data := append(h.held, p...)
	for _, s := range h.secrets {
		data = bytes.ReplaceAll(data, s, h.mark)
	}
	ready := len(data) - h.unfinished(data)
	h.held = append([]byte(nil), data[ready:]...)
	if ready > 0 {
		h.keep(data[:ready])
	}
}

func (h *hider) unfinished(data []byte) int {
	longest := 0
	for _, s := range h.secrets {
		for n := min(len(s)-1, len(data)); n > longest; n-- {
			if bytes.HasSuffix(data, s[:n]) {
				longest = n
				break
			}
		}
	}
	return longest
}

func (h *hider) flush() {
	if len(h.held) > 0 {
		h.keep(h.held)
		h.held = nil
	}
}
