package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const maxSchemeLength = 32

type inlineWriter struct {
	look  *look
	out   []run
	plain strings.Builder
}

func (l *look) inlineRuns(text string, style lipgloss.Style) []run {
	w := inlineWriter{look: l}
	w.write(readMarks(text), 0, len(text), style)
	return w.out
}

func (w *inlineWriter) flush(style lipgloss.Style) {
	if w.plain.Len() > 0 {
		w.out = append(w.out, styledRun(w.plain.String(), style, webLinks(w.plain.String())))
		w.plain.Reset()
	}
}

func (w *inlineWriter) write(m inlineMarks, from, to int, style lipgloss.Style) {
	for i := from; i < to; {
		c := m.text[i]
		switch c {
		case '\\':
			if i+1 < to && isASCIIPunct(m.text[i+1]) {
				w.plain.WriteByte(m.text[i+1])
				i += 2
				continue
			}
		case '`':
			if content, end, ok := m.codeSpan(i); ok {
				w.flush(style)
				drawn := w.look.inText(screen.CodeWords, screen.Words, style)
				if w.look.marksCode(drawn, style) {
					content = "`" + content + "`"
				}
				code := styledRun(content, drawn, nil)
				code.verbatim = true
				w.out = append(w.out, code)
				i = end
				continue
			}
			n := runLength(m.text[i:to], '`')
			w.plain.WriteString(m.text[i : i+n])
			i += n
			continue
		case '!':
			if image, ok := m.link(i+1, to); ok {
				w.plain.WriteString(m.text[i:image.end])
				i = image.end
				continue
			}
		case '[':
			if link, ok := m.link(i, to); ok {
				w.flush(style)
				w.writeLink(m, link, style)
				i = link.end
				continue
			}
		case '<':
			if url, n, ok := autolink(m.text[i:to]); ok {
				w.flush(style)
				w.out = append(w.out, styledRun(url, style, addressLink(url, 0)))
				i += n
				continue
			}
		case '*', '_':
			if inner, end, doubled, ok := m.emphasis(i, to); ok {
				w.flush(style)
				inherited := w.look.inText(screen.Emphasis, screen.Words, style)
				if doubled {
					inherited = w.look.inText(screen.Strong, screen.Words, style)
				}
				w.write(readMarks(inner), 0, len(inner), inherited)
				i = end
				continue
			}
			n := runLength(m.text[i:to], c)
			w.plain.WriteString(m.text[i : i+n])
			i += n
			continue
		}
		w.plain.WriteByte(c)
		i++
	}
	w.flush(style)
}

func (w *inlineWriter) writeLink(m inlineMarks, link inlineLink, style lipgloss.Style) {
	label := m.text[link.labelFrom:link.labelTo]
	if label == "" || label == link.url {
		w.out = append(w.out, styledRun(link.url, style, addressLink(link.url, 0)))
		return
	}
	words := w.look.inText(screen.Link, screen.Label, style)
	if m.codeCrosses(link.labelFrom, link.labelTo) {
		w.write(readMarks(label), 0, len(label), words)
	} else {
		w.write(m, link.labelFrom, link.labelTo, words)
	}
	address := w.look.pattern(screen.Link, screen.Address).words
	w.out = append(w.out, styledRun(" ", style, nil), styledRun("("+link.url+")", address, addressLink(link.url, len("("))))
}

func isASCIIPunct(c byte) bool {
	return strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", c) >= 0
}

func runLength(text string, c byte) int {
	n := 0
	for n < len(text) && text[n] == c {
		n++
	}
	return n
}

func autolink(text string) (string, int, bool) {
	end := strings.IndexAny(text[1:], "> \n<") + 1
	if end <= 0 || text[end] != '>' {
		return "", 0, false
	}
	url := text[1:end]
	scheme, _, found := strings.Cut(url, ":")
	if !found || len(scheme) < 2 || len(scheme) > maxSchemeLength || !isSchemeName(scheme) {
		return "", 0, false
	}
	return url, end + 1, true
}

func isSchemeName(s string) bool {
	for i := range len(s) {
		c := s[i]
		letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		other := (c >= '0' && c <= '9') || c == '+' || c == '.' || c == '-'
		if !letter && (i == 0 || !other) {
			return false
		}
	}
	return true
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\n'
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}
