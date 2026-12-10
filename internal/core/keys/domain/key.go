package domain

import (
	"errors"
	"strings"
	"unicode"
)

var (
	ErrKeyMissing = errors.New("no API key found")
	ErrKeyInvalid = errors.New("the API key is empty or contains spaces or control characters")
)

const redacted = "[redacted]"

type Key struct {
	value string
}

func NewKey(value string) (Key, error) {
	if value == "" || strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return Key{}, ErrKeyInvalid
	}
	return Key{value: value}, nil
}

func (k Key) Reveal() string {
	return k.value
}

func (k Key) String() string {
	return redacted
}

func (k Key) GoString() string {
	return redacted
}
