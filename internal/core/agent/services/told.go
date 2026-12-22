package services

import (
	"cmp"
	"errors"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type update struct {
	text string
	date string
	mode conversation.Mode
	web  conversation.WebSwitch
}

func modeToTell(m domain.ToolMode) conversation.Mode {
	switch {
	case m.ReadOnly:
		return conversation.ModeReadOnly
	case m.Builder:
		return conversation.ModeBuilder
	}
	return conversation.ModeNormal
}

func (rn *run) told() conversation.Told {
	return rn.toldBefore.After(rn.messages)
}

func (rn *run) webNow() bool {
	return conversation.WebNow(rn.messages, rn.cfg.WebDeclared)
}

func (rn *run) dueUpdate(now time.Time) update {
	u := update{date: rn.dueDate(now)}
	var modeText, webText string
	told := rn.told()
	web := rn.webNow()
	if want := rn.cfg.Web; (want != told.WebOn(rn.cfg.WebDeclared) || want != web) && conversation.WebCanChange(rn.messages, rn.cfg.WebDeclared, want) {
		webText = session.WebBlock(domain.WebSwitched(want))
		u.web, web = conversation.SwitchWeb(want), want
	}
	if mode := rn.mode().InForce(); rn.modeDue(mode, told) {
		modeText = rn.modeText(mode, told, web)
		u.mode = modeToTell(mode)
	}
	u.text = domain.Blocks(modeText, webText)
	return u
}

func (rn *run) dueDate(now time.Time) string {
	startedOn := domain.StartedOn(rn.cfg.System)
	if startedOn == "" {
		return ""
	}
	today, told := now.Format(time.DateOnly), rn.told().Date
	onlySummarized := rn.compacted && told != "" && !conversation.DateTold(rn.messages)
	if today == cmp.Or(told, startedOn) && !onlySummarized {
		return ""
	}
	return today
}

func (rn *run) modeDue(mode domain.ToolMode, told conversation.Told) bool {
	onlySummarized := rn.compacted && !conversation.ModeTold(rn.messages)
	if mode.ReadOnly {
		return !told.ReadOnly || onlySummarized
	}
	return told.ReadOnly || told.Builder != mode.Builder || (mode.Builder && onlySummarized)
}

func (rn *run) modeText(mode domain.ToolMode, told conversation.Told, web bool) string {
	usable := rn.usableTools(rn.tools, mode, web)
	first := len(rn.messages) == 0
	if mode.ReadOnly {
		if first || told.ReadOnly {
			return session.ReadOnlyBlock(domain.ReadOnlyFromStart(usable))
		}
		return session.ReadOnlyBlock(domain.ReadOnlySwitched(true, usable))
	}
	var readOnlyLeft, builder string
	if told.ReadOnly {
		readOnlyLeft = session.ReadOnlyBlock(domain.ReadOnlySwitched(false, usable))
	}
	switch {
	case mode.Builder && (first || told.ReadOnly || told.Builder):
		builder = session.BuilderBlock(domain.BuilderFromStart(usable))
	case mode.Builder:
		builder = session.BuilderBlock(domain.BuilderSwitched(true, usable))
	case told.Builder:
		builder = session.BuilderBlock(domain.BuilderSwitched(false, usable))
	}
	return domain.Blocks(readOnlyLeft, builder)
}

func (rn *run) appendSaved(u update, text string, images []conversation.Image) {
	sent := conversation.UserMessage(text, images)
	sent.Date, sent.Mode, sent.Web = u.date, u.mode, u.web
	rn.messages = append(rn.messages, sent)
}

type endedError struct{ end domain.RunEnd }

func (e *endedError) Error() string { return e.end.Message }

func (rn *run) dropRefusedThinking(err error) (bool, *endedError) {
	perr, ok := errors.AsType[*conversation.ProviderError](err)
	if !ok || perr.Kind != conversation.ErrorThinkingRefused || rn.dropThinking || rn.ctx.Err() != nil {
		return false, nil
	}
	rn.dropThinking = true
	rn.trace("resend", "error", err.Error(), "drop_thinking", true)
	if err := rn.record(session.Entry{Type: session.RecordThinkingDropped}); err != nil {
		return false, &endedError{end: journalEnd(err)}
	}
	if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.ThinkingDroppedNotice}); err != nil {
		return false, &endedError{end: outputError(err)}
	}
	return true, nil
}
