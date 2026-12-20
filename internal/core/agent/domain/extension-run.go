package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	ReasonExitCode         = "exit_code"
	ReasonTrap             = "trap"
	ReasonTimedOut         = "timed_out"
	ReasonOutOfMemory      = "out_of_memory"
	ReasonOutputTooLarge   = "output_too_large"
	ReasonBadOutput        = "bad_output"
	ReasonTooLong          = "too_long"
	ReasonError            = "error"
	ReasonNotStarted       = "not_started"
	ReasonCancelled        = "cancelled"
	ReasonOriginalNotSaved = "original_not_saved"
)

const (
	ExtensionInputCeiling = 4 << 20
	ExtensionShownChars   = 200
	FilterOutputCap       = 64 << 10
)

const FilterSkipped = "Withheld: the call failed before its filters could run, so its result isn't shown."

const (
	CheckPass  = "pass"
	CheckWarn  = "warn"
	CheckBlock = "block"
)

const (
	LocationInside    = "inside"
	LocationOutside   = "outside"
	LocationProtected = "protected"
)

type ActiveExtension struct {
	Name          string
	SHA256        string
	FilterTools   []string
	CheckTools    []string
	EditCheck     bool
	MaxInputBytes int
	Unavailable   string
	Doors         []permission.Door
	Folders       []GrantFolder
	Env           []EnvValue
}

type GrantFolder struct {
	Door  permission.Door
	Path  string
	Mount string
}

type EnvValue struct {
	Name  string
	Value string
}

func (e ActiveExtension) Holds(kind permission.DoorKind) bool {
	return slices.ContainsFunc(e.Doors, func(d permission.Door) bool { return d.Kind == kind })
}

func (e ActiveExtension) ChangesFiles() bool {
	return e.Unavailable == "" && (e.Holds(permission.DoorFilesWrite) || e.Holds(permission.DoorExec))
}

func (e ActiveExtension) Filters(tool string) bool { return slices.Contains(e.FilterTools, tool) }

func (e ActiveExtension) Checks(tool string) bool { return slices.Contains(e.CheckTools, tool) }

type RawStream struct {
	Head  string
	Tail  string
	Total int64
}

func WholeStream(text string) RawStream {
	return RawStream{Head: text, Total: int64(len(text))}
}

func (s RawStream) Omitted() int64 { return s.Total - int64(len(s.Head)+len(s.Tail)) }

type RawCommand struct {
	Line        string
	TimedOut    bool
	ExitCode    int
	HasExitCode bool
	Signal      string
	Stdout      RawStream
	Stderr      RawStream
}

type RawRead struct {
	Path       string
	FirstLine  int
	LastLine   int
	TotalLines int
	Text       RawStream
}

type RawResult struct {
	Source         string
	Lead           string
	MaxOutputBytes int
	Command        *RawCommand
	Read           *RawRead
}

func (r *RawResult) streams() []*RawStream {
	switch {
	case r.Command != nil:
		return []*RawStream{&r.Command.Stdout, &r.Command.Stderr}
	case r.Read != nil:
		return []*RawStream{&r.Read.Text}
	}
	return nil
}

func (r RawResult) TotalBytes() int64 {
	var n int64
	for _, s := range r.streams() {
		n += s.Total
	}
	return n
}

type FilterInput struct {
	Tool   string
	CallID string
	Root   string
	Raw    RawResult
}

type FilterReply struct {
	Replace bool
	Stdout  string
	Stderr  string
	Text    string
}

func (r FilterReply) Bytes() int { return len(r.Stdout) + len(r.Stderr) + len(r.Text) }

type CheckInput struct {
	Kind    string
	Tool    string
	CallID  string
	Root    string
	Command *CommandCheck
	Edit    *EditCheck
}

type CommandCheck struct {
	Line       string
	Args       []string
	Background bool
	Autopilot  bool
}

type EditCheck struct {
	Path     string
	Location string
	Create   bool
	OldText  string
	NewText  string
	Diff     *RawStream
	After    *RawStream
}

type CheckReply struct {
	Action  string
	Message string
}

type ExtensionRun struct {
	Entry    string
	SHA256   string
	Kind     string
	CallID   string
	Status   string
	Reason   string
	Detail   string
	Message  string
	Duration time.Duration
	InBytes  int64
	OutBytes int64
	Original string
}

