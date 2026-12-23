package domain

import (
	"errors"
	"strings"
	"unicode"
)

var (
	ErrKeyMissing = errors.New("no API key found")
	ErrKeyInvalid = errors.New("the API key is empty or contains spaces or control characters")
	ErrKeyRefused = errors.New("the API key's store was refused")
)

const hidden = "[Zest's API key, hidden]"

type Key struct {
	secret *string
}

func NewKey(value string) (Key, error) {
	if value == "" || strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return Key{}, ErrKeyInvalid
	}
	return Key{secret: &value}, nil
}

func (k Key) Reveal() string {
	if k.secret == nil {
		return ""
	}
	return *k.secret
}

func (k Key) Redact(text string) string {
	if k.secret == nil {
		return text
	}
	return strings.ReplaceAll(text, *k.secret, hidden)
}

func (k Key) String() string {
	return hidden
}

func (k Key) GoString() string {
	return hidden
}

type reasonError struct {
	reason string
	kind   error
}

func (e reasonError) Error() string { return e.reason }

func (e reasonError) Unwrap() error { return e.kind }

func Missing(reason string) error {
	return reasonError{reason: reason, kind: ErrKeyMissing}
}

func Refused(reason string) error {
	return reasonError{reason: reason, kind: ErrKeyRefused}
}
