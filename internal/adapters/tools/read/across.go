package read

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

const charactersBetweenStops = 64

type acrossLines struct {
	first *regexp.Regexp
	next  *regexp.Regexp
	size  int
}

func newAcrossLines(pattern string) (*acrossLines, error) {
	multiline := "(?m)" + pattern
	tree, err := syntax.Parse(multiline, syntax.Perl)
	if err != nil {
		return nil, err
	}
	first, err := regexp.Compile(multiline)
	if err != nil {
		return nil, err
	}
	next, err := regexp.Compile(`\A(?s:.)(?s:.*?)(` + tree.String() + `)`)
	if err != nil {
		return nil, err
	}
	program, err := syntax.Compile(tree.Simplify())
	if err != nil {
		return nil, err
	}
	return &acrossLines{first: first, next: next, size: len(program.Inst)}, nil
}

func (a *acrossLines) find(data []byte, from int, feed *characterFeed) (int, int, bool) {
	if from == 0 {
		feed.data = data
		loc := a.first.FindReaderIndex(feed)
		if loc == nil || feed.halted {
			return 0, 0, false
		}
		return loc[0], loc[1], true
	}
	_, width := utf8.DecodeLastRune(data[:from])
	before := from - width
	feed.data = data[before:]
	loc := a.next.FindReaderSubmatchIndex(feed)
	if loc == nil || feed.halted {
		return 0, 0, false
	}
	return before + loc[2], before + loc[3], true
}

type characterFeed struct {
	data   []byte
	left   int
	stop   <-chan struct{}
	halted bool
}

func (f *characterFeed) ReadRune() (rune, int, error) {
	if f.left == 0 || f.left%charactersBetweenStops == 0 && stopped(f.stop) {
		f.halted = true
	}
	if f.halted || len(f.data) == 0 {
		return 0, 0, io.EOF
	}
	f.left--
	character, width := utf8.DecodeRune(f.data)
	f.data = f.data[width:]
	return character, width, nil
}

func (r *searchRun) grepAcross(stop <-chan struct{}, hit *fileHit, data []byte) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte{'\n'})
	if !r.prefilter.mayMatch(data) {
		return
	}
	shown := r.show(hit.path)
	feed := &characterFeed{left: domain.SearchAcrossLimit(len(data), r.across.size), stop: stop}
	line, counted := 1, 0
	for pos := 0; pos < len(data); {
		start, end, found := r.across.find(data, pos, feed)
		if !found {
			hit.unfinished = feed.halted
			return
		}
		first := bytes.LastIndexByte(data[:start], '\n') + 1
		line += bytes.Count(data[counted:first], []byte{'\n'})
		counted, pos = first, end
		r.addMatch(hit, shown, line, data[first:], start-first, end-first)
	}
}

func (r *searchRun) addMatch(hit *fileHit, shown string, line int, text []byte, start, end int) {
	hit.matches++
	if r.hasEnough(hit) {
		return
	}
	last := line + bytes.Count(text[:end-1], []byte{'\n'})
	match := shownLine{path: shown, line: line}
	for i := line; i <= min(last, line+domain.SearchMatchLines-1); i++ {
		whole, rest, _ := bytes.Cut(text, []byte{'\n'})
		text = rest
		if i == line {
			match.part, match.cut = excerpt(whole, start, min(end, len(whole)))
			match.text = fmt.Sprintf("%s:%d: %s", shown, line, match.part)
			continue
		}
		part, cut := excerpt(whole, 0, 0)
		match.cut = match.cut || cut
		match.part += "\n" + part
		match.text += fmt.Sprintf("\n  %d: %s", i, part)
	}
	if more := last - line + 1 - domain.SearchMatchLines; more > 0 {
		match.shortened = true
		note := fmt.Sprintf("%s %s, to line %d", shownCutMarker, domain.CountOf(more, "more line", "more lines"), last)
		match.part += "\n" + note
		match.text += "\n  " + note
	}
	hit.keep(match)
}

func needsNewline(tree *syntax.Regexp) bool {
	return needs(tree, func(leaf *syntax.Regexp) bool {
		if leaf.Op == syntax.OpCharClass {
			return len(leaf.Rune) == 2 && leaf.Rune[0] == '\n' && leaf.Rune[1] == '\n'
		}
		return leaf.Op == syntax.OpLiteral && slices.Contains(leaf.Rune, '\n')
	})
}

func needsCarriageReturn(tree *syntax.Regexp) bool {
	switch tree.Op {
	case syntax.OpLiteral:
		return strings.Contains(string(tree.Rune), "\r\n")
	case syntax.OpConcat:
		for i, part := range tree.Sub {
			if needsCarriageReturn(part) || i > 0 && edge(tree.Sub[i-1], '\r', lastOf) && edge(part, '\n', firstOf) {
				return true
			}
		}
	case syntax.OpAlternate:
		return slices.ContainsFunc(tree.Sub, func(branch *syntax.Regexp) bool {
			return needsCarriageReturn(branch) && !slices.ContainsFunc(tree.Sub, func(other *syntax.Regexp) bool {
				return other.String() == strings.ReplaceAll(branch.String(), `\r\n`, `\n`)
			})
		})
	case syntax.OpCapture, syntax.OpPlus:
		return needsCarriageReturn(tree.Sub[0])
	case syntax.OpRepeat:
		return tree.Min > 0 && needsCarriageReturn(tree.Sub[0])
	}
	return false
}

func firstOf(int) int { return 0 }

func lastOf(count int) int { return count - 1 }

func edge(tree *syntax.Regexp, character rune, at func(count int) int) bool {
	switch tree.Op {
	case syntax.OpLiteral:
		return tree.Rune[at(len(tree.Rune))] == character
	case syntax.OpConcat:
		return edge(tree.Sub[at(len(tree.Sub))], character, at)
	case syntax.OpAlternate:
		return !slices.ContainsFunc(tree.Sub, func(sub *syntax.Regexp) bool { return !edge(sub, character, at) })
	case syntax.OpCapture, syntax.OpPlus:
		return edge(tree.Sub[0], character, at)
	case syntax.OpRepeat:
		return tree.Min > 0 && edge(tree.Sub[0], character, at)
	}
	return false
}

func needs(tree *syntax.Regexp, leaf func(*syntax.Regexp) bool) bool {
	each := func(sub *syntax.Regexp) bool { return needs(sub, leaf) }
	switch tree.Op {
	case syntax.OpConcat:
		return slices.ContainsFunc(tree.Sub, each)
	case syntax.OpAlternate:
		return !slices.ContainsFunc(tree.Sub, func(sub *syntax.Regexp) bool { return !each(sub) })
	case syntax.OpCapture, syntax.OpPlus:
		return each(tree.Sub[0])
	case syntax.OpRepeat:
		return tree.Min > 0 && each(tree.Sub[0])
	}
	return leaf(tree)
}
