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
	Items         []string
	ViewTools     []string
	Answers       bool
	Commands      []ExtensionCommand
	Sign          string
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

type RawBackground struct {
	ShellID      string
	Line         string
	Running      bool
	ExitCode     int
	HasExitCode  bool
	Signal       string
	Output       RawStream
	LeftOutBytes int64
}

type SearchMatch struct {
	Path string
	Line int
	Text string
}

type RawSearch struct {
	Path     string
	Pattern  string
	Name     string
	Matches  []SearchMatch
	Files    []string
	Complete bool
	Text     RawStream
}

type RawSkill struct {
	Skill string
	File  string
	Text  RawStream
}

const (
	MCPBlockText  = "text"
	MCPBlockOther = "other"
)

type MCPBlock struct {
	Kind string
	Text string
}

type RawMCP struct {
	Server    string
	Name      string
	Arguments string
	IsError   bool
	Blocks    []MCPBlock
	Text      RawStream
}

type RawExplore struct {
	Helper   string
	Question string
	Answer   RawStream
}

type RawResult struct {
	Source         string
	Lead           string
	Trail          string
	MaxOutputBytes int
	Command        *RawCommand
	Background     *RawBackground
	Read           *RawRead
	Search         *RawSearch
	Skill          *RawSkill
	MCP            *RawMCP
	Explore        *RawExplore
}

func (r *RawResult) streams() []*RawStream {
	switch {
	case r.Command != nil:
		return []*RawStream{&r.Command.Stdout, &r.Command.Stderr}
	case r.Background != nil:
		return []*RawStream{&r.Background.Output}
	case r.Read != nil:
		return []*RawStream{&r.Read.Text}
	case r.Search != nil:
		return []*RawStream{&r.Search.Text}
	case r.Skill != nil:
		return []*RawStream{&r.Skill.Text}
	case r.MCP != nil:
		return []*RawStream{&r.MCP.Text}
	case r.Explore != nil:
		return []*RawStream{&r.Explore.Answer}
	}
	return nil
}

func (r RawResult) Text() string {
	streams := r.streams()
	if len(streams) != 1 {
		return ""
	}
	return streams[0].Head + streams[0].Tail
}

func (r RawResult) WithText(text string) RawResult {
	switch {
	case r.Background != nil:
		b := *r.Background
		b.Output = WholeStream(text)
		r.Background = &b
	case r.Read != nil:
		rd := *r.Read
		rd.Text = WholeStream(text)
		r.Read = &rd
	case r.Search != nil:
		sr := *r.Search
		sr.Text = WholeStream(text)
		r.Search = &sr
	case r.Skill != nil:
		sk := *r.Skill
		sk.Text = WholeStream(text)
		r.Skill = &sk
	case r.MCP != nil:
		m := *r.MCP
		m.Text = WholeStream(text)
		r.MCP = &m
	case r.Explore != nil:
		e := *r.Explore
		e.Answer = WholeStream(text)
		r.Explore = &e
	}
	return r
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
	Tool     string
	CallID   string
	Status   string
	Reason   string
	Detail   string
	Message  string
	Duration time.Duration
	InBytes  int64
	OutBytes int64
	Original string
	Chained  bool
	InPrompt bool
}

const (
	RunPassed   = "passed"
	RunReplaced = "replaced"
	RunKept     = "kept"
	RunWarned   = "warned"
	RunBlocked  = "blocked"
	RunFailed   = "failed"
)

func (r ExtensionRun) Drawn() bool {
	return r.Status != RunPassed && r.Status != RunKept && !r.InPrompt
}

func (r ExtensionRun) Line() string {
	switch r.Status {
	case RunReplaced:
		line := fmt.Sprintf("filtered by %s: %s → %s", r.Entry, conversation.GroupDigits(r.InBytes), ByteCount(int(r.OutBytes)))
		if r.Original != "" && !r.Chained {
			line += " · original: " + r.Original
		}
		return line
	case RunWarned:
		return r.Entry + " warns: " + r.Message
	case RunBlocked:
		return r.Entry + " blocked it: " + r.Message
	case RunFailed:
		line := fmt.Sprintf("the %s failed: %s", r.what(), r.Detail)
		if r.Original != "" && !r.Chained {
			line += " · original: " + r.Original
		}
		return line
	}
	return r.Entry + " passed"
}

