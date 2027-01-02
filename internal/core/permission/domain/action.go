package domain

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
)

type ActionKind int

const (
	ActionCommand ActionKind = iota + 1
	ActionEdit
	ActionSkill
	ActionMCP
	ActionRead
	ActionSearch
	ActionExplore
	ActionShell
	ActionNotes
	ActionToolbox
	ActionBuild
	ActionBuildDiff
	ActionExtension
	ActionBuildReport
	ActionQuestion
	ActionBuildMessage
)

type Location int

const (
	LocationInside Location = iota + 1
	LocationOutside
	LocationProtected
)

type EditChange struct {
	Path     string
	Target   string
	Location Location
	Create   bool
	ReadOnly bool
	Diff     string
	OldText  string
	NewText  string
	Change   string
	Added    int
	Removed  int
}

type QuestionChoice struct {
	Text   string
	Detail string
}

type QuestionChoices []QuestionChoice

func (c *QuestionChoices) List() []QuestionChoice {
	if c == nil {
		return nil
	}
	return *c
}

type SkillRead struct {
	Name string
	File string
}

const ExtensionToolPrefix = "x_"

var toolName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func ValidToolName(name string) bool {
	return toolName.MatchString(name)
}

func (a Action) AllowsWholeTool() bool {
	return a.Kind == ActionMCP || a.Kind == ActionExtension
}

func (a Action) AskTitle() string {
	switch a.Kind {
	case ActionCommand:
		if a.Background {
			return "Run this command in the background?"
		}
		return "Run this command?"
	case ActionEdit:
		if a.Edit.Change != "" {
			return "Change this file?"
		}
		return "Apply this edit?"
	case ActionMCP:
		return "Call this MCP tool?"
	case ActionExtension:
		return "Call this extension tool?"
	case ActionRead:
		return "Read this file?"
	case ActionSearch:
		if a.Read.Location == LocationOutside {
			return "Search outside the project?"
		}
		return "Search inside the project?"
	}
	return "Allow this tool call?"
}

type ExtensionCall struct {
	Entry    string
	SHA256   string
	Tool     string
	Input    string
	Holds    *ExtensionHolds
	ReadOnly bool
}

type MCPCall struct {
	Server      string
	Tool        string
	Arguments   string
	Fingerprint string
	FromEditor  bool
}

type ToolboxLookup struct {
	Operation string
	Query     string
	Group     string
	Tool      string
	Shown     string
	Page      int
}

func (t ToolboxLookup) Describe() string {
	return t.inWords("opened", "searched", "listed")
}

func (t ToolboxLookup) asked() string {
	return t.inWords("open", "search", "list")
}

func (t ToolboxLookup) inWords(open, search, list string) string {
	var text string
	switch t.Operation {
	case ToolboxOpen:
		return open + " " + t.Shown
	case ToolboxSearch:
		text = fmt.Sprintf("%s MCP tools for %q", search, t.Query)
	default:
		text = list + " MCP tools"
	}
	if t.Group != "" {
		text += " of " + t.Group
	}
	if t.Page > 1 {
		text += fmt.Sprintf(", page %d", t.Page)
	}
	return text
}

const (
	ToolboxList   = "list"
	ToolboxSearch = "search"
	ToolboxOpen   = "open"
	ToolboxCall   = "call"
)

type FileRead struct {
	Path       string
	Shown      string
	Real       string
	Linked     bool
	HardLinked bool
	Dir        bool
	Location   Location
	Offset     int
	Limit      int
}

type SearchQuery struct {
	Pattern string
	Name    string
}

type ShellOp struct {
	Operation string
	ID        string
	Wait      time.Duration
}

func (s ShellOp) WaitSeconds() int {
	return int(s.Wait / time.Second)
}

func (s ShellOp) asked(tool string) string {
	call := tool + " " + s.ID
	switch s.Operation {
	case ShellWatch:
		return call + ", to watch it"
	case ShellUnwatch:
		return call + ", to stop watching it"
	}
	return call
}

const (
	ShellOutput  = "output"
	ShellStop    = "stop"
	ShellWatch   = "watch"
	ShellUnwatch = "unwatch"
)

type Action struct {
	Kind       ActionKind
	Tool       string
	Command    string
	Judged     string
	Input      CommandInput
	Dir        string
	Background bool
	Shell      ShellOp
	Edit       EditChange
	Skill      SkillRead
	MCP        MCPCall
	Extension  ExtensionCall
	Read       FileRead
	Search     SearchQuery
	Question   string
	Choices    *QuestionChoices
	Helper     string
	HelperOp   HelperOp
	Notes      string
	Toolbox    ToolboxLookup
	Task       string
	Handoff    *Handoff
	Fresh      bool
	Report     *BuildReport
	DiffPath   string
}

type HelperOp int

const (
	HelperAsk HelperOp = iota
	HelperFollowUp
	HelperClose
)

func (a Action) HelperLabel() string {
	return HelperLabel(a.Helper, a.HelperOp)
}

func HelperLabel(id string, op HelperOp) string {
	switch op {
	case HelperFollowUp:
		return id + " follow-up"
	case HelperClose:
		return "close " + id
	}
	if id == "" {
		return "explore"
	}
	return id
}

func JudgedAs(ownersWord string) string {
	if !wholePath.MatchString(ownersWord) {
		return ownersWord
	}
	return path.Base(ownersWord)
}

func (a Action) ForOwnFolders() Action {
	if a.Judged != "" {
		a.Command = a.Judged
	}
	return a
}

func (a Action) Script() Script {
	return Script{Text: a.Command, Stdin: Input{Given: a.Input.Given(), Text: strings.ReplaceAll(a.Input.Text, unreadMark, "")}}
}
