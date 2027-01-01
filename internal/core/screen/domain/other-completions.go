package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxSuggestions   = 50
	maxCompletedWord = 200
	zestsSigns       = "/@!$"
)

type OtherSign struct {
	Extension string
	Sign      string
}

type SuggestQuestion struct {
	Session  string
	Root     string
	ReadOnly bool
	Sign     OtherSign
	Word     string
}

type Suggestion struct {
	Text  string
	About string
}

type SuggestReply struct {
	Suggestions []Suggestion
	NetworkUses int
}

func CheckOtherSign(sign string) error {
	r, size := utf8.DecodeRuneInString(sign)
	switch {
	case size != len(sign) || size == 0 || !unicode.In(r, unicode.P, unicode.S):
		return fmt.Errorf("describe's sign %q must be one sign that is no letter, digit or space, such as #", sign)
	case strings.Contains(zestsSigns, sign):
		return fmt.Errorf("describe's sign %q is Zest's own; take another one, such as #", sign)
	}
	return nil
}

func SignedWord(line string, signs []OtherSign) (OtherSign, string, bool) {
	word := line[strings.LastIndexFunc(line, unicode.IsSpace)+1:]
	for _, sign := range signs {
		if rest, ok := strings.CutPrefix(word, sign.Sign); ok && utf8.RuneCountInString(rest) <= maxCompletedWord {
			return sign, rest, true
		}
	}
	return OtherSign{}, "", false
}

func CheckSuggestions(given []Suggestion) error {
	if len(given) > maxSuggestions {
		return fmt.Errorf("it gave %d suggestions, and at most %d are allowed", len(given), maxSuggestions)
	}
	for at, suggestion := range given {
		err := checkShown(suggestion.Text, Plain, maxOtherChars)
		if err == nil && (suggestion.Text == "" || strings.TrimSpace(suggestion.Text) != suggestion.Text) {
			err = errors.New("its text is empty or has a space at an end")
		}
		if err == nil {
			err = checkShown(suggestion.About, Muted, maxOtherChars)
		}
		if err != nil {
			return fmt.Errorf("its suggestion %d: %w", at+1, err)
		}
	}
	return nil
}

func StillFitting(given []Suggestion, word string) []Suggestion {
	word = strings.ToLower(word)
	return slices.DeleteFunc(slices.Clone(given), func(s Suggestion) bool {
		return !strings.Contains(strings.ToLower(s.Text), word) && !strings.Contains(strings.ToLower(s.About), word)
	})
}
