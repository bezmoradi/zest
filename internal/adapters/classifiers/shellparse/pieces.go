package shellparse

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	heredoc     = "<<"
	nextCommand = "\n:"
)

type cut struct {
	ends        string
	keepsQuotes bool
	keepsBodies bool
}

var (
	finerCuts = []cut{
		{ends: "\n", keepsQuotes: true, keepsBodies: true},
		{ends: "\n;&|", keepsQuotes: true},
		{ends: "\n;&|()`", keepsQuotes: true},
		{ends: "\n;&|()`"},
	}
	wordsBeforeCommand = []string{"then", "do", "else", "elif", "if", "while", "until", "time", "!", "{"}
)

func readPieces(effort *domain.Effort, text string) (read string, file *syntax.File) {
	pieces := readable(effort, text, finerCuts)
	if len(pieces) == 0 {
		return "", nil
	}
	read = strings.Join(pieces, "\n")
	file, err := parse(read)
	if err != nil {
		return "", nil
	}
	return read, file
}

func readable(effort *domain.Effort, text string, cuts []cut) []string {
	if len(cuts) == 0 {
		before, _, found := strings.Cut(text, heredoc)
		if before = commandOf(before); found && standsAlone(before) {
			return []string{before}
		}
		return nil
	}
	var out []string
	for _, piece := range cuts[0].pieces(text) {
		if !effort.Spend(1 + len(piece)/bytesPerStep) {
			break
		}
		switch piece = commandOf(piece); {
		case piece == "":
		case standsAlone(piece):
			out = append(out, piece)
		default:
			out = append(out, readable(effort, piece, cuts[1:])...)
		}
	}
	return out
}

func standsAlone(piece string) bool {
	file, err := parse(piece + nextCommand)
	if err != nil || len(file.Stmts) == 0 {
		return false
	}
	last, isCall := file.Stmts[len(file.Stmts)-1].Cmd.(*syntax.CallExpr)
	return isCall && int(last.Pos().Offset()) == len(piece)+1
}

func commandOf(piece string) string {
	piece = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(piece), "\\"))
	for {
		at := strings.IndexAny(piece, " \t\n")
		if at < 0 || !slices.Contains(wordsBeforeCommand, piece[:at]) {
			return piece
		}
		piece = strings.TrimSpace(piece[at:])
	}
}

func (c cut) pieces(text string) []string {
	var out []string
	var bodies []hereEnd
	from := 0
	for i := 0; i < len(text); i++ {
		switch {
		case c.keepsQuotes && text[i] == '\\':
			i++
		case c.keepsQuotes && (text[i] == '\'' || text[i] == '"'):
			i += quotedLength(text, i)
		case c.keepsQuotes && startsComment(text, i):
			line, _, _ := strings.Cut(text[i:], "\n")
			i += len(line) - 1
		case c.keepsBodies && strings.HasPrefix(text[i:], heredoc):
			end, length := hereEndAt(text[i:])
			if length > 0 {
				bodies = append(bodies, end)
			}
			i += len(heredoc) + length - 1
		case text[i] == '\n' && len(bodies) > 0:
			i, bodies = afterBodies(text, i, bodies), nil
			out = append(out, text[from:i])
			from = i + 1
		case strings.IndexByte(c.ends, text[i]) >= 0 && !redirects(text, i):
			out = append(out, text[from:i])
			from = i + 1
		}
	}
	return append(out, text[min(from, len(text)):])
}

type hereEnd struct {
	word string
	tabs bool
}

func hereEndAt(text string) (end hereEnd, length int) {
	after := text[len(heredoc):]
	if strings.HasPrefix(after, "<") {
		return hereEnd{}, 0
	}
	word, tabs := strings.CutPrefix(after, "-")
	word = strings.TrimLeft(word, " \t")
	if at := strings.IndexAny(word, " \t\n;&|()<>"); at >= 0 {
		after, word = after[:len(after)-len(word)+at], word[:at]
	}
	return hereEnd{word: strings.NewReplacer("'", "", `"`, "", `\`, "").Replace(word), tabs: tabs}, len(after)
}

func afterBodies(text string, newline int, ends []hereEnd) int {
	at := newline
	for _, end := range ends {
		closed := false
		for !closed {
			if at >= len(text) {
				return newline
			}
			line, _, _ := strings.Cut(text[at+1:], "\n")
			at += 1 + len(line)
			closed = line == end.word || end.tabs && strings.TrimLeft(line, "\t") == end.word
		}
	}
	return at
}

func startsComment(text string, at int) bool {
	return text[at] == '#' && (at == 0 || strings.IndexByte(" \t\n;&|()", text[at-1]) >= 0)
}

func quotedLength(text string, at int) int {
	quote, escapes := text[at], text[at] == '"' || at > 0 && text[at-1] == '$'
	for i := at + 1; i < len(text); i++ {
		switch {
		case text[i] == quote:
			return i - at
		case escapes && text[i] == '\\':
			i++
		}
	}
	return 0
}

func redirects(text string, at int) bool {
	after := at > 0 && (text[at-1] == '>' || text[at-1] == '<')
	return text[at] == '&' && (after || at+1 < len(text) && text[at+1] == '>') || text[at] == '|' && at > 0 && text[at-1] == '>'
}
