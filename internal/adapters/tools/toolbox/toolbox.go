package toolbox

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	Name          = "toolbox"
	pageSize      = 25
	maxInputBytes = 1 << 20
	maxQueryRunes = 200
	summaryRunes  = 160

	serverHashBytes = 16
	schema          = `{"type":"object","properties":{"action":{"type":"string","enum":["list","search","open","call"]},"query":{"type":"string"},"server":{"type":"string"},"page":{"type":"integer","minimum":1},"tool":{"type":"string"},"arguments":{"type":"object"}},"required":["action"],"additionalProperties":false}`
	description     = "The tools of the MCP servers the user set up, which aren't sent one by one. " +
		"`list` gives one line per tool: its name, its server and what it does, 25 a page (`page`, from 1). " +
		"`search` finds tools by what they do: `query` holds words such as `create issue`, and a tool matches when its name or description holds them, best matches first; `server` narrows `list` and `search` to one server. " +
		"`open` with `tool` gives that tool's full description and input schema; open a tool before its first call. " +
		"`call` with `tool` and `arguments`, an object that follows the tool's input schema, calls it; the user approves each call as a call of that server's tool."
)

type Entry interface {
	ports.Tool
	Group() string
	Title() string
	Description() string
	Fingerprint() string
}

type Tool struct {
	entries []Entry
	byName  map[string]Entry
}

var _ ports.Tool = (*Tool)(nil)

type input struct {
	Action    *string         `json:"action"`
	Query     *string         `json:"query"`
	Server    *string         `json:"server"`
	Page      *int            `json:"page"`
	Tool      *string         `json:"tool"`
	Arguments *jsontext.Value `json:"arguments"`
}

func New(entries []Entry) (*Tool, error) {
	if len(entries) == 0 {
		return nil, errors.New("toolbox: no tools to hold")
	}
	byName := make(map[string]Entry, len(entries))
	for _, e := range entries {
		if _, dup := byName[e.Name()]; dup {
			return nil, fmt.Errorf("toolbox: two tools named %s", e.Name())
		}
		byName[e.Name()] = e
	}
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b Entry) int { return cmp.Compare(a.Name(), b.Name()) })
	return &Tool{entries: sorted, byName: byName}, nil
}

func (t *Tool) Name() string {
	return Name
}

func (t *Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: Name, Description: description, InputSchema: []byte(schema), ReadOnly: true, Servers: t.servers()}
}

func (t *Tool) servers() []conversation.ToolServer {
	prints := map[string][]string{}
	for _, e := range t.entries {
		prints[e.Group()] = append(prints[e.Group()], e.Name()+" "+e.Fingerprint())
	}
	var servers []conversation.ToolServer
	for _, name := range slices.Sorted(maps.Keys(prints)) {
		sum := sha256.Sum256([]byte(strings.Join(prints[name], "\n")))
		servers = append(servers, conversation.ToolServer{Name: name, Tools: hex.EncodeToString(sum[:serverHashBytes])})
	}
	return servers
}

func (t *Tool) Prepare(ctx context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var in input
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if in.Action == nil {
		return domain.PreparedCall{}, errors.New(`"action" is missing or null`)
	}
	switch *in.Action {
	case permission.ToolboxCall:
		return t.prepareCall(ctx, callID, in)
	case permission.ToolboxOpen:
		return t.prepareOpen(callID, in)
	case permission.ToolboxList, permission.ToolboxSearch:
		return t.prepareFind(callID, *in.Action, in)
	}
	return domain.PreparedCall{}, fmt.Errorf(`"action" must be list, search, open or call, not %q`, *in.Action)
}

