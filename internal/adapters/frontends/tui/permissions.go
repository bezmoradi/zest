package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const localPromptBase = uint64(1) << 62

type effectMsg struct {
	effect permission.Effect
}

func (m *model) commitWrapped(lead span, text string, style lipgloss.Style) {
	m.commit(func() string {
		indent := strings.Repeat(" ", len([]rune(lead.text)))
		lines := wrapLines(text, m.width-len([]rune(lead.text)))
		return strings.Join(gutter(lead, indent, lines, style), "\n")
	})
}

func (m *model) commitPlain(text string) {
	m.commitWrapped(span{"  ", m.th.plain}, text, m.th.plain)
}

func (m *model) commitWarning(text string) {
	m.commitWrapped(span{glyphNotice + " ", m.th.warning.Bold(true)}, text, m.th.warning)
}

func (m *model) answerAlways() {
	a := m.approval
	m.reply(permission.Answer{Choice: permission.ChoiceAlwaysAllow, Entry: a.always.choices[a.always.index]})
}

func (m *model) onEffect(effect permission.Effect) tea.Cmd {
	reason := ""
	if effect.Err != nil {
		reason = m.sanitize(effect.Err.Error())
	}
	text := effect.Describe(m.reveal(effect.Path), reason)
	switch effect.Kind {
	case permission.EffectAllowlistFailed:
		m.commitWarning(text)
	case permission.EffectAcceptEditsOn:
		m.editsOn = true
		m.commitPlain(text)
	case permission.EffectAcceptEditsFailed:
		m.editsOn = m.session.EditMode != nil && m.session.EditMode.AcceptingEdits()
		m.commitError(text)
	default:
		m.commitPlain(text)
	}
	return nil
}

func (m *model) toggleAcceptEdits() {
	state := "on"
	if m.editsOn {
		state = "off"
	}
	m.acceptEditsCommand([]string{state})
}

func (m *model) acceptEditsCommand(args []string) {
	switcher := m.session.EditMode
	if len(args) == 0 {
		m.openPicker(settingEdits)
		return
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		m.commitInfo([]span{{"usage: /accept-edits [on|off]", m.th.danger}})
		return
	}
	on := args[0] == "on"
	if switcher == nil {
		m.commitError("accept edits can't be switched in this session")
		return
	}
	err := switcher.SetEditMode(m.parent, on)
	m.editsOn = switcher.AcceptingEdits()
	switch {
	case errors.Is(err, permission.ErrAcceptEditsAtHome):
		m.commitWarning(m.sanitize(err.Error()))
	case err != nil:
		m.commitError("couldn't switch accept edits: " + m.sanitize(err.Error()))
	case on:
		m.commitPlain(permission.AcceptEditsOnNotice)
	default:
		m.commitPlain("accept edits: off")
	}
}

func (m *model) allowlistDefaultsCommand(args []string) tea.Cmd {
	if len(args) != 0 {
		m.commitInfo([]span{{"usage: /allowlist-defaults, with no arguments", m.th.danger}})
		return nil
	}
	if m.cfg.Allowlist == nil {
		m.commitError("there is no user config to add the entries to")
		return nil
	}
	m.localPrompt++
	id := localPromptBase + m.localPrompt
	m.approval = &pendingApproval{kind: promptDefaults, id: id, shown: time.Now()}
	m.markApprovalSeen()
	m.input.Blur()
	return tea.Tick(approvalGuard, func(time.Time) tea.Msg { return guardMsg{id: id} })
}

func (m *model) answerDefaults(add bool) {
	m.closeApproval()
	if !add {
		m.commitPlain("nothing added")
		return
	}
	path := m.reveal(m.cfg.Allowlist.Path())
	added, err := m.cfg.Allowlist.Add(permission.DefaultEntries())
	switch {
	case err != nil:
		m.commitWarning("couldn't add to the allowlist: " + m.sanitize(err.Error()))
	case added == 0:
		m.commitPlain("nothing added: the allowlist in " + path + " already has them")
	default:
		m.commitPlain(fmt.Sprintf("added %s to the allowlist in %s", plural(added, "entry", "entries"), path))
	}
}

func (m *model) commitEdit(change permission.EditChange) {
	path := m.reveal(change.Path)
	m.commitWrapped(span{glyphEdit + " ", m.th.command.Bold(true)}, path, m.th.command)
}

func (m *model) commitEditResult(o agentdomain.Outcome, change permission.EditChange) {
	if o.Status == agentdomain.StatusFailed || o.Status == agentdomain.StatusRejected {
		line, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
		if path := m.sanitize(change.Path); path != "" {
			line = strings.Replace(line, path, "the file", 1)
		}
		m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, "failed: "+line, m.th.danger)
		return
	}
	if o.Status != agentdomain.StatusCompleted || o.IsError {
		m.commitResult(o)
		return
	}
	verb := "edited "
	if change.Create {
		verb = "created "
	}
	text := verb + m.reveal(change.Path)
	m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, text, m.th.success)
}
