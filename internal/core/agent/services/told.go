package services

import (
	"errors"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type update struct {
	text string
	mode string
	web  conversation.WebSwitch
}

func modeName(m domain.ToolMode) string {
	switch {
	case m.ReadOnly:
		return session.ModeReadOnly
	case m.Builder:
		return session.ModeBuilder
	}
	return session.ModeNormal
}

func modeNamed(name string) domain.ToolMode {
	return domain.ToolMode{ReadOnly: name == session.ModeReadOnly, Builder: name == session.ModeBuilder}
}

func (rn *run) dueUpdate() update {
	var u update
	var modeText, webText string
	web := rn.webNow()
	if want := rn.cfg.Web; (want != rn.webTold || want != web) && conversation.WebCanChange(rn.messages, rn.cfg.WebDeclared, want) {
		webText = session.WebBlock(domain.WebSwitched(want))
		u.web, web = conversation.SwitchWeb(want), want
	}
	if mode := rn.mode().InForce(); mode != rn.told || rn.restateMode {
		modeText = rn.modeText(mode, web)
		u.mode = modeName(mode)
	}
	u.text = domain.Blocks(modeText, webText)
	return u
}

func (rn *run) webNow() bool {
	return conversation.WebNow(rn.messages, rn.cfg.WebDeclared)
}

func (rn *run) modeText(mode domain.ToolMode, web bool) string {
	usable := rn.usableTools(rn.tools, mode, web)
	if len(rn.messages) == 0 || mode == rn.told {
		if mode.ReadOnly {
			return session.ReadOnlyBlock(domain.ReadOnlyFromStart(usable))
		}
		return session.BuilderBlock(domain.BuilderFromStart(usable))
	}
	var left, entered string
	switch {
	case mode.ReadOnly:
		return session.ReadOnlyBlock(domain.ReadOnlySwitched(true, usable))
	case rn.told.ReadOnly:
		left = session.ReadOnlyBlock(domain.ReadOnlySwitched(false, usable))
	case rn.told.Builder:
		left = session.BuilderBlock(domain.BuilderSwitched(false, usable))
	}
	if mode.Builder {
		entered = session.BuilderBlock(domain.BuilderSwitched(true, usable))
		if rn.told.ReadOnly {
			entered = session.BuilderBlock(domain.BuilderFromStart(usable))
		}
	}
	return domain.Blocks(left, entered)
}

func (rn *run) appendSaved(u update, text string, images []conversation.Image) {
	sent := conversation.UserMessage(text, images)
	sent.Web = u.web
	rn.messages = append(rn.messages, sent)
	if u.mode != "" {
		rn.told, rn.restateMode = modeNamed(u.mode), false
	}
	rn.webTold = rn.webNow()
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
