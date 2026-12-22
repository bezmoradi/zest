package mcp

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	hiddenMark         = "…"
	percentEscapeBytes = 3
	unicodeEscapeBytes = 6
)

type secret struct {
	text      string
	wholeWord bool
	letters   []spellings
	starts    [256]bool
}

type spellings struct {
	exact   []string
	anyCase []string
}

type stretch struct {
	start int
	end   int
}

func newSecret(text string, wholeWord bool) secret {
	s := secret{text: text, wholeWord: wholeWord}
	for rest := text; rest != ""; {
		r, size := utf8.DecodeRuneInString(rest)
		s.letters = append(s.letters, spell(r, rest[:size]))
		rest = rest[size:]
	}
	s.starts['%'], s.starts['\\'] = true, true
	for _, way := range s.letters[0].exact {
		s.starts[way[0]] = true
	}
	return s
}

func spell(r rune, written string) spellings {
	var percent, escaped strings.Builder
	for i := range len(written) {
		fmt.Fprintf(&percent, "%%%02x", written[i])
	}
	for _, unit := range utf16.Encode([]rune{r}) {
		fmt.Fprintf(&escaped, `\u%04x`, unit)
	}
	ways := spellings{exact: []string{written}, anyCase: []string{percent.String(), escaped.String()}}
	if quoted := strconv.Quote(written); quoted[1:len(quoted)-1] != written {
		ways.exact = append(ways.exact, quoted[1:len(quoted)-1])
	}
	switch r {
	case ' ':
		ways.exact = append(ways.exact, "+")
	case '/':
		ways.exact = append(ways.exact, `\/`)
	}
	return ways
}

func (w spellings) ends(text string, starts, ends []int) []int {
	for _, at := range starts {
		for _, way := range w.exact {
			if strings.HasPrefix(text[at:], way) {
				ends = append(ends, at+len(way))
			}
		}
		if at == len(text) || text[at] != '%' && text[at] != '\\' {
			continue
		}
		for _, way := range w.anyCase {
			if end := at + len(way); end <= len(text) && strings.EqualFold(text[at:end], way) {
				ends = append(ends, end)
			}
		}
	}
	return ends
}

func (s secret) found(text string) []stretch {
	var all []stretch
	var starts, ends []int
	for at := range len(text) {
		if !s.starts[text[at]] {
			continue
		}
		starts = append(starts[:0], at)
		for _, letter := range s.letters {
			ends = letter.ends(text, starts, ends[:0])
			starts, ends = ends, starts
			if len(starts) == 0 {
				break
			}
		}
		if len(starts) == 0 {
			continue
		}
		end := slices.Max(starts)
		if !s.wholeWord || !inWord(text, at, end) {
			all = append(all, stretch{at, end})
		}
	}
	return all
}

func inWord(text string, start, end int) bool {
	after, _ := utf8.DecodeRuneInString(text[end:])
	return wordRune(after) || endsInWord(text[:start]) || insidePercentEscape(text, start) || insideNumber(text, start) || insideNumber(text, end)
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

func insidePercentEscape(text string, start int) bool {
	if start == 0 || text[start-1] != '%' || len(text) < start+percentEscapeBytes-1 {
		return false
	}
	_, err := strconv.ParseUint(text[start:start+percentEscapeBytes-1], 16, 8)
	return err == nil
}

func endsInWord(text string) bool {
	if at := len(text) - percentEscapeBytes; at >= 0 && text[at] == '%' {
		if b, err := strconv.ParseUint(text[at+1:], 16, 8); err == nil {
			return b >= utf8.RuneSelf || wordRune(rune(b))
		}
	}
	if at := len(text) - unicodeEscapeBytes; at >= 0 && text[at:at+2] == `\u` {
		if unit, err := strconv.ParseUint(text[at+2:], 16, 16); err == nil {
			return wordRune(rune(unit))
		}
	}
	if at := len(text) - 2; at >= 0 && text[at] == '\\' {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	return wordRune(last)
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

func joined(all []stretch) []stretch {
	slices.SortFunc(all, func(a, b stretch) int { return cmp.Compare(a.start, b.start) })
	var out []stretch
	for _, s := range all {
		if last := len(out) - 1; last >= 0 && s.start < out[last].end {
			out[last].end = max(out[last].end, s.end)
			continue
		}
		out = append(out, s)
	}
	return out
}

func hideIn(text string, secrets, shown []secret) string {
	var kept, hidden []stretch
	for _, s := range shown {
		kept = append(kept, s.found(text)...)
	}
	kept = joined(kept)
	for _, s := range secrets {
		for _, at := range s.found(text) {
			if !within(kept, at) {
				hidden = append(hidden, at)
			}
		}
	}
	if len(hidden) == 0 {
		return text
	}
	var out strings.Builder
	from := 0
	for _, at := range joined(hidden) {
		out.WriteString(text[from:at.start] + hiddenMark)
		from = at.end
	}
	out.WriteString(text[from:])
	return out.String()
}

func within(kept []stretch, at stretch) bool {
	i, exact := slices.BinarySearchFunc(kept, at.start, func(k stretch, start int) int { return cmp.Compare(k.start, start) })
	if !exact {
		i--
	}
	return i >= 0 && at.end <= kept[i].end
}
