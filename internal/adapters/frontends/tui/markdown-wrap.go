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
	at   int
}

type run struct {
	span
	verbatim bool
	links    []webLink
}

type runWrapper struct {
	runs  []run
	width int
	rows  []string
	row   []piece
	used  int
	kept  int
	word  []piece
}

func wrapSpans(spans []span, width int) []string {
	runs := make([]run, len(spans))
	for i, s := range spans {
		runs[i] = run{span: s, verbatim: true}
	}
	return wrapRuns(runs, width)
}

func wrapRuns(runs []run, width int) []string {
	return (&runWrapper{runs: runs, width: max(width, 1)}).wrap()
}

func (w *runWrapper) wrap() []string {
	for i, s := range w.runs {
		at := 0
		for j, line := range strings.Split(s.text, "\n") {
			if j > 0 {
				w.flushWord()
				w.endRow()
			}
			w.addLine(line, i, at)
			at += len(line) + len("\n")
		}
	}
	w.flushWord()
	w.endRow()
	return w.rows
}

func (w *runWrapper) addLine(line string, from, at int) {
	for line != "" {
		cut := strings.IndexByte(line, ' ')
		if cut == 0 {
			spaces := len(line) - len(strings.TrimLeft(line, " "))
			w.flushWord()
			w.addSpaces(line[:spaces], from, at)
			line = line[spaces:]
			at += spaces
			continue
		}
		if cut < 0 {
			cut = len(line)
		}
		for i, unit := range breakUnits(line[:cut]) {
			if i > 0 {
				w.flushWord()
			}
			w.word = append(w.word, piece{unit, from, at})
			at += len(unit)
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

func (w *runWrapper) addSpaces(spaces string, from, at int) {
	if w.used == 0 {
		w.keep(spaces, from, at)
		return
	}
	startsRow := w.used == w.kept
	w.row = append(w.row, piece{spaces, from, at})
	w.used += len(spaces)
	if startsRow {
		w.kept = w.used
	}
	if w.used > w.width || w.kept == w.width {
		w.breakRow()
	}
}

func (w *runWrapper) breakRow() {
	last := len(w.row) - 1
	spaces, from, at := w.row[last].text, w.row[last].from, w.row[last].at
	afterSpace := last > 0 && isBlank(w.row[last-1].text)
	w.endRow()
	if !isBlank(spaces) {
		return
	}
	if !afterSpace {
		spaces = spaces[1:]
	}
	w.keep(spaces, from, at)
}

func (w *runWrapper) keep(spaces string, from, at int) {
	spaces = spaces[:min(len(spaces), w.width-1)]
	if !w.runs[from].verbatim || spaces == "" {
		return
	}
	w.row = append(w.row, piece{spaces, from, at})
	w.used += len(spaces)
	w.kept = w.used
}

func (w *runWrapper) flushWord() {
	size := 0
	for _, p := range w.word {
		size += cellWidth(p.text)
	}
	if size == 0 {
		w.word = nil
		return
	}
	if w.used > w.kept && w.used+size > w.width && (size <= w.width || !w.wordHasSeparator()) {
		w.breakRow()
	}
	for _, p := range w.word {
		w.place(p)
	}
	w.word = nil
}

func (w *runWrapper) place(p piece) {
	cutter, at := newRowCutter(p.text), p.at
	for cutter.text != "" {
		head, wider := cutter.next(w.width - w.used)
		if !wider {
			w.row = append(w.row, piece{cutter.text, p.from, at})
			w.used += cellWidth(cutter.text)
			return
		}
		if cut := separatorCut(head, w.width-w.used); cut != "" || w.used > w.kept {
			head = cut
		}
		if head == "" {
			if w.used > w.kept {
				w.breakRow()
				continue
			}
			if w.kept > 0 {
				w.dropKeptSpace()
				continue
			}
			_, n := utf8.DecodeRuneInString(cutter.text)
			head = cutter.text[:n]
		}
		w.row = append(w.row, piece{head, p.from, at})
		w.used += cellWidth(head)
		cutter.skip(len(head))
		at += len(head)
		w.endRow()
	}
}

func (w *runWrapper) dropKeptSpace() {
	last := len(w.row) - 1
	w.row[last].text = w.row[last].text[1:]
	if w.row[last].text == "" {
		w.row = w.row[:last]
	}
	w.used--
	w.kept--
}

func (w *runWrapper) wordHasSeparator() bool {
	for _, p := range w.word {
		if strings.ContainsRune(p.text, filepath.Separator) {
			return true
		}
	}
	return false
}

func separatorCut(head string, width int) string {
	for at := strings.LastIndexByte(head, filepath.Separator); at >= 0; at = strings.LastIndexByte(head[:at], filepath.Separator) {
		if cellWidth(head[:at+1]) <= width {
			return head[:at+1]
		}
	}
	return ""
}

func (w *runWrapper) endRow() {
	for len(w.row) > 0 && strings.TrimLeft(w.row[len(w.row)-1].text, " ") == "" {
		w.row = w.row[:len(w.row)-1]
	}
	var b strings.Builder
	for i := 0; i < len(w.row); {
		from, at := w.row[i].from, w.row[i].at
		var text strings.Builder
		for ; i < len(w.row) && w.row[i].from == from && w.row[i].at == at+text.Len(); i++ {
			text.WriteString(w.row[i].text)
		}
		b.WriteString(w.runs[from].render(text.String(), at))
	}
	w.rows = append(w.rows, b.String())
	w.row = nil
	w.used, w.kept = 0, 0
}
