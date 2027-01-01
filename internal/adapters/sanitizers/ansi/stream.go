package ansi

import (
	"fmt"
	"slices"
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

	arabicNumberSign        = 0x0600
	arabicNumberMarkAbove   = 0x0605
	arabicEndOfAyah         = 0x06dd
	arabicDisputedEndOfAyah = 0x08e2
)

type mark struct {
	set   bool
	state parser.State
	cr    bool
	skip  bool
	rank  int
}

type window struct {
	bytes   []byte
	marks   []mark
	parsers []*xansi.Parser
}

func (w *window) at(i int) mark {
	if i < len(w.marks) {
		return w.marks[i]
	}
	return mark{}
}

func (w *window) mark(i int) *mark {
	for len(w.marks) <= i {
		w.marks = append(w.marks, mark{})
	}
	return &w.marks[i]
}

func (w *window) truncate() {
	w.bytes, w.marks = w.bytes[:0], w.marks[:0]
}

func (w *window) parser() *xansi.Parser {
	if n := len(w.parsers); n > 0 {
		p := w.parsers[n-1]
		w.parsers = w.parsers[:n-1]
		p.Reset()
		return p
	}
	p := xansi.NewParser()
	p.SetDataSize(parserDataSize)
	return p
}

func (w *window) release(p *xansi.Parser) {
	if p != nil {
		w.parsers = append(w.parsers, p)
	}
}

type printed struct {
	pos    int
	text   string
	hidden int
}

type cursor struct {
	out    int
	hidden int
}

type stream struct {
	parser    *xansi.Parser
	pending   []byte
	win       *window
	from      int
	kept      int
	ordinal   int
	skipped   int
	low       []printed
	high      []printed
	matched   bool
	rankAt    int
	recording bool
	root      bool
	cr        bool
	prose     bool
	hidden    int
	held      heldRunes
	out       strings.Builder
}

const newByte = -1

var _ contracts.SanitizerStream = (*stream)(nil)

func newStream(prose bool) *stream {
	return &stream{pending: make([]byte, 0, utf8.UTFMax), win: &window{}, from: -1, skipped: -1, root: true, prose: prose}
}

func (s *stream) replay() *stream {
	return &stream{win: s.win, from: -1, skipped: -1, recording: true, prose: s.prose}
}

func (s *stream) Write(p []byte) string {
	s.out.Reset()
	for _, b := range p {
		s.feed(b, newByte)
	}
	return s.out.String()
}

func (s *stream) Hidden() int {
	return s.hidden
}

func (s *stream) Flush() string {
	s.out.Reset()
	for s.parser != nil && inString(s.parser.State()) {
		s.abortString(len(s.win.bytes))
	}
	for len(s.pending) > 0 {
		s.invalidPending(newByte)
	}
	s.release()
	if s.cr {
		s.cr = false
		s.visible('\r')
	}
	if s.parser != nil {
		s.parser.Reset()
	}
	s.dropWindow()
	return s.out.String()
}

func (s *stream) feed(b byte, pos int) {
	if s.parser != nil && s.parser.State() != parser.GroundState {
		start := cursor{out: s.out.Len(), hidden: s.hidden}
		if s.cr {
			s.cr = false
			if b == '\n' {
				s.out.WriteByte('\n')
				s.skipped = s.place(b, pos)
				s.win.mark(s.skipped).skip = true
				return
			}
			s.visible('\r')
		}
		s.inSequence(b, pos, start)
		return
	}
	if s.cr {
		s.cr = false
		if b == '\n' {
			s.out.WriteByte('\n')
			return
		}
		s.visible('\r')
	}
	if len(s.pending) > 0 || b >= utf8.RuneSelf {
		s.pending = append(s.pending, b)
		s.decodePending(pos)
		return
	}
	if b == esc {
		s.startSequence(pos)
		return
	}
	s.control(b)
}

func (s *stream) startSequence(pos int) {
	s.releaseBefore(esc)
	if s.parser == nil {
		s.parser = s.win.parser()
	}
	s.parser.Advance(esc)
	s.dropWindow()
	s.from = s.keep(esc, pos)
	s.hidden++
	if s.recording {
		s.record(s.from, cursor{out: s.out.Len(), hidden: s.hidden - 1})
	}
}

func (s *stream) keep(b byte, pos int) int {
	s.kept++
	if s.recording {
		s.ordinal++
	}
	return s.place(b, pos)
}

func (s *stream) place(b byte, pos int) int {
	if pos != newByte {
		return pos
	}
	s.win.bytes = append(s.win.bytes, b)
	return len(s.win.bytes) - 1
}

func (s *stream) record(i int, start cursor) {
	state := s.parser.State()
	c := s.win.mark(i)
	s.matched, s.rankAt = c.set && c.state == state && c.cr == s.cr && !c.skip, c.rank
	*c = mark{set: true, state: state, cr: s.cr, rank: s.ordinal}
	if s.out.Len() != start.out || s.hidden != start.hidden {
		s.high = append(s.high, printed{pos: i, text: s.out.String()[start.out:], hidden: s.hidden - start.hidden})
	}
}

