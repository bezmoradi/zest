package wire

import (
	"strings"
	"unicode/utf8"
)

const (
	maxExcerptRunes = 300
	maxMessageRunes = 2 * maxExcerptRunes
	maxIDRunes      = 128
	excerptCut      = "…"
)

type KeyHider struct {
	hide func(text string) string
	mark string
	used bool
}

type Key interface {
	Reveal() string
	String() string
}

func NewKeyHider(hide func(text string) string, key Key) KeyHider {
	return KeyHider{hide: hide, mark: key.String(), used: key.Reveal() != ""}
}

func (h KeyHider) HasKey() bool {
	return h.used
}

func (h KeyHider) Hide(text string) string {
	return h.hide(text)
}

func (h KeyHider) Message(text string) string {
	return h.cut(h.hide(text), maxMessageRunes)
}

func (h KeyHider) ServerID(id string) string {
	return h.cut(oneLine(h.hide(id)), maxIDRunes)
}

func (h KeyHider) excerpt(raw []byte, sanitize func(string) string) string {
	return h.cut(oneLine(sanitize(oneLine(h.hide(string(raw))))), maxExcerptRunes)
}

func (h KeyHider) cut(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	kept := len(string([]rune(text)[:limit]))
	return strings.TrimSpace(text[:h.outsideMark(text, kept)]) + excerptCut
}

func (h KeyHider) outsideMark(text string, at int) int {
	reach := min(at+len(h.mark)-1, len(text))
	if start := strings.LastIndex(text[:reach], h.mark); start >= 0 && start+len(h.mark) > at {
		return start
	}
	return at
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
