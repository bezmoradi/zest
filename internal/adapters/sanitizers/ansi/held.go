package ansi

import (
	"slices"
	"strings"
	"unicode"
)

const (
	blackFlag = 0x1f3f4
	tagBase   = 0xe0000
	cancelTag = 0xe007f

	endOfText = 0
)

var taggedFlags = []string{tagged("gbeng"), tagged("gbsct"), tagged("gbwls")}

type heldRunes struct {
	follows rune
	runes   []rune
}

func tagged(region string) string {
	var b strings.Builder
	for _, r := range region {
		b.WriteRune(tagBase + r)
	}
	b.WriteRune(cancelTag)
	return b.String()
}

func (s *stream) holds(r rune) bool {
	switch {
	case !s.prose || !s.root:
		return false
	case asciiLetter(s.held.follows) && joiner(r):
		s.held.runes = append(s.held.runes, r)
		return true
	case s.held.follows == blackFlag:
		return s.holdsTag(r)
	}
	return false
}

func (s *stream) holdsTag(r rune) bool {
	tags := string(append(slices.Clone(s.held.runes), r))
	if !slices.ContainsFunc(taggedFlags, func(flag string) bool { return strings.HasPrefix(flag, tags) }) {
		return false
	}
	s.held.runes = append(s.held.runes, r)
	if slices.Contains(taggedFlags, tags) {
		s.out.WriteString(tags)
		s.held = heldRunes{}
	}
	return true
}

func (s *stream) release() {
	s.releaseBefore(endOfText)
}

func (s *stream) releaseBefore(next rune) {
	joins := asciiLetter(s.held.follows) && !asciiLetter(next) && next != esc
	held := s.held.runes
	s.held.runes = nil
	if next != esc {
		s.held.follows = next
	}
	for _, r := range held {
		if joins {
			s.out.WriteRune(r)
			continue
		}
		s.visible(r)
	}
}

func asciiLetter(r rune) bool {
	return r <= unicode.MaxASCII && unicode.IsLetter(r)
}
