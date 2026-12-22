package domain

import (
	"maps"
	"slices"
	"strings"
)

type Hint string

const (
	HintNetwork       Hint = "uses the network"
	HintDeletes       Hint = "deletes files"
	HintWritesOutside Hint = "writes outside the project"
	HintProjectCode   Hint = "runs project code"
)

type Input int

const (
	InputNone Input = iota
	InputShown
	InputHidden
	InputDownload
)

type Origin struct {
	Kind Input
	By   string
}

type Context struct {
	AfterCd  bool
	Folders  []string
	Found    bool
	Stdin    Origin
	Values   map[string]Origin
	Replaced []string
}

type Call struct {
	Context

	Words      []string
	Downloaded []string
	Args       Origin
	Wrapper    []string
	Open       bool
}

type Write struct {
	Path    string
	AfterCd bool
}

type Classification struct {
	Simple     bool
	QuotedWord bool
	Words      []string
	Hints      []Hint
	PathTrap   string
	Unreadable bool
	Calls      []Call
	Writes     []Write
	Folders    []string
	RealRoot   string
	RealPath   func(path string) (string, bool)
	IsFolder   func(path string) bool
}

const (
	PositionalValues = "@"
	ReplacedValues   = "{"
	openFileValue    = "&"
)

func (s Origin) Or(other Origin) Origin {
	if other.Kind > s.Kind {
		return other
	}
	return s
}

func OpenFile(number string) string {
	return openFileValue + number
}

func IsOpenFile(name string) bool {
	return strings.HasPrefix(name, openFileValue)
}

func (c Context) Holding(name string, value Origin) Context {
	values := maps.Clone(c.Values)
	if values == nil {
		values = map[string]Origin{}
	}
	values[name] = value
	c.Values = values
	return c
}

func (c Context) HoldsReplaced(text string) bool {
	return slices.ContainsFunc(c.Replaced, func(r string) bool { return strings.Contains(text, r) })
}

const unreadMark = "\x00"

func UnreadWord(written string) string {
	return unreadMark + written
}

func Unread(word string) bool {
	return strings.HasPrefix(word, unreadMark)
}

func Written(word string) string {
	return strings.TrimPrefix(word, unreadMark)
}
