package tui

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

const (
	maxHighlightBytes   = 16 << 10
	highlightTimeLimit  = 50 * time.Millisecond
	highlightMatchLimit = 20 * time.Millisecond
	highlightRetry      = time.Second
	tokenCacheEntries   = 128
)

type tokenKey struct {
	lang string
	code string
}

type tokenResult struct {
	tokens []chroma.Token
	ok     bool
	at     time.Time
}

func (r tokenResult) stands() bool {
	return r.ok || time.Since(r.at) < highlightRetry
}

type tokenCache struct {
	mu      sync.Mutex
	results map[tokenKey]tokenResult
	order   []tokenKey
}

var tokenized = &tokenCache{results: map[tokenKey]tokenResult{}}

func (c *tokenCache) get(lexer chroma.Lexer, lang, code string, keep bool) ([]chroma.Token, bool) {
	key := tokenKey{lang: lang, code: code}
	c.mu.Lock()
	result := c.results[key]
	c.mu.Unlock()
	if result.stands() {
		return result.tokens, result.ok
	}
	tokens, ok := tokenize(lexer, code)
	if !keep {
		return tokens, ok
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, found := c.results[key]; !found {
		if len(c.order) == tokenCacheEntries {
			delete(c.results, c.order[0])
			c.order = c.order[1:]
		}
		c.order = append(c.order, key)
	}
	c.results[key] = tokenResult{tokens: tokens, ok: ok, at: time.Now()}
	return tokens, ok
}

func init() {
	chroma.MatchTimeout = highlightMatchLimit
}

func highlightedLines(lang string, lines []string, final bool, th theme) ([][]span, bool) {
	if lang == "" || th.noColor || th.plainCode {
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
	tokens, ok := tokenized.get(lexer, lang, code, final)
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
