package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

const (
	AnyArguments       = "*"
	PrefixCovers       = "any command that starts with "
	forbiddenWordChars = "'\"$`\\*?[]{}~;|&<>()#"
	allowEntryWarning  = "%s lets %s run without asking, under autopilot too; an approval prompt's a key never offers such an entry, since it covers a command that always asks"
)

type Entry struct {
	Words  []string
	Prefix bool
}

func (e Entry) PrefixMeans() string {
	if !e.Prefix {
		return ""
	}
	return PrefixCovers + strings.Join(e.Words, " ")
}

func ExactEntry(words ...string) Entry {
	return Entry{Words: slices.Clone(words)}
}

func PrefixEntry(words ...string) Entry {
	return Entry{Words: slices.Clone(words), Prefix: true}
}

func DefaultEntries() []Entry {
	return []Entry{
		PrefixEntry("ls"),
		ExactEntry("pwd"),
		ExactEntry("git", "status", "--porcelain"),
	}
}

func PlainWord(word string) bool {
	if word == "" {
		return false
	}
	for _, r := range word {
		if r == unicode.ReplacementChar || unicode.IsSpace(r) || !unicode.IsGraphic(r) || strings.ContainsRune(forbiddenWordChars, r) {
			return false
		}
	}
	return true
}

func (e Entry) Validate() error {
	if len(e.Words) == 0 {
		if e.Prefix {
			return errors.New("a prefix entry needs at least one word")
		}
		return errors.New("an entry needs at least one word")
	}
	for i, w := range e.Words {
		if w == "" {
			return fmt.Errorf("word %d is empty", i+1)
		}
		if !PlainWord(w) {
			return fmt.Errorf("word %d, %q, isn't one plain word: it may not hold whitespace, quotes, control characters or any of $ ` \\ * ? [ ] { } ~ ; | & < > ( ) #", i+1, w)
		}
	}
	return nil
}

func (e Entry) Matches(words []string) bool {
	return len(words) > 0 && e.names(words[0], words[1:])
}

func (e Entry) names(program string, args []string) bool {
	if len(e.Words) == 0 || e.Words[0] != program {
		return false
	}
	named := e.Words[1:]
	if e.Prefix {
		return len(args) >= len(named) && slices.Equal(args[:len(named)], named)
	}
	return slices.Equal(args, named)
}

func (e Entry) Equal(other Entry) bool {
	return e.Prefix == other.Prefix && slices.Equal(e.Words, other.Words)
}

func (e Entry) String() string {
	quoted := make([]string, len(e.Words))
	for i, w := range e.Words {
		quoted[i] = quoteWord(w)
	}
	list := "[" + strings.Join(quoted, ", ") + "]"
	if e.Prefix {
		return "{ prefix = " + list + " }"
	}
	return list
}

func (e Entry) Typed() string {
	rule := strings.Join(e.Words, " ")
	if e.Prefix {
		rule += " " + AnyArguments
	}
	return rule
}

func quoteWord(w string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range w {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func (e Entry) SkipsAsking(ask Asklist) string {
	covered := e.alwaysAskCovered(ask)
	if covered == "" && AlwaysAsksWhy(Reach(nil, Call{Words: e.Words}).Words(), ask) != "" {
		covered = shown(e.Words)
	}
	return covered
}

func AllowEntryWarning(e Entry, ask Asklist) string {
	covered := e.SkipsAsking(ask)
	if covered == "" {
		return ""
	}
	return fmt.Sprintf(allowEntryWarning, e.Typed(), covered)
}

const maxPrefixWords = 64

func EntryChoices(words []string, ask Asklist) []Entry {
	if len(words) == 0 {
		return nil
	}
	choices := []Entry{ExactEntry(words...)}
	for n := min(len(words), maxPrefixWords); n >= 1; n-- {
		prefix := PrefixEntry(words[:n]...)
		if prefix.coversAlwaysAsk(ask) || prefix.OpensFileChanger() {
			break
		}
		choices = append(choices, prefix)
	}
	return choices
}

type Allowlist struct {
	Entries []Entry
}

func (a Allowlist) Match(words []string) (Entry, bool) {
	for _, e := range a.Entries {
		if e.Matches(words) {
			return e, true
		}
	}
	return Entry{}, false
}

func (a Allowlist) MissingDefaults() []Entry {
	var missing []Entry
	for _, e := range DefaultEntries() {
		if !a.Has(e) {
			missing = append(missing, e)
		}
	}
	return missing
}

func (a Allowlist) MissingDefaultCovers(s Survey) bool {
	if !s.Listable() || s.AlwaysAsks != "" {
		return false
	}
	_, covered := Allowlist{Entries: a.MissingDefaults()}.Match(s.Words)
	return covered
}

func (a Allowlist) Has(entry Entry) bool {
	return slices.ContainsFunc(a.Entries, entry.Equal)
}
