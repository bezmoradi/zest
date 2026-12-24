package local

import (
	"bytes"
	"sync"

	"github.com/bezmoradi/zest/internal/core/execution/domain"
)

type capture struct {
	head    []byte
	headCap int
	ring    []byte
	ringCap int
	next    int
	full    bool
	total   int64
	breaks  int64
	open    bool
	copies  *fullCopy
}

type fullCopy struct {
	mu      sync.Mutex
	save    func([]byte)
	pending []byte
	saving  bool
}

func newCapture(limit int, copies *fullCopy) *capture {
	quarter := limit / 4
	return &capture{
		head:    make([]byte, 0, quarter),
		headCap: quarter,
		ring:    make([]byte, quarter),
		ringCap: quarter,
		copies:  copies,
	}
}

func (f *fullCopy) add(p []byte, cut bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.saving:
		f.save(p)
	case cut:
		f.saving = true
		f.save(append(f.pending, p...))
		f.pending = nil
	default:
		f.pending = append(f.pending, p...)
	}
}

func (c *capture) keep(p []byte) {
	if len(p) == 0 {
		return
	}
	c.total += int64(len(p))
	c.breaks += int64(bytes.Count(p, []byte("\n")))
	c.open = p[len(p)-1] != '\n'
	if c.copies != nil {
		c.copies.add(p, c.total > int64(c.headCap+c.ringCap))
	}
	rest := p
	if room := c.headCap - len(c.head); room > 0 {
		n := min(room, len(rest))
		c.head = append(c.head, rest[:n]...)
		rest = rest[n:]
	}
	if c.ringCap == 0 || len(rest) == 0 {
		return
	}
	if len(rest) >= c.ringCap {
		copy(c.ring, rest[len(rest)-c.ringCap:])
		c.next = 0
		c.full = true
		return
	}
	n := copy(c.ring[c.next:], rest)
	if n < len(rest) {
		copy(c.ring, rest[n:])
		c.full = true
	}
	c.next = (c.next + len(rest)) % c.ringCap
	if c.next == 0 {
		c.full = true
	}
}

func (c *capture) result() domain.Captured {
	var tail []byte
	if c.full {
		tail = append(append(tail, c.ring[c.next:]...), c.ring[:c.next]...)
	} else {
		tail = append(tail, c.ring[:c.next]...)
	}
	lines := c.breaks
	if c.open {
		lines++
	}
	return domain.Captured{Head: append([]byte(nil), c.head...), Tail: tail, Total: c.total, Lines: lines}
}