const (
	RunPassed   = "passed"
	RunReplaced = "replaced"
	RunKept     = "kept"
	RunWarned   = "warned"
	RunBlocked  = "blocked"
	RunFailed   = "failed"
)

func (r ExtensionRun) Line() string {
	switch r.Status {
	case RunReplaced:
		line := fmt.Sprintf("filtered by %s: %s → %s bytes", r.Entry, conversation.GroupDigits(r.InBytes), conversation.GroupDigits(r.OutBytes))
		if r.Original != "" {
			line += " · original: " + r.Original
		}
		return line
	case RunWarned:
		return r.Entry + " warns: " + r.Message
	case RunBlocked:
		return r.Entry + " blocked it: " + r.Message
	case RunFailed:
		line := fmt.Sprintf("the %s %s failed: %s", kindNoun(r.Kind), r.Entry, r.Detail)
		if r.Original != "" {
			line += " · original: " + r.Original
		}
		return line
	}
	return r.Entry + " passed"
}

func kindNoun(kind string) string {
	switch kind {
	case KindOutputFilter:
		return "filter"
	case KindTool:
		return "tool of"
	}
	return "check"
}

type RunError struct {
	Reason string
	Detail string
}

func (e *RunError) Error() string { return e.Detail }

func HideKeys(text string, keys []string) string {
	for _, key := range keys {
		if key != "" {
			text = strings.ReplaceAll(text, key, HiddenKey)
		}
	}
	return text
}

func ExtensionText(text string, keys []string) string {
	return strings.ToValidUTF8(HideKeys(text, keys), "�")
}

func ExtensionShown(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if utf8.RuneCountInString(line) <= ExtensionShownChars {
		return line
	}
	runes := []rune(line)
	return string(runes[:ExtensionShownChars]) + "…"
}

func (r RawResult) ForExtension(keys []string, maxInput int) RawResult {
	out := r
	switch {
	case r.Command != nil:
		c := *r.Command
		c.Line = ExtensionText(c.Line, keys)
		out.Command = &c
	case r.Read != nil:
		rd := *r.Read
		rd.Path = ExtensionText(rd.Path, keys)
		out.Read = &rd
	}
	streams := out.streams()
	budget := min(maxInput, ExtensionInputCeiling)
	share := budget
	if len(streams) > 0 {
		share = budget / len(streams)
	}
	for _, s := range streams {
		*s = CutStream(*s, keys, share)
	}
	return out
}

func CutStream(s RawStream, keys []string, share int) RawStream {
	omitted := s.Omitted()
	head, tail := ExtensionText(s.Head, keys), ExtensionText(s.Tail, keys)
	if omitted == 0 {
		head, tail = ExtensionText(s.Head+s.Tail, keys), ""
	}
	if omitted == 0 && len(head) <= share {
		return RawStream{Head: head, Total: int64(len(head))}
	}
	total := omitted + int64(len(head)+len(tail))
	if omitted == 0 {
		tail = head
	}
	half := share / 2
	if omitted == 0 || len(head) > half {
		head = head[:utf8Start(head, half)]
	}
	if len(tail) > share-half {
		tail = tail[utf8End(tail, len(tail)-(share-half)):]
	}
	return RawStream{Head: head, Tail: tail, Total: total}
}

func utf8Start(s string, n int) int {
	for n > 0 && n < len(s) && !utf8.RuneStart(s[n]) {
		n--
	}
	return n
}

func utf8End(s string, from int) int {
	for from < len(s) && !utf8.RuneStart(s[from]) {
		from++
	}
	return from
}

func ByteCount(n int) string { return conversation.GroupDigits(int64(n)) + " bytes" }

func (r RawResult) Original() string {
	var b strings.Builder
	b.WriteString(r.Lead)
	switch {
	case r.Command != nil:
		for _, s := range []struct {
			label  string
			stream RawStream
		}{{"stdout", r.Command.Stdout}, {"stderr", r.Command.Stderr}} {
			fmt.Fprintf(&b, "%s:\n%s%s", s.label, s.stream.Head, s.stream.Tail)
			if text := s.stream.Head + s.stream.Tail; text != "" && !strings.HasSuffix(text, "\n") {
				b.WriteString("\n")
			}
		}
	case r.Read != nil:
		b.WriteString(r.Read.Text.Head + r.Read.Text.Tail)
	}
	return b.String()
}
