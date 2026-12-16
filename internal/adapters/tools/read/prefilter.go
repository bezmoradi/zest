package read

import (
	"bytes"
	"regexp/syntax"
	"unicode/utf8"
)

const (
	minRequiredRunes = 3
	longS            = "\u017f"
)

type prefilter struct {
	needles [][]byte
	fold    bool
	foldsS  bool
}

func newPrefilter(pattern string) (*prefilter, error) {
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, err
	}
	needles, fold := requiredText(tree)
	if needles == nil {
		return nil, nil
	}
	p := &prefilter{needles: needles, fold: fold}
	if fold {
		for i, needle := range needles {
			needles[i] = bytes.ToLower(needle)
			p.foldsS = p.foldsS || bytes.IndexByte(needles[i], 's') >= 0
		}
	}
	return p, nil
}

func (p *prefilter) mayMatch(data []byte) bool {
	if p == nil {
		return true
	}
	hay := data
	if p.fold {
		if p.foldsS && bytes.Contains(data, []byte(longS)) {
			return true
		}
		hay = bytes.ToLower(data)
	}
	for _, needle := range p.needles {
		if bytes.Contains(hay, needle) {
			return true
		}
	}
	return false
}

func requiredText(tree *syntax.Regexp) ([][]byte, bool) {
	switch tree.Op {
	case syntax.OpLiteral:
		return literalText(tree)
	case syntax.OpAlternate:
		var all [][]byte
		fold := false
		for _, sub := range tree.Sub {
			needles, subFold := requiredText(sub)
			if needles == nil {
				return nil, false
			}
			all = append(all, needles...)
			fold = fold || subFold
		}
		return all, fold
	case syntax.OpConcat, syntax.OpCapture:
		var best [][]byte
		fold := false
		for _, sub := range tree.Sub {
			needles, subFold := requiredText(sub)
			if needles != nil && (best == nil || shortestNeedle(needles) > shortestNeedle(best)) {
				best, fold = needles, subFold
			}
		}
		return best, fold
	}
	return nil, false
}

func literalText(tree *syntax.Regexp) ([][]byte, bool) {
	if len(tree.Rune) < minRequiredRunes {
		return nil, false
	}
	fold := tree.Flags&syntax.FoldCase != 0
	for _, r := range tree.Rune {
		if r == utf8.RuneError || fold && r >= utf8.RuneSelf {
			return nil, false
		}
	}
	return [][]byte{[]byte(string(tree.Rune))}, fold
}

func shortestNeedle(needles [][]byte) int {
	shortest := len(needles[0])
	for _, needle := range needles[1:] {
		shortest = min(shortest, len(needle))
	}
	return shortest
}
