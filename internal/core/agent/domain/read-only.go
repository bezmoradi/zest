package domain

import (
	"fmt"
	"slices"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	readOnlyRules = "nothing can run a command, edit a file, or call a command tool or MCP tool, and no hook runs; Zest refuses a call to any other tool, also one your tool list shows. " +
		"If the task needs a change, describe the change instead of trying another way; only the user can leave read-only mode."
	approvalRules = "calls that need approval ask for it as usual."
)

func ReadOnlyAction(a permission.Action) bool {
	switch a.Kind {
	case permission.ActionRead, permission.ActionSearch, permission.ActionExplore, permission.ActionSkill, permission.ActionToolbox, permission.ActionQuestion:
		return true
	case permission.ActionExtension:
		return !a.Extension.Changes()
	case permission.ActionShell:
		return slices.Contains([]string{permission.ShellOutput, permission.ShellWatch, permission.ShellUnwatch}, a.Shell.Operation)
	}
	return false
}

func ReadOnlyRefusal(name string, a permission.Action, tools string) string {
	if a.Kind == permission.ActionMCP {
		return fmt.Sprintf("read-only mode runs no MCP tool, so %s didn't call %s and nothing ran; list, search and open still work", name, a.MCP.Server+"__"+a.MCP.Tool)
	}
	return ModeRefusal(name, ToolMode{ReadOnly: true}, tools)
}

func ModeRefusal(name string, mode ToolMode, tools string) string {
	why := "it works only in builder mode, which is off"
	switch {
	case mode.ReadOnly:
		why = "read-only mode is on and doesn't allow it"
	case mode.Builder:
		why = "builder mode is on and doesn't allow it here"
	}
	then := ""
	if mode == (ToolMode{}) {
		then = "do the work yourself: "
	}
	return fmt.Sprintf("%s can't be used now: %s, so nothing ran; %sthe tools are %s", name, why, then, tools)
}

func UnknownToolRefusal(name, tools string) string {
	return fmt.Sprintf("unknown tool %q, so nothing ran; the tools are %s", name, tools)
}

func ToolNames(specs []conversation.ToolSpec, web []string) string {
	names := make([]string, 0, len(specs)+len(web))
	for _, s := range specs {
		names = append(names, s.Name)
	}
	return strings.Join(append(names, web...), ", ")
}

func ReadOnlyFromStart(tools string) string {
	return "This session is in read-only mode. Your tools are " + tools + ": " + readOnlyRules
}

func ReadOnlySwitched(on bool, tools string) string {
	if on {
		return "The user turned read-only mode on before this prompt. Your tools are now " + tools + ": " + readOnlyRules
	}
	return "The user turned read-only mode off before this prompt. Your tools are now " + tools + "; " + approvalRules
}
