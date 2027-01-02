package domain

import "strings"

const (
	GlobChars = "*?["

	unreadMark      = "\x00"
	addedMark       = unreadMark + "\x01"
	escapedInQuotes = "$`\"\\"
	expansionChars  = "$`{\"'\\"
	unquotedExpands = "$`{"
	quotingChars    = `'\@`
	optionMark      = "-"
	foundPath       = "{}"
)

var quotesOut = strings.NewReplacer("\\\n", "", `"`, "", "'", "", `\`, "")

func UnreadWord(written string) string {
	return unreadMark + written
}

func AddedWord(written string) string {
	return addedMark + written
}

func Unread(word string) bool {
	return strings.HasPrefix(word, unreadMark)
}

func Written(word string) string {
	if written, added := strings.CutPrefix(word, addedMark); added {
		return written
	}
	return strings.TrimPrefix(word, unreadMark)
}

func opening(word string) string {
	if !Unread(word) {
		return word
	}
	word = Written(word)
	for {
		rest := strings.TrimPrefix(word, "$")
		if rest == "" || rest[0] != '"' && rest[0] != '\'' {
			return word
		}
		word = rest[1:]
	}
}

func oneWord(word string) bool {
	written := Written(word)
	if strings.ContainsAny(written, quotingChars) {
		return false
	}
	for i, part := range strings.Split(written, `"`) {
		if i%2 == 0 && strings.ContainsAny(part, unquotedExpands) {
			return false
		}
	}
	return true
}

func mayHoldOptions(word string) bool {
	start := opening(word)
	return strings.HasPrefix(start, optionMark) || !oneWord(word) && (start == "" || strings.ContainsAny(start[:1], expansionChars+GlobChars))
}

func BraceExpands(text string) bool {
	open := strings.IndexByte(text, '{')
	if open < 0 {
		return false
	}
	inner := text[open:]
	end := strings.LastIndexByte(inner, '}')
	return end > 0 && (strings.Contains(inner[:end], ",") || strings.Contains(inner[:end], ".."))
}

func Spelled(word string) string {
	written := Written(word)
	if !Unread(word) || len(written) < 2 || written[0] != '"' || written[len(written)-1] != '"' {
		return written
	}
	var b strings.Builder
	inner := written[1 : len(written)-1]
	for i := 0; i < len(inner); i++ {
		switch {
		case inner[i] == '"':
			return written
		case inner[i] == '\\' && i+1 < len(inner) && strings.IndexByte(escapedInQuotes, inner[i+1]) >= 0:
			i++
		}
		b.WriteByte(inner[i])
	}
	return b.String()
}

func wordAt(words []string, i int) string {
	if i < len(words) {
		return words[i]
	}
	return ""
}

func shown(words []string) string {
	out := make([]string, len(words))
	for i, word := range words {
		out[i] = Written(word)
		if !Unread(word) && !PlainWord(word) {
			out[i] = "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}
