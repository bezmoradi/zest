package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const commandQuote = "`"

var formatVerb = regexp.MustCompile(`%[a-zA-Z%]`)

type OwnError struct {
	err   error
	words []string
}

func (e *OwnError) Error() string { return e.err.Error() }

func (e *OwnError) Unwrap() error { return e.err }

func (e *OwnError) OwnWords() []string { return slices.Clone(e.words) }

func OwnErrorf(format string, args ...any) *OwnError {
	return &OwnError{err: fmt.Errorf(format, args...), words: ownWords(format, args)}
}

func OwnText(text string) *OwnError {
	return &OwnError{err: errors.New(text), words: []string{text}}
}

func OwnWords(err error) []string {
	var words []string
	if own, ok := err.(interface{ OwnWords() []string }); ok {
		words = own.OwnWords()
	}
	if one, ok := err.(interface{ Unwrap() error }); ok {
		words = append(words, OwnWords(one.Unwrap())...)
	}
	if several, ok := err.(interface{ Unwrap() []error }); ok {
		for _, wrapped := range several.Unwrap() {
			words = append(words, OwnWords(wrapped)...)
		}
	}
	return words
}

func ownWords(format string, args []any) []string {
	var words []string
	piece, plain := "", 0
	end := func() {
		if quotes := strings.Count(piece, commandQuote); quotes > 0 && quotes%2 == 0 {
			words = append(words, piece)
		}
		piece = ""
	}
	for i, verb := range formatVerb.FindAllStringIndex(format, -1) {
		piece += format[plain:verb[0]]
		plain = verb[1]
		value := fmt.Sprintf(strings.ReplaceAll(format[verb[0]:verb[1]], "%w", "%v"), args[i])
		inCommand := strings.Count(piece, commandQuote)%2 == 1 && !strings.HasSuffix(piece, commandQuote)
		if !inCommand || strings.Contains(value, commandQuote) {
			end()
			continue
		}
		piece += value
	}
	piece += format[plain:]
	end()
	return words
}
