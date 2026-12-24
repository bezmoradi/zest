package ansi

import (
	"fmt"
	"iter"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const maxStackedMarks = 2

type Sanitizer struct{}

var _ contracts.Sanitizer = Sanitizer{}

func New() contracts.Sanitizer {
	return Sanitizer{}
}

func (Sanitizer) Sanitize(text string) string {
	s := newStream(false)
	return s.Write([]byte(text)) + s.Flush()
}

func (z Sanitizer) Prose(text string) string {
	out, _ := z.ProseCounted(text)
	return out
}

func (Sanitizer) ProseCounted(text string) (string, int) {
	s := newStream(true)
	out := s.Write([]byte(text)) + s.Flush()
	return out, s.hidden
}

func (Sanitizer) Reveal(text string) string {
	var b strings.Builder
	marks := 0
	for word := range words(text) {
		mixed := mixedScripts(word)
		for len(word) > 0 {
			r, size := utf8.DecodeRuneInString(word)
			if r == utf8.RuneError && size == 1 {
				fmt.Fprintf(&b, `\x%02x`, word[0])
				word = word[size:]
				marks = 0
				continue
			}
			word = word[size:]
			if unicode.In(r, unicode.Mn, unicode.Me) {
				marks++
			} else {
				marks = 0
			}
			if hidden(r) || foreignSpace(r) || marks > maxStackedMarks || (mixed && lookAlike(r)) {
				writeEscape(&b, r)
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

var lineBreaks = strings.NewReplacer("\n", `\u000a`, "\t", `\u0009`)

func (z Sanitizer) RevealLine(text string) string {
	return lineBreaks.Replace(z.Reveal(text))
}

func (z Sanitizer) RevealDiff(diff, path string) string {
	header := "--- " + path + "\n+++ " + path + "\n"
	rest, ok := strings.CutPrefix(diff, header)
	if !ok {
		return z.Reveal(diff)
	}
	shown := z.RevealLine(path)
	return "--- " + shown + "\n+++ " + shown + "\n" + z.Reveal(rest)
}

func (Sanitizer) Width(text string) int {
	return ansi.StringWidth(text)
}

func (Sanitizer) NewStream() contracts.SanitizerStream {
	return newStream(false)
}

func (Sanitizer) NewProseStream() contracts.SanitizerStream {
	return newStream(true)
}

func words(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for len(text) > 0 {
			inWord := wordRune(text)
			end := 0
			for end < len(text) && wordRune(text[end:]) == inWord {
				_, size := utf8.DecodeRuneInString(text[end:])
				end += size
			}
			if !yield(text[:end]) {
				return
			}
			text = text[end:]
		}
	}
}

func wordRune(text string) bool {
	r, size := utf8.DecodeRuneInString(text)
	if r == utf8.RuneError && size == 1 {
		return false
	}
	return unicode.In(r, unicode.L, unicode.M, unicode.Digit)
}

func mixedScripts(word string) bool {
	latin, other := false, false
	for _, r := range word {
		switch {
		case r < utf8.RuneSelf && unicode.IsLetter(r):
			latin = true
		case lookAlike(r):
			other = true
		}
	}
	return latin && other
}

func lookAlike(r rune) bool {
	return unicode.IsLetter(r) && unicode.In(r, unicode.Cyrillic, unicode.Greek, unicode.Armenian, unicode.Cherokee, unicode.Common)
}

func foreignSpace(r rune) bool {
	return r != ' ' && unicode.Is(unicode.Zs, r)
}
