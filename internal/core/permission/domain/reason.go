package domain

import (
	"slices"
	"strings"
)

const (
	asks                  = "asks: "
	AsksRepeat            = asks + "it repeats an action whose outcome is unknown"
	AsksNotPlain          = asks + "not one plain command, which your allowlist can't cover"
	AsksQuotedWord        = asks + "a quoted word, which your allowlist never matches"
	AsksPathTrap          = asks + "PATH could run a program from the project in place of the allowlisted one"
	AsksNotAllowlisted    = asks + "not on your allowlist"
	AsksOutside           = asks + "outside the project"
	AsksHardLink          = asks + readHardLinkWhere
	AsksProtected         = asks + "a protected path"
	AsksSecret            = asks + "a secret-looking file"
	AsksReadOnly          = asks + readOnlyFile
	AsksOutsideReadOnly   = AsksOutside + "; " + readOnlyFile
	AsksProtectedReadOnly = AsksProtected + "; " + readOnlyFile
	AsksHomeRoot          = asks + "the session root is your home folder or holds it"
	AsksAutopilotOff      = asks + "autopilot is off"
	AsksReviewer          = autopilotAsks + "a /review reviewer's calls always ask"
)

func AsksBecause(why string) string {
	return asks + why
}

func AsksWithoutAutopilot(hold string) string {
	return AsksBecause(strings.TrimPrefix(hold, autopilotAsks))
}

func LosesWork(hold string) bool {
	return slices.ContainsFunc([]string{HoldGitReset, HoldGitClean, HoldGitDiscard, HoldGitStash, HoldGitBranch, HoldDeleteIgnored}, func(loss string) bool {
		return strings.HasPrefix(hold, loss)
	})
}

func AsksMCPNotAllowed(tool string) string {
	return asks + "the MCP tool " + tool + " isn't always allowed"
}

func AsksToolChanged(tool string) string {
	return asks + ToolChanged(tool)
}

func ToolChanged(tool string) string {
	return "the command tool " + tool + " changed since this session started"
}

func AsksExtension(c ExtensionCall, outside []string) string {
	var why []string
	if doors := c.AskingDoors(); len(doors) > 0 {
		why = append(why, "the extension "+c.Entry+" can use "+DoorNames(doors))
	}
	if len(outside) > 0 {
		why = append(why, c.Entry+" can read outside the project: "+strings.Join(outside, ", "))
	}
	return asks + strings.Join(why, "; ")
}
