package domain

import (
	"iter"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	mentionMark = "@"
	fileScheme  = "file://"
	leadMarks   = "([<{`\"'"
	trailMarks  = ".,;:!?)]>}`\"'"
	quotes      = "\"'"
	noBreaks    = "\u00a0\u202f\u2007"
)

func PromptImagePaths(prompt string) []string {
	var paths []string
	seen := map[string]bool{}
	for word, quoted := range words(prompt) {
		path, mention := strings.CutPrefix(word, mentionMark)
		if !quoted {
			path = trimMarks(path)
		}
		if path == "" || (!mention && !pathLike(path)) {
			continue
		}
		path = fromFileURL(path)
		if !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	return paths
}

func trimMarks(path string) string {
	return strings.TrimRight(strings.TrimLeft(path, leadMarks+noBreaks), trailMarks+noBreaks)
}

func Mention(path string) string {
	plain := !strings.ContainsFunc(path, func(r rune) bool { return breaksWord(r) || r == '\\' })
	if plain && trimMarks(path) == path {
		return mentionMark + path
	}
	for _, quote := range quotes {
		if !strings.ContainsRune(path, quote) {
			return mentionMark + string(quote) + path + string(quote)
		}
	}
	var b strings.Builder
	b.WriteString(mentionMark)
	for _, r := range path {
		if breaksWord(r) || strings.ContainsRune(leadMarks+trailMarks+"\\", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func MentionInside(folder string) string {
	return strings.TrimRight(Mention(folder), quotes)
}

func MentionTyped(word string) string {
	typed := strings.TrimPrefix(word, mentionMark)
	if opensQuote(typed) {
		return typed[1:]
	}
	var b strings.Builder
	skipWord(typed, 0, &b)
	return b.String()
}

func TypedMention(line string) (string, bool) {
	start := len(line)
	for i := 0; i < len(line); {
		if r, size := utf8.DecodeRuneInString(line[i:]); breaksWord(r) {
			i += size
			start = len(line)
			continue
		}
		start = i
		if quoted, mention := strings.CutPrefix(line[i:], mentionMark); mention && opensQuote(quoted) && closing(quoted, 1, quoted[0]) < 0 {
			break
		}
		_, _, i = nextWord(line, i)
	}
	return line[start:], strings.HasPrefix(line[start:], mentionMark)
}

func opensQuote(text string) bool {
	return text != "" && strings.IndexByte(quotes, text[0]) >= 0
}

func DroppedPaths(text string) ([]string, bool) {
	var paths []string
	for word := range words(text) {
		if !startsPath(word) {
			return nil, false
		}
		paths = append(paths, fromFileURL(word))
	}
	return paths, len(paths) > 0
}

func DroppedPath(text string) (string, bool) {
	path := strings.Trim(text, " \t\r\n")
	return path, startsPath(path) && !strings.HasPrefix(path, fileScheme) && !strings.Contains(path, "\n")
}

func startsPath(word string) bool {
	return strings.HasPrefix(word, "/") || strings.HasPrefix(word, "~/") || strings.HasPrefix(word, fileScheme)
}

func breaksWord(r rune) bool {
	return unicode.IsSpace(r) && !strings.ContainsRune(noBreaks, r)
}

func pathLike(word string) bool {
	if strings.HasPrefix(word, fileScheme) {
		return true
	}
	return strings.Contains(word, "/") && !strings.Contains(word, "://")
}

func fromFileURL(word string) string {
	rest, ok := strings.CutPrefix(word, fileScheme)
	if !ok {
		return word
	}
	if host, path, found := strings.Cut(rest, "/"); found && (host == "" || host == "localhost") {
		rest = "/" + path
	}
	if decoded, err := url.PathUnescape(rest); err == nil {
		return decoded
	}
	return rest
}

func words(text string) iter.Seq2[string, bool] {
	return func(yield func(string, bool) bool) {
		for i := 0; i < len(text); {
			r, size := utf8.DecodeRuneInString(text[i:])
			if breaksWord(r) {
				i += size
				continue
			}
			word, quoted, end := nextWord(text, i)
			if !yield(word, quoted) {
				return
			}
			i = end
		}
	}
}

func nextWord(text string, i int) (word string, quoted bool, end int) {
	var b strings.Builder
	if text[i] == '@' && opensQuote(text[i+1:]) {
		b.WriteByte('@')
		i++
	}
	if opensQuote(text[i:]) {
		if shut := closing(text, i+1, text[i]); shut > 0 {
			writeRunes(&b, text[i+1:shut])
			i = shut + 1
			if r, _ := utf8.DecodeRuneInString(text[i:]); i == len(text) || breaksWord(r) {
				return b.String(), true, i
			}
		}
	}
	end = skipWord(text, i, &b)
	return b.String(), false, end
}

func writeRunes(b *strings.Builder, text string) {
	for _, r := range text {
		b.WriteRune(r)
	}
}

func closing(text string, from int, quote byte) int {
	for j := from; j < len(text); j++ {
		if text[j] == quote {
			return j
		}
		if text[j] == '\n' {
			return -1
		}
	}
	return -1
}

func skipWord(text string, i int, b *strings.Builder) int {
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		if breaksWord(r) {
			break
		}
		if r == '\\' && i+size < len(text) {
			next, nextSize := utf8.DecodeRuneInString(text[i+size:])
			b.WriteRune(next)
			i += size + nextSize
			continue
		}
		b.WriteRune(r)
		i += size
	}
	return i
}
