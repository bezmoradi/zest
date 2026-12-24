package mcp

import (
	"bytes"
	"strings"
	"sync"

	"github.com/bezmoradi/zest/internal/adapters/hide"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	stderrTailBytes      = 4096
	maxTracedStderrBytes = 1 << 20
	stderrCapNote        = "[Zest traces no more of this server's standard error: it wrote more than 1 MiB]"
)

type stderrWatch struct {
	mu     sync.Mutex
	hidden *hide.Writer
	tail   []byte
	lines  *stderrLines
}

func newStderrWatch(server string, keys hide.Keys, tracer contracts.Tracer) *stderrWatch {
	w := &stderrWatch{}
	if tracer != nil {
		w.lines = &stderrLines{server: server, tracer: tracer}
	}
	w.hidden = keys.Writer(w.keep)
	return w
}

func (w *stderrWatch) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hidden.Write(p)
	return len(p), nil
}

func (w *stderrWatch) keep(p []byte) {
	w.tail = append(w.tail, p...)
	if extra := len(w.tail) - stderrTailBytes; extra > 0 {
		w.tail = w.tail[extra:]
	}
	if w.lines != nil {
		w.lines.add(p)
	}
}

func (w *stderrWatch) lastLine() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hidden.Flush()
	lines := strings.Split(string(bytes.TrimSpace(w.tail)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func (w *stderrWatch) end() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hidden.Flush()
	if w.lines != nil {
		w.lines.end()
	}
}

type stderrLines struct {
	server  string
	tracer  contracts.Tracer
	partial []byte
	traced  int
	capped  bool
}

func (s *stderrLines) add(p []byte) {
	if s.capped {
		return
	}
	s.partial = append(s.partial, p...)
	for !s.capped {
		i := bytes.IndexByte(s.partial, '\n')
		if i < 0 {
			break
		}
		s.line(s.partial[:i])
		s.partial = s.partial[i+1:]
	}
	if s.capped || len(s.partial) > stderrTailBytes {
		s.line(s.partial)
		s.partial = nil
	}
}

func (s *stderrLines) end() {
	if len(s.partial) > 0 {
		s.line(s.partial)
		s.partial = nil
	}
}

func (s *stderrLines) line(text []byte) {
	if s.capped {
		return
	}
	if s.traced += len(text) + 1; s.traced > maxTracedStderrBytes {
		s.capped = true
		s.tracer.Trace("mcp_stderr", "server", s.server, "line", stderrCapNote)
		return
	}
	s.tracer.Trace("mcp_stderr", "server", s.server, "line", string(text))
}
