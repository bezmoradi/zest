package domain

import "strings"

var moveHolds = map[string]string{
	HoldDeleteOutside: autopilotAsks + "it moves away a path outside the project",
	HoldDeleteGit:     autopilotAsks + "it moves the project's .git folder",
	HoldDeleteAfterCd: autopilotAsks + "it moves a relative path after changing folder",
	HoldDeleteUp:      autopilotAsks + "it moves a path with ..",
	HoldDeleteUnread:  autopilotAsks + "it moves a path Zest can't read",
	HoldDeleteInput:   autopilotAsks + "it moves paths it reads from its input",
	HoldDeleteLinks:   autopilotAsks + "it moves through links, which can lead outside the project",
}

func asMove(hold string) string {
	reason, matched, found := strings.Cut(strings.TrimPrefix(hold, autopilotAsks), ": ")
	moved, known := moveHolds[autopilotAsks+reason]
	if !found || !known {
		return hold
	}
	return moved + ": " + matched
}