func (r ExtensionRun) what() string {
	switch r.Kind {
	case KindOutputFilter:
		return "filter " + r.Entry
	case KindTool:
		return "tool " + r.Tool + " of the extension " + r.Entry
	}
	return "check " + r.Entry
}

type RunError struct {
	Reason      string
	Detail      string
	BeforeStart bool
}

func (e *RunError) Error() string { return e.Detail }

func (e *RunError) Started() bool { return e.Reason != ReasonNotStarted && !e.BeforeStart }

func HideKeys(text string, keys []string) string {
	for _, key := range keys {
		if key == "" || !strings.Contains(text, key) {
			continue
		}
		parts := strings.Split(text, HiddenKey)
		for i, part := range parts {
			parts[i] = strings.ReplaceAll(part, key, HiddenKey)
		}
		text = strings.Join(parts, HiddenKey)
	}
	return text
}

func HideAsShown(text string, hide, sanitize func(string) string) string {
	hidden := hide(text)
	unmarked := strings.ReplaceAll(hidden, HiddenKey, "")
	if splitKeyShows := strings.Contains(hide(sanitize(unmarked)), HiddenKey); splitKeyShows {
		return hide(sanitize(hidden))
	}
	return hidden
}

func ExtensionText(text string, keys []string) string {
	return strings.ToValidUTF8(HideKeys(text, keys), "�")
}

func ExtensionShown(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if utf8.RuneCountInString(line) <= ExtensionShownChars {
		return line
	}
	kept := len(string([]rune(line)[:ExtensionShownChars]))
	return line[:BeforeHiddenKey(line, kept)] + "…"
}

func (r RawResult) ForExtension(keys []string, maxInput int) RawResult {
	out := r
	switch {
	case r.Command != nil:
		c := *r.Command
		c.Line = ExtensionText(c.Line, keys)
		out.Command = &c
	case r.Background != nil:
		b := *r.Background
		b.Line = ExtensionText(b.Line, keys)
		out.Background = &b
	case r.Read != nil:
		rd := *r.Read
		rd.Path = ExtensionText(rd.Path, keys)
		out.Read = &rd
	case r.Search != nil:
		out.Search = r.Search.forExtension(keys)
	case r.Skill != nil:
		sk := *r.Skill
		sk.Skill, sk.File = ExtensionText(sk.Skill, keys), ExtensionText(sk.File, keys)
		out.Skill = &sk
	case r.MCP != nil:
		out.MCP = r.MCP.forExtension(keys)
	case r.Explore != nil:
		e := *r.Explore
		e.Helper, e.Question = ExtensionText(e.Helper, keys), ExtensionText(e.Question, keys)
		out.Explore = &e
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

func (r *RawSearch) forExtension(keys []string) *RawSearch {
	s := *r
	s.Path, s.Pattern, s.Name = ExtensionText(s.Path, keys), ExtensionText(s.Pattern, keys), ExtensionText(s.Name, keys)
	s.Matches = make([]SearchMatch, len(r.Matches))
	for i, m := range r.Matches {
		s.Matches[i] = SearchMatch{Path: ExtensionText(m.Path, keys), Line: m.Line, Text: ExtensionText(m.Text, keys)}
	}
	s.Files = make([]string, len(r.Files))
	for i, f := range r.Files {
		s.Files[i] = ExtensionText(f, keys)
	}
	return &s
}

func (r *RawMCP) forExtension(keys []string) *RawMCP {
	m := *r
	m.Server, m.Name, m.Arguments = ExtensionText(m.Server, keys), ExtensionText(m.Name, keys), ExtensionText(m.Arguments, keys)
	m.Blocks = make([]MCPBlock, len(r.Blocks))
	for i, b := range r.Blocks {
		m.Blocks[i] = MCPBlock{Kind: b.Kind, Text: ExtensionText(b.Text, keys)}
	}
	return &m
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
		head = head[:BeforeHiddenKey(head, utf8Start(head, half))]
	}
	if len(tail) > share-half {
		tail = tail[AfterHiddenKey(tail, utf8End(tail, len(tail)-(share-half))):]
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

func ByteCount(n int) string {
	if n == 1 {
		return "1 byte"
	}
	return conversation.GroupDigits(int64(n)) + " bytes"
}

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
	default:
		for _, s := range r.streams() {
			b.WriteString(s.Head + s.Tail)
		}
	}
	if r.Trail != "" {
		if !strings.HasSuffix(b.String(), "\n") {
			b.WriteString("\n")
		}
		b.WriteString(r.Trail)
	}
	return b.String()
}
