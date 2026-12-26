package tui

import (
	"slices"
	"strings"
)

func closeOpenMarks(text string) string {
	blocks := parseBlocks(strings.Split(expandTabs(text), "\n"))
	if len(blocks) == 0 || !takesInlineMarks(blocks[len(blocks)-1]) {
		return text
	}
	start := strings.LastIndex(text, "\n\n") + 1
	keep, closers := openMarks(text[start:])
	return strings.TrimRight(text[:start+keep], " ") + closers
}

func takesInlineMarks(b mdBlock) bool {
	switch b.(type) {
	case *fenceBlock, *indentedCodeBlock, *tableBlock, thematicBreakBlock:
		return false
	}
	return true
}

func openMarks(text string) (int, string) {
	var open []string
	marks := readMarks(text)
	closers := func() string {
		out := slices.Clone(open)
		slices.Reverse(out)
		return strings.Join(out, "")
	}
	for i := 0; i < len(text); {
		switch c := text[i]; c {
		case '\\':
			i += 2
			continue
		case '`':
			if end := marks.places[i].codeEnd; end != unclosed {
				i = end
				continue
			}
			run := runLength(text[i:], c)
			if i+run == len(text) {
				return i, closers()
			}
			return len(text), strings.Repeat("`", run) + closers()
		case '*':
			if _, end, _, ok := marks.emphasis(i, len(text)); ok {
				i = end
				continue
			}
			run := runLength(text[i:], c)
			if i+run == len(text) && (i == 0 || isSpace(text[i-1])) {
				return i, closers()
			}
			mark := strings.Repeat("*", min(run, 3))
			if opensEmphasis(text, i, run) && (i == 0 || !isWordByte(text[i-1])) && !slices.Contains(open, mark) {
				open = append(open, mark)
			}
			i += run
			continue
		}
		i++
	}
	return len(text), closers()
}
