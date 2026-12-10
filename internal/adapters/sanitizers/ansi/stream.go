package ansi

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	xansi "github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	esc            = 0x1b
	parserDataSize = 256
)

type stream struct {
	parser  *xansi.Parser
	pending []byte
	cr      bool
	out     strings.Builder
}

var _ contracts.SanitizerStream = (*stream)(nil)

func newStream() *stream {
	return &stream{pending: make([]byte, 0, utf8.UTFMax)}
}

func (s *stream) Write(p []byte) string {
	s.out.Reset()
	for _, b := range p {
		s.feed(b)
	}
	return s.out.String()
}

func (s *stream) Flush() string {
	s.out.Reset()
	for len(s.pending) > 0 {
		s.invalidPending()
	}
	if s.cr {
		s.cr = false
		s.visible('\r')
	}
	if s.parser != nil {
		s.parser.Reset()
	}
	return s.out.String()
}

func (s *stream) feed(b byte) {
	if s.cr {
		s.cr = false
		if b == '\n' {
			s.out.WriteByte('\n')
			return
		}
		s.visible('\r')
	}
	if s.parser != nil && s.parser.State() != parser.GroundState {
		s.inSequence(b)
		return
	}
	if len(s.pending) > 0 || b >= utf8.RuneSelf {
		s.pending = append(s.pending, b)
		s.decodePending()
		return
	}
	if b == esc {
		s.startSequence()
		return
	}
	s.control(b)
}

func (s *stream) startSequence() {
	if s.parser == nil {
		s.parser = xansi.NewParser()
		s.parser.SetDataSize(parserDataSize)
	}
	s.parser.Advance(esc)
}

func (s *stream) inSequence(b byte) {
	if b >= utf8.RuneSelf {
		if inString(s.parser.State()) {
			return
		}
		s.parser.Reset()
		s.feed(b)
		return
	}
	if s.parser.Advance(b) == parser.ExecuteAction && b != esc {
		s.control(b)
	}
}

func inString(state parser.State) bool {
	switch state {
	case parser.OscStringState, parser.DcsStringState, parser.SosStringState, parser.PmStringState, parser.ApcStringState:
		return true
	}
	return false
}

func (s *stream) decodePending() {
	if !utf8.FullRune(s.pending) {
		return
	}
	r, size := utf8.DecodeRune(s.pending)
	if r == utf8.RuneError && size == 1 {
		s.invalidPending()
		return
	}
	s.pending = s.pending[:0]
	s.rune(r)
}

func (s *stream) invalidPending() {
	var rest [utf8.UTFMax]byte
	n := copy(rest[:], s.pending[1:])
	s.pending = s.pending[:0]
	s.out.WriteRune(utf8.RuneError)
	for _, b := range rest[:n] {
		s.feed(b)
	}
}

func (s *stream) control(b byte) {
	switch {
	case b == '\t' || b == '\n':
		s.out.WriteByte(b)
	case b == '\r':
		s.cr = true
	case hidden(rune(b)):
		s.visible(rune(b))
	default:
		s.out.WriteByte(b)
	}
}

func (s *stream) rune(r rune) {
	if hidden(r) {
		s.visible(r)
		return
	}
	s.out.WriteRune(r)
}

func (s *stream) visible(r rune) {
	writeEscape(&s.out, r)
}

func writeEscape(b *strings.Builder, r rune) {
	if r > 0xffff {
		fmt.Fprintf(b, `\U%08x`, r)
		return
	}
	fmt.Fprintf(b, `\u%04x`, r)
}

func hidden(r rune) bool {
	switch {
	case r < 0x20 && r != '\t' && r != '\n':
		return true
	case r >= 0x7f && r <= 0x9f:
		return true
	case r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef:
		return true
	case r == 0x115f, r == 0x1160, r == 0x3164, r == 0xffa0:
		return true
	}
	return unicode.Is(unicode.Cf, r)
}
