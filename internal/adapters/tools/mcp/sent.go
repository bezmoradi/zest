package mcp

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	hiddenMark         = "…"
	percentEscapeBytes = len("%2f")
	unicodeEscapeBytes = len(`\u002f`)
)

type valueKind int

const (
	ordinary valueKind = iota
	credential
)

type sentValue struct {
	text string
	kind valueKind
}

type stretch struct {
	start int
	end   int
}

type spelling struct {
	escapes string
	decode  func(text string) (string, int)
	sought  func(value string) string
}

var spellings = []spelling{
	{sought: func(value string) string { return value }},
	{escapes: "%+", decode: percentEscape, sought: func(value string) string { return strings.ReplaceAll(value, "+", " ") }},
	{escapes: `\`, decode: jsonEscape, sought: func(value string) string { return value }},
}

func percentEscape(text string) (string, int) {
	if text[0] == '+' {
		return " ", 1
	}
	if len(text) < percentEscapeBytes {
		return "", 0
	}
	var letter [1]byte
	if _, err := hex.Decode(letter[:], []byte(text[1:percentEscapeBytes])); err != nil {
		return "", 0
	}
	if letter[0] == '+' {
		return " ", percentEscapeBytes
	}
	return string(letter[:]), percentEscapeBytes
}

func jsonEscape(text string) (string, int) {
	if len(text) > 1 {
		if at := strings.IndexByte(`"\/bfnrt`, text[1]); at >= 0 {
			return "\"\\/\b\f\n\r\t"[at : at+1], 2
		}
	}
	first, ok := unicodeEscape(text)
	if !ok {
		return "", 0
	}
	if second, ok := unicodeEscape(text[unicodeEscapeBytes:]); ok {
		if pair := utf16.DecodeRune(first, second); pair != unicode.ReplacementChar {
			return string(pair), 2 * unicodeEscapeBytes
		}
	}
	return string(first), unicodeEscapeBytes
}

func unicodeEscape(text string) (rune, bool) {
	if len(text) < unicodeEscapeBytes || text[:2] != `\u` {
		return 0, false
	}
	var unit [2]byte
	if _, err := hex.Decode(unit[:], []byte(text[2:unicodeEscapeBytes])); err != nil {
		return 0, false
	}
	return rune(binary.BigEndian.Uint16(unit[:])), true
}

type escapeEnd struct {
	read   int
	source int
}

type reading struct {
	text    string
	escapes []escapeEnd
}

func (s spelling) read(text string) reading {
	var read strings.Builder
	read.Grow(len(text))
	var ends []escapeEnd
	for at := 0; at < len(text); {
		next := strings.IndexAny(text[at:], s.escapes)
		if next < 0 {
			read.WriteString(text[at:])
			break
		}
		read.WriteString(text[at : at+next])
		at += next
		letter, size := s.decode(text[at:])
		if size == 0 {
			letter, size = text[at:at+1], 1
		}
		read.WriteString(letter)
		at += size
		if size != len(letter) {
			ends = append(ends, escapeEnd{read: read.Len(), source: at})
		}
	}
	return reading{text: read.String(), escapes: ends}
}

func (r reading) source(at int) int {
	i, exact := slices.BinarySearchFunc(r.escapes, at, func(e escapeEnd, at int) int { return cmp.Compare(e.read, at) })
	if exact {
		return r.escapes[i].source
	}
	if i == 0 {
		return at
	}
	last := r.escapes[i-1]
	return last.source + at - last.read
}

func (r reading) find(text string, asWord bool) []stretch {
	var all []stretch
	for from := 0; ; {
		at := strings.Index(r.text[from:], text)
		if at < 0 {
			break
		}
		start, end := from+at, from+at+len(text)
		if asWord && inWord(r.text, start, end) {
			_, size := utf8.DecodeRuneInString(r.text[start:])
			from = start + size
			continue
		}
		from = end
		if last := len(all) - 1; last >= 0 && all[last].end == start {
			all[last].end = end
			continue
		}
		all = append(all, stretch{start, end})
	}
	for i, s := range all {
		all[i] = stretch{r.source(s.start), r.source(s.end)}
	}
	return all
}

func inWord(text string, start, end int) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:start])
	after, _ := utf8.DecodeRuneInString(text[end:])
	return wordRune(before) || wordRune(after) || insideNumber(text, start) || insideNumber(text, end)
}

func insideNumber(text string, at int) bool {
	point := at
	if at > 0 && text[at-1] == '.' {
		point = at - 1
	}
	return point > 0 && point < len(text)-1 && text[point] == '.' && digit(text[point-1]) && digit(text[point+1])
}

func digit(b byte) bool {
	return b >= '0' && b <= '9'
}

func wordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

func joined(all []stretch) []stretch {
	slices.SortFunc(all, func(a, b stretch) int { return cmp.Compare(a.start, b.start) })
	var out []stretch
	for _, s := range all {
		if last := len(out) - 1; last >= 0 && s.start <= out[last].end {
			out[last].end = max(out[last].end, s.end)
			continue
		}
		out = append(out, s)
	}
	return out
}

func hideIn(ctx context.Context, text string, values []sentValue, kept []string) string {
	var found, whole []stretch
	for _, s := range spellings {
		read := reading{text: text}
		if s.decode != nil {
			if !strings.ContainsAny(text, s.escapes) {
				continue
			}
			read = s.read(text)
		}
		for _, v := range values {
			if ctx.Err() != nil {
				return hiddenMark
			}
			found = append(found, read.find(s.sought(v.text), v.kind == ordinary)...)
		}
		for _, part := range kept {
			whole = append(whole, read.find(s.sought(part), false)...)
		}
	}
	whole = joined(whole)
	found = slices.DeleteFunc(found, func(s stretch) bool { return within(whole, s) })
	if len(found) == 0 {
		return text
	}
	var out strings.Builder
	from := 0
	for _, s := range joined(found) {
		out.WriteString(text[from:s.start] + hiddenMark)
		from = s.end
	}
	out.WriteString(text[from:])
	return out.String()
}

func within(whole []stretch, s stretch) bool {
	i, exact := slices.BinarySearchFunc(whole, s.start, func(w stretch, start int) int { return cmp.Compare(w.start, start) })
	if !exact {
		i--
	}
	return i >= 0 && s.end <= whole[i].end
}
