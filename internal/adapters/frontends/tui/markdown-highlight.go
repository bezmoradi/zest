package tui

import (
	"errors"
	"runtime"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

const (
	maxHighlightBytes   = 16 << 10
	highlightTimeLimit  = 50 * time.Millisecond
	highlightMatchLimit = 20 * time.Millisecond
)

func init() {
	chroma.MatchTimeout = highlightMatchLimit
}

func highlightedLines(lang string, lines []string, th theme) ([][]span, bool) {
	if lang == "" || th.noColor {
		return nil, false
	}
	code := strings.Join(lines, "\n")
	if len(code) > maxHighlightBytes {
		return nil, false
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return nil, false
	}
	tokens, ok := tokenize(lexer, code)
	if !ok {
		return nil, false
	}
	out := make([][]span, 1, len(lines)+1)
	last := syntaxClass(-1)
	for _, t := range tokens {
		class := classify(t.Type)
		for i, part := range strings.Split(t.Value, "\n") {
			if i > 0 {
				out = append(out, nil)
				last = -1
			}
			if part == "" {
				continue
			}
			line := out[len(out)-1]
			if class == last {
				line[len(line)-1].text += part
				continue
			}
			out[len(out)-1] = append(line, span{part, class.style(th)})
			last = class
		}
	}
	if len(out) < len(lines) {
		return nil, false
	}
	return out[:len(lines)], true
}

func tokenize(lexer chroma.Lexer, code string) (tokens []chroma.Token, ok bool) {
	seq, err := lexer.Tokenise(code)
	if err != nil {
		return nil, false
	}
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		if err, isErr := r.(error); !isErr || errors.As(err, new(runtime.Error)) {
			panic(r)
		}
		tokens, ok = nil, false
	}()
	start := time.Now()
	for t := range seq {
		if time.Since(start) > highlightTimeLimit {
			return nil, false
		}
		tokens = append(tokens, t)
	}
	return tokens, true
}

type syntaxClass int

const (
	plainCode syntaxClass = iota
	keywordCode
	nameCode
	stringCode
	numberCode
	commentCode
	deletedCode
)

func classify(t chroma.TokenType) syntaxClass {
	switch {
	case t.InCategory(chroma.Comment):
		return commentCode
	case t.InCategory(chroma.Keyword):
		return keywordCode
	case t.InSubCategory(chroma.LiteralString), t == chroma.GenericInserted:
		return stringCode
	case t.InSubCategory(chroma.LiteralNumber):
		return numberCode
	case t.InSubCategory(chroma.NameFunction), t.InSubCategory(chroma.NameBuiltin), t == chroma.NameClass, t == chroma.NameTag, t == chroma.NameDecorator:
		return nameCode
	case t == chroma.GenericDeleted:
		return deletedCode
	}
	return plainCode
}

func (c syntaxClass) style(th theme) lipgloss.Style {
	switch c {
	case keywordCode:
		return th.keyword
	case nameCode:
		return th.name
	case stringCode:
		return th.str
	case numberCode:
		return th.number
	case commentCode:
		return th.comment
	case deletedCode:
		return th.danger
	}
	return th.code
}
