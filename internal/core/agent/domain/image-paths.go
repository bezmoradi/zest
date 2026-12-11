package domain

import (
	"net/url"
	"strings"
	"unicode"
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
	for _, word := range words(prompt) {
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
	list := words(text)
	if len(list) == 0 {
		return nil, false
	}
	paths := make([]string, 0, len(list))
	for _, word := range list {
		if !strings.HasPrefix(word, "/") && !strings.HasPrefix(word, "~/") && !strings.HasPrefix(word, fileScheme) {
			return nil, false
		}
		paths = append(paths, fromFileURL(word))
	}
	return paths, true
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

func words(text string) []string {
	var out []string
	runes := []rune(text)
	for i := 0; i < len(runes); {
		if unicode.IsSpace(runes[i]) {
			i++
			continue
		}
		var b strings.Builder
		start := i
		if runes[i] == '@' && i+1 < len(runes) && (runes[i+1] == '\'' || runes[i+1] == '"') {
			b.WriteRune('@')
			i++
		}
		if quote := runes[i]; (quote == '\'' || quote == '"') && (i == start || b.Len() > 0) {
			if end := closing(runes, i+1, quote); end > 0 {
				b.WriteString(string(runes[i+1 : end]))
				i = end + 1
				if i < len(runes) && !unicode.IsSpace(runes[i]) {
					i = skipWord(runes, i, &b)
				}
				out = append(out, b.String())
				continue
			}
		}
		i = skipWord(runes, i, &b)
		out = append(out, b.String())
	}
	return out
}

func closing(runes []rune, from int, quote rune) int {
	for j := from; j < len(runes); j++ {
		if runes[j] == quote {
			return j
		}
		if runes[j] == '\n' {
			return -1
		}
	}
	return -1
}

func skipWord(runes []rune, i int, b *strings.Builder) int {
	for i < len(runes) && !unicode.IsSpace(runes[i]) {
		if runes[i] == '\\' && i+1 < len(runes) {
			b.WriteRune(runes[i+1])
			i += 2
			continue
		}
		b.WriteRune(runes[i])
		i++
	}
	return i
}
