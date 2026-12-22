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
	var texts []string
	if mode := rn.mode().InForce(); mode != rn.told || rn.restateMode {
		texts = append(texts, rn.modeText(mode))
		u.mode = modeName(mode)
	}
	web := rn.cfg.Web
	if (web != rn.webTold || web != rn.webNow()) && conversation.WebCanChange(rn.messages, rn.cfg.WebDeclared, web) {
		texts = append(texts, session.WebBlock(domain.WebSwitched(web)))
		u.web = conversation.SwitchWeb(web)
	}
	u.text = domain.Blocks(texts...)
	return u
}

func (rn *run) webNow() bool {
	return conversation.WebNow(rn.messages, rn.cfg.WebDeclared)
}

func (rn *run) modeText(mode domain.ToolMode) string {
	allowed := rn.allowedTools(rn.tools, mode)
	if len(rn.messages) == 0 || mode == rn.told {
		if mode.ReadOnly {
			return session.ReadOnlyBlock(domain.ReadOnlyFromStart(allowed))
		}
		return session.BuilderBlock(domain.BuilderFromStart(allowed))
	}
	var left, entered string
	switch {
	case mode.ReadOnly:
		return session.ReadOnlyBlock(domain.ReadOnlySwitched(true, allowed))
	case rn.told.ReadOnly:
		left = session.ReadOnlyBlock(domain.ReadOnlySwitched(false, allowed))
	case rn.told.Builder:
		left = session.BuilderBlock(domain.BuilderSwitched(false, allowed))
	}
	if mode.Builder {
		entered = session.BuilderBlock(domain.BuilderSwitched(true, allowed))
		if rn.told.ReadOnly {
			entered = session.BuilderBlock(domain.BuilderFromStart(allowed))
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

func (rn *run) dropRefusedThinking(err error) (bool, error) {
	perr, ok := errors.AsType[*conversation.ProviderError](err)
	if !ok || perr.Kind != conversation.ErrorThinkingRefused || rn.dropThinking || rn.ctx.Err() != nil {
		return false, nil
	}
	rn.dropThinking = true
	rn.trace("resend", "error", err.Error(), "drop_thinking", true)
	if err := rn.record(session.Entry{Type: session.RecordThinkingDropped}); err != nil {
		return false, err
	}
	return true, rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.ThinkingDroppedNotice})
}