func (t *Tool) prepareCall(ctx context.Context, callID string, in input) (domain.PreparedCall, error) {
	if err := only(in, "call", in.Tool != nil, in.Arguments != nil); err != nil {
		return domain.PreparedCall{}, err
	}
	entry, err := t.entry(in.Tool)
	if err != nil {
		return domain.PreparedCall{}, err
	}
	if in.Arguments == nil {
		return domain.PreparedCall{}, fmt.Errorf(`"arguments" is missing: call %s with an object that follows its input schema, {} when it takes none`, entry.Name())
	}
	return entry.Prepare(ctx, callID, *in.Arguments)
}

func (t *Tool) prepareOpen(callID string, in input) (domain.PreparedCall, error) {
	if err := only(in, "open", in.Tool != nil, false); err != nil {
		return domain.PreparedCall{}, err
	}
	entry, err := t.entry(in.Tool)
	if err != nil {
		return domain.PreparedCall{}, err
	}
	lookup := permission.ToolboxLookup{Operation: permission.ToolboxOpen, Tool: entry.Name(), Group: entry.Group(), Shown: entry.Group() + "." + entry.Title()}
	return t.lookup(callID, lookup), nil
}

func (t *Tool) prepareFind(callID, operation string, in input) (domain.PreparedCall, error) {
	if in.Tool != nil || in.Arguments != nil {
		return domain.PreparedCall{}, fmt.Errorf(`%s takes "query", "server" and "page"; "tool" and "arguments" are for open and call`, operation)
	}
	lookup := permission.ToolboxLookup{Operation: operation}
	if operation == permission.ToolboxSearch {
		if in.Query == nil || strings.TrimSpace(*in.Query) == "" {
			return domain.PreparedCall{}, errors.New(`search needs "query", the words to look for`)
		}
		if n := len([]rune(*in.Query)); n > maxQueryRunes {
			return domain.PreparedCall{}, fmt.Errorf(`"query" is %d characters, over the %d-character limit`, n, maxQueryRunes)
		}
		lookup.Query = *in.Query
	} else if in.Query != nil {
		return domain.PreparedCall{}, errors.New(`list takes no "query"; use search to look for words`)
	}
	if in.Server != nil {
		if !slices.ContainsFunc(t.entries, func(e Entry) bool { return e.Group() == *in.Server }) {
			return domain.PreparedCall{}, fmt.Errorf("no server is named %q; the servers are %s", *in.Server, strings.Join(t.groups(), ", "))
		}
		lookup.Group = *in.Server
	}
	if in.Page != nil {
		if *in.Page < 1 {
			return domain.PreparedCall{}, errors.New(`"page" must be 1 or more`)
		}
		if *in.Page > 1 {
			lookup.Page = *in.Page
		}
	}
	return t.lookup(callID, lookup), nil
}

func only(in input, operation string, hasTool, hasArguments bool) error {
	if in.Query != nil || in.Server != nil || in.Page != nil {
		return fmt.Errorf(`%s doesn't take "query", "server" or "page"; they are for list and search`, operation)
	}
	if !hasTool {
		return fmt.Errorf(`%s needs "tool", a name that list or search gave`, operation)
	}
	if hasArguments && operation != permission.ToolboxCall {
		return fmt.Errorf(`%s takes no "arguments"; they are for call`, operation)
	}
	return nil
}

func (t *Tool) entry(name *string) (Entry, error) {
	entry, ok := t.byName[*name]
	if !ok {
		return nil, fmt.Errorf("no tool is named %q; search finds a tool by what it does", *name)
	}
	return entry, nil
}

func (t *Tool) groups() []string {
	var groups []string
	for _, e := range t.entries {
		if !slices.Contains(groups, e.Group()) {
			groups = append(groups, e.Group())
		}
	}
	slices.Sort(groups)
	return groups
}

