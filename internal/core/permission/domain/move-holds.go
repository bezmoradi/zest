package domain

import "github.com/bezmoradi/zest/internal/core/permission/domain/asks"

var moveHolds = map[asks.Reason]asks.Reason{
	HoldDeleteOutside:  asks.DeleteOutside.Reason("it moves away a path outside the project"),
	HoldDeleteGit:      asks.NoUndo.Reason("it moves the project's .git folder"),
	HoldDeleteAfterCd:  asks.DeleteOutside.Reason("it moves a relative path after changing folder"),
	HoldDeleteUp:       asks.DeleteOutside.Reason("it moves a path with .."),
	HoldDeleteUnread:   asks.DeleteOutside.Reason("it moves a path Zest can't read"),
	HoldDeleteInput:    asks.DeleteOutside.Reason("it moves paths it reads from its input"),
	HoldDeleteMadeLink: asks.DeleteOutside.Reason("it moves through a link the same command may make"),
	HoldDeleteOwn:      asks.ZestRules.Reason("it moves away Zest's own config or state folder, or something in it"),
	HoldMayDeleteOwn:   asks.ZestRules.Reason("it may move away Zest's own config or state folder, or something in it"),
	HoldDeleteLinks:    asks.DeleteOutside.Reason("it moves through links, which can lead outside the project"),
}

func asMove(hold Hold) Hold {
	if moved, known := moveHolds[hold.reason]; known {
		hold.reason = moved
	}
	return hold
}
