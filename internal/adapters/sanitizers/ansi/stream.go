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
	maxStringBytes = 4096

	brailleBlank       = 0x2800
	zeroWidthNonJoiner = 0x200c
	zeroWidthJoiner    = 0x200d
	textPresentation   = 0xfe0e
	emojiPresentation  = 0xfe0f
)

type stream struct {
	parser  *xansi.Parser
	pending []byte
	seq     []byte
	cr      bool
	prose   bool
	out     strings.Builder
}

var _ contracts.SanitizerStream = (*stream)(nil)

func newStream(prose bool) *stream {
	return &stream{pending: make([]byte, 0, utf8.UTFMax), prose: prose}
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
	for s.parser != nil && inString(s.parser.State()) {
		s.abortString()
	}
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
	s.seq = s.seq[:0]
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
	s.seq = append(s.seq[:0], esc)
}

func (s *stream) inSequence(b byte) {
	if inString(s.parser.State()) {
		if b == '\n' || len(s.seq) >= maxStringBytes {
			s.abortString()
			s.feed(b)
			return
		}
		s.seq = append(s.seq, b)
		if b >= utf8.RuneSelf {
			return
		}
	} else if b >= utf8.RuneSelf {
		s.parser.Reset()
		s.seq = s.seq[:0]
		s.feed(b)
		return
	} else {
		s.seq = append(s.seq, b)
	}
	if s.parser.Advance(b) == parser.ExecuteAction && b != esc {
		s.control(b)
	}
	if s.parser.State() == parser.GroundState {
		s.seq = s.seq[:0]
	}
}

func (s *stream) abortString() {
	swallowed := append([]byte(nil), s.seq[1:]...)
	s.parser.Reset()
	s.seq = s.seq[:0]
	s.visible(esc)
	for _, b := range swallowed {
		s.feed(b)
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
	if hidden(r) && (!s.prose || !joiner(r)) {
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
	case r == brailleBlank:
		return true
	}
	return unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

func joiner(r rune) bool {
	switch r {
	case zeroWidthNonJoiner, zeroWidthJoiner, textPresentation, emojiPresentation:
		return true
	}
	return false
}
