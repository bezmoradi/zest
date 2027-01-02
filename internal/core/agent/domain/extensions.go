package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	ExtensionABI           = 1
	ExtensionRevision      = 0
	minExtensionMemoryMiB  = 16
	MaxExtensionMemoryMiB  = 512
	minExtensionTimeout    = 1
	maxExtensionTimeout    = 600
	MinExtensionInputBytes = 65_536
	maxExtensionInputBytes = 4_194_304
	maxExtensionTools      = 32
	maxExtensionToolName   = 24
	maxExtensionToolText   = 8 << 10
	maxExtensionToolSchema = 64 << 10
	MaxDrawnOutputBytes    = 64 << 10
)

const (
	KindOutputFilter = "output_filter"
	KindCommandCheck = "command_check"
	KindEditCheck    = "edit_check"
	KindTool         = "tool"
	KindPanel        = "panel"
	KindView         = "view"
	KindAnswer       = "answer"
	KindCommand      = "command"
	KindCompletion   = "completion"
)

var ExtensionKindNames = []string{KindOutputFilter, KindCommandCheck, KindEditCheck, KindTool, KindPanel, KindView, KindAnswer, KindCommand, KindCompletion}

const (
	SourceCommand    = "command"
	SourceBackground = "background"
	SourceRead       = "read"
	SourceSearch     = "search"
	SourceSkill      = "skill"
	SourceMCP        = "mcp"
	SourceExplore    = "explore"
)

var FilterSources = []string{SourceCommand, SourceBackground, SourceRead, SourceSearch, SourceSkill, SourceMCP, SourceExplore}

func validExtensionToolName(name string) bool {
	if name == "" || len(name) > maxExtensionToolName || name[0] < 'a' || name[0] > 'z' || strings.Contains(name, "__") {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

type ExtensionResources struct {
	MemoryMiB      int
	TimeoutSeconds int
	MaxInputBytes  int
}

type ExtensionTool struct {
	Name        string
	Description string
	InputSchema []byte
}

type ExtensionCommand struct {
	Name  string
	About string
}

type ExtensionDescription struct {
	Resources ExtensionResources
	Sources   []string
	Kinds     []string
	Tools     []ExtensionTool
	Items     []string
	Commands  []ExtensionCommand
	Sign      string
	Doors     []permission.Door
}

func DrawsOnScreen(kind string) bool {
	return slices.Contains([]string{KindPanel, KindView, KindAnswer, KindCommand, KindCompletion}, kind)
}

func (d ExtensionDescription) Declares(kind string) bool { return slices.Contains(d.Kinds, kind) }

type LoadedExtension struct {
	Description ExtensionDescription
	SHA256      string
	Module      []byte
	ModTime     time.Time
}

type ExtensionFailure int

const (
	ExtensionRefused ExtensionFailure = iota
	ExtensionNotStarted
)

type ExtensionError struct {
	Entry   string
	Failure ExtensionFailure
	Problem string
	Own     []string
}

func (e *ExtensionError) OwnWords() []string { return e.Own }

func (e *ExtensionError) Error() string {
	return "extension " + e.Entry + ": " + e.Problem
}

func RefuseExtension(entry, format string, args ...any) *ExtensionError {
	problem := conversation.OwnErrorf(format, args...)
	return &ExtensionError{Entry: entry, Failure: ExtensionRefused, Problem: problem.Error(), Own: problem.OwnWords()}
}

func ExtensionDidNotStart(entry, format string, args ...any) *ExtensionError {
	return &ExtensionError{Entry: entry, Failure: ExtensionNotStarted, Problem: fmt.Sprintf(format, args...)}
}
