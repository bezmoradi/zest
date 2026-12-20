package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	ExtensionABI           = 1
	ExtensionRevision      = 0
	MinExtensionMemoryMiB  = 16
	MaxExtensionMemoryMiB  = 512
	MinExtensionTimeout    = 1
	MaxExtensionTimeout    = 600
	MinExtensionInputBytes = 65_536
	MaxExtensionInputBytes = 4_194_304
	MaxExtensionTools      = 32
	MaxExtensionToolName   = 24
	MaxExtensionToolText   = 8 << 10
	MaxExtensionToolSchema = 64 << 10
)

const (
	KindOutputFilter = "output_filter"
	KindCommandCheck = "command_check"
	KindEditCheck    = "edit_check"
	KindTool         = "tool"
)

var ExtensionKindNames = []string{KindOutputFilter, KindCommandCheck, KindEditCheck, KindTool}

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

func ValidExtensionToolName(name string) bool {
	if name == "" || len(name) > MaxExtensionToolName || name[0] < 'a' || name[0] > 'z' || strings.Contains(name, "__") {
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

type ExtensionDescription struct {
	BuiltRevision int
	MinRevision   int
	Resources     ExtensionResources
	Sources       []string
	Kinds         []string
	Tools         []ExtensionTool
	Doors         []permission.Door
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
	Reason  string
	Problem string
}

func (e *ExtensionError) Error() string {
	return "extension " + e.Entry + ": " + e.Problem
}

func RefuseExtension(entry, format string, args ...any) *ExtensionError {
	return &ExtensionError{Entry: entry, Failure: ExtensionRefused, Problem: fmt.Sprintf(format, args...)}
}

func ExtensionDidNotStart(entry, reason, format string, args ...any) *ExtensionError {
	return &ExtensionError{Entry: entry, Failure: ExtensionNotStarted, Reason: reason, Problem: fmt.Sprintf(format, args...)}
}
