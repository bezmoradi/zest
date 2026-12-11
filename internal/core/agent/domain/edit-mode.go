package domain

import permission "github.com/bezmoradi/zest/internal/core/permission/domain"

const AcceptEditsResumedNotice = "accept edits is on for this session: edits inside the project apply without asking, except protected paths. /accept-edits off turns it off."

const JournalSourceAcceptEditsFlag = "accept-edits-flag"

func EditModeFor(session, flag bool) permission.EditMode {
	switch {
	case session:
		return permission.EditModeAccept
	case flag:
		return permission.EditModeAcceptFlag
	}
	return permission.EditModeAsk
}

func JournalSource(d permission.Decision, mode permission.EditMode) string {
	if d.Source == permission.SourceAcceptEdits && mode == permission.EditModeAcceptFlag {
		return JournalSourceAcceptEditsFlag
	}
	return string(d.Source)
}
