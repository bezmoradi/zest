package tui

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	localPromptBase = uint64(1) << 62
	autopilotIsOff  = "autopilot is off"
)

type effectMsg struct {
	effect permission.Effect
}

func (m *model) answerAlways() {
	a := m.approval
	m.reply(permission.Answer{Choice: permission.ChoiceAlwaysAllow, Entry: a.always.choices[a.always.index]})
}

func (m *model) noteAnswered(asked permission.ApprovalRequest, choice permission.Choice) {
	answered, later := []permission.ApprovalRequest{asked}, asked.Batch
	if choice == permission.ChoiceAllowBatch || choice == permission.ChoiceDenyBatch {
		answered, later = append(answered, later...), nil
	}
	m.noteBuilderAnswer(asked, choice)
	harmless := slices.ContainsFunc(answered, func(r permission.ApprovalRequest) bool { return r.Shell.OftenAsked() })
	m.hintDue = m.hintDue || harmless && choice != permission.ChoiceAlwaysAllow
	m.moreAsk = len(later) > 0
}

func (m *model) hintPermissions() {
	if m.inWork || !m.hintDue || m.moreAsk || m.approval != nil || m.quitting {
		return
	}
	m.hintDue = false
	hint, err := m.cfg.AllowlistHint()
	switch {
	case err != nil:
		m.commitWarning("couldn't show the hint about `/permissions`: " + m.errorText(err))
	case hint != "":
		m.commitWarning(hint)
	}
}

func (m *model) onEffect(effect permission.Effect) tea.Cmd {
	reason := ""
	if effect.Err != nil {
		reason = m.errorText(effect.Err)
	}
	text := m.revealLine(effect.Describe(effect.Path, reason))
	switch {
	case effect.Kind == permission.EffectAskingStopped:
		text += "; `/permissions` turns it on again"
	case effect.TakenBackWith() != "":
		text += "; `/permissions` removes it"
	}
	switch effect.Kind {
	case permission.EffectAllowlistFailed, permission.EffectAskingGoesOn:
		m.commitWarning(text)
	case permission.EffectAllowlistHad:
		m.commitNote(text, asDetail)
	case permission.EffectAllowlistAdded, permission.EffectAllowlistUpdated, permission.EffectSessionGranted, permission.EffectAskingStopped:
		m.commitDone([]cell{{text, asValue}})
	}
	if effect.Warning != "" {
		m.commitWarning(m.sanitize(effect.Warning))
	}
	return nil
}

func (m *model) sayAutopilot() {
	switch {
	case m.autopilotOn:
		m.commitWarning(permission.AutopilotOnNotice + " (" + m.keyOf(screen.SwitchAutopilot) + " to turn off)")
		m.sayWithoutUndo()
	case !m.session.HomeRefusesAuto:
		m.commitNote(autopilotIsOff+" ("+m.keyOf(screen.SwitchAutopilot)+" to turn on)", asValue)
	}
}

func (m *model) sayWithoutUndo() {
	if warning := m.session.Undoer.AutopilotWithoutUndo(); warning != "" {
		m.commitWarning(warning)
	}
}

func (m *model) toggleAutopilot() {
	state := "on"
	if m.autopilotOn {
		state = "off"
	}
	m.autopilotCommand([]string{state})
}

func (m *model) autopilotCommand(args []string) {
	switcher := m.session.Autopilot
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		m.commitError("usage: `/autopilot [on|off]`")
		return
	}
	on := args[0] == "on"
	if switcher == nil {
		m.commitError("autopilot can't be switched in this session")
		return
	}
	err := switcher.SetAutopilot(m.parent, on)
	m.autopilotOn = switcher.Autopilot()
	switch {
	case errors.Is(err, permission.ErrAutopilotAtHome):
		m.using = ""
		m.commitWarning(m.errorText(err))
	case err != nil:
		m.commitError("couldn't switch autopilot: " + m.errorText(err))
	case on:
		m.commitWarning(permission.AutopilotOnNotice)
		m.sayWithoutUndo()
	default:
		m.commitDone([]cell{{autopilotIsOff, asValue}})
	}
}

func (m *model) commitEdit(change permission.EditChange) {
	m.commitCall(editCall, m.editPath(change.Path), asCommand)
}

func (m *model) editPath(path string) string {
	shown := m.revealLine(path)
	if root := m.session.Info.Root; root != "" {
		if rest, ok := strings.CutPrefix(path, filepath.Clean(root)+string(filepath.Separator)); ok {
			return m.revealLine(rest)
		}
	}
	return shortPath(shown, m.home)
}

func (m *model) commitEditResult(o agentdomain.Outcome, change permission.EditChange) {
	if o.Status == agentdomain.StatusFailed || o.Status == agentdomain.StatusRejected {
		what := "failed: "
		if o.Status == agentdomain.StatusRejected {
			what = "rejected: "
		}
		line, _, _ := strings.Cut(m.sanitize(o.Reason()), "\n")
		if path := m.sanitize(change.Path); path != "" {
			line = strings.Replace(line, path, "the file", 1)
		}
		m.commitOutcome(what+line, asError)
		return
	}
	if o.Status != agentdomain.StatusCompleted || o.IsError {
		m.commitResult(o)
		return
	}
	if m.cfg.Verbosity == VerbosityMinimal {
		return
	}
	verb := "edited "
	if change.Create {
		verb = "created "
	}
	text := verb + m.editPath(change.Path)
	m.commitOutcome(text, asDone|fixedColors)
}