func (s *stream) dropWindow() {
	if s.root {
		s.win.truncate()
	}
	s.from, s.kept, s.skipped, s.recording = -1, 0, -1, !s.root
	if s.low != nil || len(s.high) > 0 {
		s.low, s.high = nil, s.high[:0]
	}
}

func (s *stream) inSequence(b byte, pos int, start cursor) {
	switch readingOf(s.parser.State(), b, s.kept) {
	case aborts:
		s.abortString(s.end(pos))
		s.feed(b, pos)
	case resets:
		s.parser.Reset()
		s.dropWindow()
		s.feed(b, pos)
	case keptAside:
		i := s.keep(b, pos)
		if s.recording {
			s.record(i, start)
		}
	case goesOn:
		s.advance(b, s.keep(b, pos), start)
	}
}

func (s *stream) advance(b byte, i int, start cursor) {
	if printsControl(s.parser.Advance(b), b) {
		s.control(b)
	}
	if s.parser.State() == parser.GroundState {
		s.dropWindow()
		return
	}
	if s.recording {
		s.record(i, start)
	}
}

func (s *stream) end(pos int) int {
	if pos == newByte {
		return len(s.win.bytes)
	}
	return pos
}

func (s *stream) abortString(end int) {
	s.hidden--
	s.visible(esc)
	r := s.replay()
	for p := s.from + 1; p < end; p++ {
		if s.win.at(p).skip {
			continue
		}
		r.matched = false
		r.feed(s.win.bytes[p], p)
		if r.matched && r.from >= 0 && p >= s.skipped {
			last := s.win.at(end - 1)
			s.emit(r.out.String(), r.hidden)
			s.resume(r, p)
			s.cr = last.cr && !last.skip
			s.win.release(r.parser)
			return
		}
	}
	s.emit(r.out.String(), r.hidden)
	s.adopt(r)
}

func (s *stream) emit(text string, hidden int) {
	s.out.WriteString(text)
	s.hidden += hidden
}

func (s *stream) resume(r *stream, at int) {
	for len(s.low) > 0 && s.low[len(s.low)-1].pos <= at {
		s.low = s.low[:len(s.low)-1]
	}
	if len(s.low) == 0 {
		cut := 0
		for cut < len(s.high) && s.high[cut].pos <= at {
			cut++
		}
		s.high = s.high[cut:]
	}
	for _, e := range slices.Backward(s.low) {
		s.emit(e.text, e.hidden)
	}
	for _, e := range s.high {
		s.emit(e.text, e.hidden)
	}
	for _, e := range slices.Backward(r.high) {
		s.low = append(s.low, e)
	}
	s.low = append(s.low, r.low...)
	for i := r.from; i <= at; i++ {
		if c := s.win.mark(i); c.set && !c.skip {
			c.rank = r.rankAt - (r.ordinal - c.rank)
		}
	}
	s.from, s.kept, s.skipped = r.from, r.kept+s.ordinal-r.rankAt, r.skipped
}

func (s *stream) adopt(r *stream) {
	s.win.release(s.parser)
	s.parser, s.pending, s.cr, s.from, s.kept, s.ordinal, s.skipped, s.recording, s.low, s.high = r.parser, r.pending, r.cr, r.from, r.kept, r.ordinal, r.skipped, r.recording, r.low, r.high
	if s.root && s.from < 0 {
		s.win.truncate()
		s.recording = false
	}
}

func (s *stream) decodePending(pos int) {
	if !utf8.FullRune(s.pending) {
		return
	}
	r, size := utf8.DecodeRune(s.pending)
	if r == utf8.RuneError && size == 1 {
		s.invalidPending(pos)
		return
	}
	s.pending = s.pending[:0]
	s.rune(r)
}

func (s *stream) invalidPending(pos int) {
	var rest [utf8.UTFMax]byte
	n := copy(rest[:], s.pending[1:])
	s.pending = s.pending[:0]
	s.release()
	s.out.WriteRune(utf8.RuneError)
	for _, b := range rest[:n] {
		s.feed(b, pos)
	}
}

func (s *stream) control(b byte) {
	s.releaseBefore(rune(b))
	switch {
	case (b >= ' ' && b < 0x7f) || b == '\t' || b == '\n':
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
	if s.holds(r) {
		return
	}
	s.releaseBefore(r)
	if hidden(r) && (!s.prose || !shownInProse(r)) {
		s.visible(r)
		return
	}
	s.out.WriteRune(r)
}

func (s *stream) visible(r rune) {
	s.hidden++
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

func shownInProse(r rune) bool {
	return joiner(r) || visibleArabicSign(r)
}

func joiner(r rune) bool {
	switch r {
	case zeroWidthNonJoiner, zeroWidthJoiner, textPresentation, emojiPresentation:
		return true
	}
	return false
}

func visibleArabicSign(r rune) bool {
	return r >= arabicNumberSign && r <= arabicNumberMarkAbove || r == arabicEndOfAyah || r == arabicDisputedEndOfAyah
}
