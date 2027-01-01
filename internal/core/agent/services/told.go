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

	tools conversation.ToolChanges
	guide conversation.GuideSent

	blocks string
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
	var modeText, webText, toolsText string
	told := rn.told()
	web := rn.webNow()
	knows := told.Tools.On(rn.cfg.ToolsDeclared)
	sent := conversation.ToolsNow(rn.messages, rn.cfg.ToolsDeclared)
	u.tools = conversation.ToolsChanged(sent, rn.tools).And(conversation.ToolsChanged(knows, rn.tools))
	if text := domain.ToolsChanged(knows, u.tools); text != "" {
		toolsText = session.ToolsBlock(text)
	}
	if want := rn.cfg.Web; want != told.WebOn(rn.cfg.WebDeclared) || want != web {
		webText = session.WebBlock(domain.WebSwitched(want))
		u.web, web = conversation.SwitchWeb(want), want
	}
	if mode := rn.mode().InForce(); rn.modeDue(mode, told) {
		modeText = rn.modeText(mode, told, web)
		u.mode = modeToTell(mode)
	}
	u.text = domain.Blocks(toolsText, modeText, webText, rn.dueGuide(told, &u))
	return u
}

func (rn *run) dueGuide(told conversation.Told, u *update) string {
	whole := len(rn.messages) == 0 || rn.resendBlocks
	files, skills := rn.cfg.Instructions.Block, rn.cfg.Skills
	u.guide.Instructions = domain.GuideDue(told.Guide.Instructions, files, whole)
	u.guide.Skills = domain.GuideDue(told.Guide.Skills, skills, whole)
	if whole {
		u.blocks = domain.Blocks(rn.instructionsText(), skills)
		return ""
	}
	var blocks, notices []string
	if u.guide.Instructions != "" {
		blocks = append(blocks, files)
		notices = append(notices, domain.InstructionsChanged(told.Guide.Instructions, files))
	}
	if u.guide.Skills != "" {
		blocks = append(blocks, skills)
		notices = append(notices, domain.SkillsChanged(told.Guide.Skills, skills))
	}
	if len(notices) == 0 {
		return ""
	}
	u.blocks = domain.Blocks(blocks...)
	return session.NoticeBlock(notices)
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

func (rn *run) appendSaved(u update, sent conversation.Message) {
	sent.Date, sent.Mode, sent.Web, sent.Tools, sent.Guide = u.date, u.mode, u.web, u.tools, u.guide
	rn.say(sent)
}

type endedError struct{ end domain.RunEnd }

func (e *endedError) Error() string { return e.end.Message }

func (rn *run) canDropThinking(perr *conversation.ProviderError) bool {
	return perr.Kind == conversation.ErrorThinkingRefused && !rn.dropThinking && rn.ctx.Err() == nil
}

func (rn *run) dropRefusedThinking(err error) (bool, *endedError) {
	perr, ok := errors.AsType[*conversation.ProviderError](err)
	if !ok || !rn.canDropThinking(perr) {
		return false, nil
	}
	rn.dropThinking = true
	rn.trace("resend", "error", err.Error(), "drop_thinking", true)
	if err := rn.record(session.Entry{Type: session.RecordThinkingDropped}); err != nil {
		return false, &endedError{end: journalEnd(err)}
	}
	if err := rn.recordFailedRequest(perr); err != nil {
		return false, &endedError{end: journalEnd(err)}
	}
	if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.ThinkingDroppedNotice}); err != nil {
		return false, &endedError{end: outputError(err)}
	}
	return true, nil
}
