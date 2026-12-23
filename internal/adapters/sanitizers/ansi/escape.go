package ansi

import (
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi/parser"
)

type reading int

const (
	goesOn reading = iota
	keptAside
	resets
	aborts
)

func readingOf(state, b byte, length int) reading {
	switch {
	case inString(state) && b == '\n':
		return aborts
	case !inString(state) && b >= utf8.RuneSelf:
		return resets
	case length >= maxStringBytes:
		return aborts
	case b >= utf8.RuneSelf:
		return keptAside
	}
	return goesOn
}

func NextInEscape(state, b byte, length int) (next byte, shown, opened bool) {
	switch readingOf(state, b, length) {
	case aborts, resets:
		return parser.GroundState, true, false
	case keptAside:
		return state, false, false
	case goesOn:
	}
	next, action := parser.Table.Transition(state, b)
	if printsControl(action, b) {
		return next, true, false
	}
	return next, false, state == parser.EscapeState && (inString(next) || next == parser.DcsEntryState)
}

func printsControl(action parser.Action, b byte) bool {
	return action == parser.ExecuteAction && b != esc
}

func inString(state parser.State) bool {
	switch state {
	case parser.OscStringState, parser.DcsStringState, parser.SosStringState, parser.PmStringState, parser.ApcStringState:
		return true
	}
	return false
}