func (t *Tool) lookup(callID string, lookup permission.ToolboxLookup) domain.PreparedCall {
	return domain.PreparedCall{
		CallID: callID,
		Tool:   Name,
		Action: permission.Action{Kind: permission.ActionToolbox, Tool: Name, Toolbox: lookup},
	}
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionToolbox {
		entry, ok := t.byName[call.Tool]
		if !ok {
			return domain.Outcome{}, fmt.Errorf("toolbox: call %s names %s, which the toolbox doesn't hold", call.CallID, call.Tool)
		}
		return entry.Execute(ctx, call, hooks)
	}
	lookup := call.Action.Toolbox
	if lookup.Operation == permission.ToolboxOpen {
		entry, ok := t.byName[lookup.Tool]
		if !ok {
			return domain.Outcome{}, fmt.Errorf("toolbox: call %s opens %s, which the toolbox doesn't hold", call.CallID, lookup.Tool)
		}
		spec := entry.Spec()
		text := fmt.Sprintf("%s\n\n%s\n\nInput schema:\n%s\n\nCall it with {\"action\": \"call\", \"tool\": %q, \"arguments\": {...}}.", entry.Name(), spec.Description, spec.InputSchema, entry.Name())
		return domain.Outcome{Status: domain.StatusCompleted, Content: text}, nil
	}
	return domain.Outcome{Status: domain.StatusCompleted, Content: t.find(lookup)}, nil
}

func (t *Tool) find(lookup permission.ToolboxLookup) string {
	var found []Entry
	words := queryWords(lookup.Query)
	scores := map[string]int{}
	for _, e := range t.entries {
		if lookup.Group != "" && e.Group() != lookup.Group {
			continue
		}
		if lookup.Operation == permission.ToolboxSearch {
			score := matchScore(e, words)
			if score == 0 {
				continue
			}
			scores[e.Name()] = score
		}
		found = append(found, e)
	}
	slices.SortStableFunc(found, func(a, b Entry) int { return cmp.Compare(scores[b.Name()], scores[a.Name()]) })
	page := max(lookup.Page, 1)
	pages := max((len(found)+pageSize-1)/pageSize, 1)
	var b strings.Builder
	what := domain.Plural(len(found), "tool", "tools")
	if lookup.Group != "" {
		what += " of " + lookup.Group
	}
	switch {
	case len(found) == 0 && lookup.Operation == permission.ToolboxSearch:
		fmt.Fprintf(&b, "No %s match %q. Try other words, or list them all.", what, lookup.Query)
		return b.String()
	case page > pages:
		fmt.Fprintf(&b, "There %s %d %s on %s, so page %d is empty.", domain.Plural(len(found), "is", "are"), len(found), what, domain.CountOf(pages, "page", "pages"), page)
		return b.String()
	case lookup.Operation == permission.ToolboxSearch:
		match := domain.Plural(len(found), "matches", "match")
		fmt.Fprintf(&b, "%d %s %s %q, best first; page %d of %d:\n", len(found), what, match, lookup.Query, page, pages)
	default:
		fmt.Fprintf(&b, "%d %s; page %d of %d:\n", len(found), what, page, pages)
	}
	for _, e := range found[(page-1)*pageSize : min(page*pageSize, len(found))] {
		fmt.Fprintf(&b, "%s (%s): %s\n", e.Name(), e.Group(), summary(e.Description()))
	}
	if page < pages {
		fmt.Fprintf(&b, "More on page %d.\n", page+1)
	}
	b.WriteString("Open a tool to see its input schema before you call it.")
	return b.String()
}

const tellingRunes = 3

func queryWords(query string) []string {
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	telling := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return utf8.RuneCountInString(w) < tellingRunes })
	if len(telling) == 0 {
		return words
	}
	return telling
}

func matchScore(e Entry, words []string) int {
	name := strings.ToLower(e.Name())
	text := strings.ToLower(e.Description())
	score := 0
	for _, w := range words {
		switch {
		case strings.Contains(name, w):
			score += 3
		case strings.Contains(text, w):
			score++
		}
	}
	return score
}

func summary(description string) string {
	line, _, _ := strings.Cut(description, "\n")
	if r := []rune(line); len(r) > summaryRunes {
		line = string(r[:summaryRunes]) + "…"
	}
	return line
}
