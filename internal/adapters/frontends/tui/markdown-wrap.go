package tui

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

type piece struct {
	text string
	from int
}

type spanWrapper struct {
	spans []span
	width int
	rows  []string
	row   []piece
	used  int
	word  []piece
}

func wrapSpans(spans []span, width int) []string {
	return (&spanWrapper{spans: spans, width: max(width, 1)}).wrap()
}

func (w *spanWrapper) wrap() []string {
	for i, s := range w.spans {
		for j, line := range strings.Split(s.text, "\n") {
			if j > 0 {
				w.flushWord()
				w.endRow()
			}
			w.addLine(line, i)
		}
	}
	w.flushWord()
	w.endRow()
	return w.rows
}

func (w *spanWrapper) addLine(line string, from int) {
	for line != "" {
		cut := strings.IndexByte(line, ' ')
		if cut == 0 {
			spaces := len(line) - len(strings.TrimLeft(line, " "))
			w.flushWord()
			w.addSpaces(line[:spaces], from)
			line = line[spaces:]
			continue
		}
		if cut < 0 {
			cut = len(line)
		}
		for i, unit := range breakUnits(line[:cut]) {
			if i > 0 {
				w.flushWord()
			}
			w.word = append(w.word, piece{unit, from})
		}
		line = line[cut:]
	}
}

const (
	neverStartsRow = "、。，．！？：；）」』】〉》〕］｝ー々〜…ぁぃぅぇぉっゃゅょァィゥェォッャュョ"
	neverEndsRow   = "（「『【〈《〔［｛"
)

func breakUnits(word string) []string {
	if !strings.ContainsFunc(word, func(r rune) bool { return r > unicode.MaxASCII }) {
		return []string{word}
	}
	var units []string
	start, at := 0, 0
	before := ""
	for at < len(word) {
		letter, _ := ansi.FirstGraphemeCluster(word[at:], ansi.GraphemeWidth)
		breaks := wrapsAlone(before) || wrapsAlone(letter)
		if at > 0 && breaks && !strings.Contains(neverStartsRow, letter) && !strings.Contains(neverEndsRow, before) {
			units = append(units, word[start:at])
			start = at
		}
		before = letter
		at += len(letter)
	}
	return append(units, word[start:])
}

func wrapsAlone(letter string) bool {
	first, _ := utf8.DecodeRuneInString(letter)
	return cellWidth(letter) > 1 && !unicode.Is(unicode.Hangul, first)
}

func (w *spanWrapper) addSpaces(spaces string, from int) {
	if w.used == 0 {
		return
	}
	if w.used+len(spaces) > w.width {
		w.endRow()
		return
	}
	w.row = append(w.row, piece{spaces, from})
	w.used += len(spaces)
}

func (w *spanWrapper) flushWord() {
	size := 0
	for _, p := range w.word {
		size += cellWidth(p.text)
	}
	if size == 0 {
		w.word = nil
		return
	}
	if w.used > 0 && w.used+size > w.width && (size <= w.width || !w.wordHasSeparator()) {
		w.endRow()
	}
	for _, p := range w.word {
		w.place(p)
	}
	w.word = nil
}

func (w *spanWrapper) place(p piece) {
	for p.text != "" {
		room := w.width - w.used
		if size := cellWidth(p.text); size <= room {
			w.row = append(w.row, p)
			w.used += size
			return
		}
		head := cellTruncate(p.text, room, "")
		if cut := separatorCut(head); cut != "" || w.used > 0 {
			head = cut
		}
		if head == "" || !strings.HasPrefix(p.text, head) {
			if w.used > 0 {
				w.endRow()
				continue
			}
			_, n := utf8.DecodeRuneInString(p.text)
			head = p.text[:n]
		}
		w.row = append(w.row, piece{head, p.from})
		w.used += cellWidth(head)
		p.text = p.text[len(head):]
		w.endRow()
	}
}

func (w *spanWrapper) wordHasSeparator() bool {
	for _, p := range w.word {
		if strings.ContainsRune(p.text, filepath.Separator) {
			return true
		}
	}
	return false
}

func separatorCut(head string) string {
	if at := strings.LastIndexByte(head, filepath.Separator); at >= 0 {
		return head[:at+1]
	}
	return ""
}

func (w *spanWrapper) endRow() {
	for len(w.row) > 0 && strings.TrimLeft(w.row[len(w.row)-1].text, " ") == "" {
		w.row = w.row[:len(w.row)-1]
	}
	var b strings.Builder
	for i := 0; i < len(w.row); {
		from := w.row[i].from
		var text strings.Builder
		for ; i < len(w.row) && w.row[i].from == from; i++ {
			text.WriteString(w.row[i].text)
		}
		b.WriteString(w.spans[from].style.Render(text.String()))
	}
	w.rows = append(w.rows, b.String())
	w.row = nil
	w.used = 0
}
