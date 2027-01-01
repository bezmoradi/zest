package domain

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	asksFirst             = "asks: "
	AsksRepeat            = asksFirst + "it repeats an action whose outcome is unknown"
	AsksNotPlain          = asksFirst + "not one plain command, which your allowlist can't cover"
	AsksQuotedWord        = asksFirst + "a quoted word, which your allowlist never matches"
	AsksPathTrap          = asksFirst + "PATH could run a program from the project in place of the allowlisted one"
	AsksNotAllowlisted    = asksFirst + "not on your allowlist"
	AsksOutside           = asksFirst + "outside the project"
	AsksHardLink          = asksFirst + readHardLinkWhere
	AsksProtected         = asksFirst + "a protected path"
	AsksSecret            = asksFirst + "a secret-looking file"
	AsksReadOnly          = asksFirst + readOnlyFile
	AsksOutsideReadOnly   = AsksOutside + "; " + readOnlyFile
	AsksProtectedReadOnly = AsksProtected + "; " + readOnlyFile
	AsksHomeRoot          = asksFirst + "the session root is your home folder or holds it"
	AsksAutopilotOff      = asksFirst + "autopilot is off"
)

var commandReasons = []asks.Reason{HoldDeleteIgnored, HoldDeleteRepository, HoldDeleteCommits, HoldMoveIgnored}

func OwnWords(reason string) (own, named string) {
	for _, held := range commandReasons {
		for _, opening := range []string{autopilotAsks + held.Text(), AsksBecause(held.Text())} {
			if after, found := strings.CutPrefix(reason, opening); found {
				return opening, after
			}
		}
	}
	return "", reason
}

func AsksBecause(why string) string {
	return asksFirst + why
}

func AsksWithoutAutopilot(hold Hold) string {
	return AsksBecause(hold.Why())
}

func AsksAlso(reason, also string) string {
	switch {
	case also == "":
		return reason
	case reason == "":
		return also
	}
	return reason + detailSeparator + also
}

func AsksMCPNotAllowed(tool string) string {
	return asksFirst + "the MCP tool " + tool + " isn't always allowed"
}

type ToolChange int

const (
	ToolUnchanged ToolChange = iota
	ToolChangedSinceFirst
	ToolChangedSinceRun
)

func AsksToolChanged(tool string, change ToolChange) string {
	return asksFirst + ToolChanged(tool, change)
}

func ToolChanged(tool string, change ToolChange) string {
	since := "this session first had it"
	if change == ToolChangedSinceRun {
		since = "it last ran"
	}
	return "the command tool " + tool + " changed since " + since
}

func AsksExtension(c ExtensionCall, outside []string) string {
	var why []string
	if doors := c.AskingDoors(); len(doors) > 0 {
		why = append(why, "the extension "+c.Entry+" can use "+DoorNames(doors))
	}
	if len(outside) > 0 {
		why = append(why, c.Entry+" can read outside the project: "+strings.Join(outside, ", "))
	}
	return asksFirst + strings.Join(why, "; ")
}
