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
)

func PromptImagePaths(prompt string) []string {
	var paths []string
	seen := map[string]bool{}
	for word := range words(prompt) {
		path, mention := strings.CutPrefix(word, mentionMark)
		path = strings.TrimRight(strings.TrimLeft(path, leadMarks), trailMarks)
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

func DroppedPaths(text string) ([]string, bool) {
	var paths []string
	for word := range words(text) {
		if !strings.HasPrefix(word, "/") && !strings.HasPrefix(word, "~/") && !strings.HasPrefix(word, fileScheme) {
			return nil, false
		}
		paths = append(paths, fromFileURL(word))
	}
	return paths, len(paths) > 0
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

func words(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for i := 0; i < len(text); {
			r, size := utf8.DecodeRuneInString(text[i:])
			if unicode.IsSpace(r) {
				i += size
				continue
			}
			var b strings.Builder
			start := i
			if text[i] == '@' && i+1 < len(text) && (text[i+1] == '\'' || text[i+1] == '"') {
				b.WriteByte('@')
				i++
			}
			if quote := text[i]; (quote == '\'' || quote == '"') && (i == start || b.Len() > 0) {
				if end := closing(text, i+1, quote); end > 0 {
					writeRunes(&b, text[i+1:end])
					i = end + 1
					if r, _ := utf8.DecodeRuneInString(text[i:]); i < len(text) && !unicode.IsSpace(r) {
						i = skipWord(text, i, &b)
					}
					if !yield(b.String()) {
						return
					}
					continue
				}
			}
			i = skipWord(text, i, &b)
			if !yield(b.String()) {
				return
			}
		}
	}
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
		if unicode.IsSpace(r) {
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
