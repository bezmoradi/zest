package domain

import (
	"strings"
	"unicode"
)

var ligatureLetters = map[rune]string{
	'ﬀ': "ff",
	'ﬁ': "fi",
	'ﬂ': "fl",
	'ﬃ': "ffi",
	'ﬄ': "ffl",
	'ﬅ': "st",
	'ﬆ': "st",
	'ſ': "s",
}

func FoldName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		if letters, ok := ligatureLetters[r]; ok {
			b.WriteString(letters)
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func SameName(name, want string) bool {
	return FoldName(name) == FoldName(want)
}
