package ansi

import (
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
		if hidden(r) {
			writeEscape(&b, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (Sanitizer) NewStream() contracts.SanitizerStream {
	return newStream()
}
