package domain

import (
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
	InputUntold
	InputDownload
)

type Origin struct {
	Kind Input
	By   string
	Text string
}

type Context struct {
	Place

	Found       bool
	Stdin       Origin
	Values      *Values
	Replaced    []string
	Listed      []Listed
	Functions   *Definitions
	Depth       int
	Shell       string
	LastStaysIn bool
	KeepsTraps  bool
	Globs       GlobSettings
	Captured    bool

	WrittenOut bool
	Pick       int
	Given      *Given
}

type Call struct {
	Context

	Words      []string
	Typed      string
	Patterns   map[string]string
	Temps      map[string]TempFile
	Temporary  map[string]string
	Settled    map[string]string
	Downloaded []string
	Files      []string
	Scripts    []string
	Upstream   [][]string
	Piped      bool
	Args       Origin
	Wrapper    []string
	OneByOne   bool
	Open       bool
	Read       bool
}

type Write struct {
	Place

	Path    string
	Globs   GlobSettings
	Listed  []Listed
	Implied bool
}

type Classification struct {
	Start    string
	ExitTrap bool

	Simple                   bool
	QuotedWord               bool
	Words                    []string
	Hints                    []Hint
	PathTrap                 string
	Unreadable               bool
	Calls                    []Call
	TooDeep                  bool
	Writes                   []Write
	Reads                    []Write
	Sources                  []string
	HoldsText, EvaluatesText bool
	Gives                    bool
	GivenNames               GivenNames
	Ways                     int
	RealRoot                 string
	RealPath                 func(path string) (string, bool)
	IsFolder                 func(path string) bool
	Exists                   func(path string) bool
	HoldsNothing             func(path string) bool
	ReadText                 func(path string) (text string, ok bool)
	Ignored                  func(path string, effort *Effort) IgnoreFinding
	WalkFolder               FolderWalk
	Expand                   func(pattern string, settings GlobSettings, effort *Effort) (found []string, whole bool)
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

func (c Context) Holding(name string, value Origin) Context {
	c.Values = c.Values.Over()
	c.Values.Hold(name, value)
	return c
}

func (c Context) HoldsReplaced(text string) bool {
	return slices.ContainsFunc(c.Replaced, func(r string) bool { return strings.Contains(text, r) })
}

const (
	unreadMark = "\x00"
	addedMark  = unreadMark + "\x01"

	escapedInQuotes = "$`\"\\"
	expansionChars  = "$`{\"'\\"
)

func UnreadWord(written string) string {
	return unreadMark + written
}

func AddedWord(written string) string {
	return addedMark + written
}

func Unread(word string) bool {
	return strings.HasPrefix(word, unreadMark)
}

func added(word string) bool {
	return strings.HasPrefix(word, addedMark)
}

func Written(word string) string {
	if added(word) {
		return word[len(addedMark):]
	}
	return strings.TrimPrefix(word, unreadMark)
}

func opening(word string) string {
	if !Unread(word) {
		return word
	}
	word = Written(word)
	for {
		rest := strings.TrimPrefix(word, "$")
		if rest == "" || rest[0] != '"' && rest[0] != '\'' {
			return word
		}
		word = rest[1:]
	}
}

func InHome(word, home string) (path string, ok bool) {
	bare := inputQuotes.Replace(Written(word))
	for _, start := range homeSpellings {
		rest, found := strings.CutPrefix(bare, start)
		if found && home != "" && (rest == "" || rest[0] == '/') && !strings.ContainsAny(rest, expansionChars+GlobChars) {
			return home + rest, true
		}
	}
	return "", false
}

func runsProcess(word string) bool {
	return strings.HasPrefix(Written(word), "<(") || strings.HasPrefix(Written(word), ">(")
}

func readableStart(word, home string) string {
	bare := inputQuotes.Replace(Written(word))
	if runsProcess(word) {
		return ""
	}
	before := ""
	for _, start := range homeSpellings {
		if rest, found := strings.CutPrefix(bare, start); found && home != "" && strings.HasPrefix(rest, "/") {
			before, bare = home, rest
			break
		}
	}
	if at := strings.IndexAny(bare, expansionChars+GlobChars); at >= 0 {
		bare = bare[:at]
	}
	return before + bare
}

func oneWord(word string) bool {
	written := Written(word)
	if strings.ContainsAny(written, `'\@`) {
		return false
	}
	quoted := false
	return !slices.ContainsFunc(strings.Split(written, `"`), func(part string) bool {
		quoted = !quoted
		return quoted && strings.ContainsAny(part, "$`{")
	})
}

func mayHoldOptions(word string) bool {
	start := opening(word)
	return strings.HasPrefix(start, "-") || !oneWord(word) && (start == "" || strings.ContainsAny(start[:1], expansionChars+GlobChars))
}

func BraceExpands(text string) bool {
	open := strings.IndexByte(text, '{')
	if open < 0 {
		return false
	}
	inner := text[open:]
	end := strings.LastIndexByte(inner, '}')
	return end > 0 && (strings.Contains(inner[:end], ",") || strings.Contains(inner[:end], ".."))
}

func Spelled(word string) string {
	written := Written(word)
	if !Unread(word) || len(written) < 2 || written[0] != '"' || written[len(written)-1] != '"' {
		return written
	}
	var b strings.Builder
	inner := written[1 : len(written)-1]
	for i := 0; i < len(inner); i++ {
		switch {
		case inner[i] == '"':
			return written
		case inner[i] == '\\' && i+1 < len(inner) && strings.IndexByte(escapedInQuotes, inner[i+1]) >= 0:
			i++
		}
		b.WriteByte(inner[i])
	}
	return b.String()
}
