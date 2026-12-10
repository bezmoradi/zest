package ansi

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

type Sanitizer struct{}

var _ contracts.Sanitizer = Sanitizer{}

func New() contracts.Sanitizer {
	return Sanitizer{}
}

func (Sanitizer) Sanitize(text string) string {
	s := newStream()
	return s.Write([]byte(text)) + s.Flush()
}

func (Sanitizer) Reveal(text string) string {
	var b strings.Builder
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		text = text[size:]
		switch {
		case r == '\t' || r == '\n':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f || hidden(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (Sanitizer) NewStream() contracts.SanitizerStream {
	return newStream()
}
