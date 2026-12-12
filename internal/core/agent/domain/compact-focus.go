package domain

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxCompactFocus = 10_000

func CompactFocus(text string) (string, error) {
	focus := strings.TrimSpace(strings.Map(keptFocusRune, strings.ToValidUTF8(text, "�")))
	if n := utf8.RuneCountInString(focus); n > MaxCompactFocus {
		return "", fmt.Errorf("the /compact focus has %d characters; it takes at most %d", n, MaxCompactFocus)
	}
	return focus, nil
}

func keptFocusRune(r rune) rune {
	if r == '\n' || r == '\t' || !unicode.IsControl(r) {
		return r
	}
	return -1
}
