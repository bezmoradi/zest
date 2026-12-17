package domain

import (
	"fmt"
	"slices"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

var readOnlyTools = []string{"read", "search", "explore", "skill", "shell_output", "shell_watch", "toolbox"}

const readOnlyPrompt = "\n\nThis session is in read-only mode: Zest offers only the tools that can't change anything, " +
	"so no command, edit, command tool, MCP tool or hook runs, and a call to any other tool is refused as unknown. " +
	"If the task needs a change, describe the change instead of trying another way; only the user can leave read-only mode."

func ReadOnlyTool(name string) bool {
	return slices.Contains(readOnlyTools, name)
}

func ReadOnlyAction(a permission.Action) bool {
	switch a.Kind {
	case permission.ActionRead, permission.ActionSearch, permission.ActionExplore, permission.ActionSkill, permission.ActionToolbox:
		return true
	case permission.ActionShell:
		return slices.Contains([]string{permission.ShellOutput, permission.ShellWatch, permission.ShellUnwatch}, a.Shell.Operation)
	}
	return false
}

func ReadOnlyRefusal(name string, a permission.Action, tools string) string {
	if a.Kind == permission.ActionMCP {
		return fmt.Sprintf("read-only mode runs no MCP tool, so %s didn't call %s and nothing ran; list, search and open still work", name, a.MCP.Server+"__"+a.MCP.Tool)
	}
	return fmt.Sprintf("unknown tool %q, so nothing ran; the tools are %s", name, tools)
}

func OfferedTools(all []conversation.ToolSpec, readOnly bool) []conversation.ToolSpec {
	if !readOnly {
		return all
	}
	return slices.DeleteFunc(slices.Clone(all), func(s conversation.ToolSpec) bool { return !ReadOnlyTool(s.Name) })
}

func ToolNames(specs []conversation.ToolSpec) string {
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		names = append(names, s.Name)
	}
	return strings.Join(names, ", ")
}

func SystemFor(system string, readOnly bool) string {
	if !readOnly {
		return system
	}
	return system + readOnlyPrompt
}

func ReadOnlySwitched(on bool, tools []conversation.ToolSpec) string {
	text := "The user turned read-only mode off before this prompt. Your tools are now " + ToolNames(tools) + "; calls that need approval ask for it as usual."
	if on {
		text = "The user turned read-only mode on before this prompt. Your tools are now " + ToolNames(tools) + ": nothing can run a command, edit a file or call a command or MCP tool until the user turns it off."
	}
	return "<read-only-mode>\n" + text + "\n</read-only-mode>"
}
