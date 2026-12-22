package domain

import "strings"

type Hint string

const (
	HintNetwork       Hint = "uses the network"
	HintDeletes       Hint = "deletes files"
	HintWritesOutside Hint = "writes outside the project"
	HintProjectCode   Hint = "runs project code"
)

type Call struct {
	Words   []string
	AfterCd bool
	Pipe    int
	Stdin   bool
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
