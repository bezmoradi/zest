package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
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

func (m *model) commitWarning(text string) {
	m.commitWrapped(span{glyphNotice + " ", m.th.warning.Bold(true)}, text, m.th.warning)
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
	allow := m.cfg.Allowlist.Current()
	m.offerDue = m.offerDue || slices.ContainsFunc(answered, func(r permission.ApprovalRequest) bool { return allow.MissingDefaultCovers(r.Shell) })
	m.moreAsk = len(later) > 0 || asked.Waiting() > 0
}

func (m *model) offerDefaults() {
	if !m.offerDue || m.moreAsk || m.approval != nil || m.quitting {
		return
	}
	m.offerDue = false
	offer, err := m.cfg.OfferDefaults()
	switch {
	case err != nil:
		m.commitWarning("couldn't offer the allowlist's default entries: " + m.sanitize(err.Error()))
	case offer != "":
		m.commitNotice(offer)
	}
}

func (m *model) onEffect(effect permission.Effect) tea.Cmd {
	reason := ""
	if effect.Err != nil {
		reason = m.sanitize(effect.Err.Error())
	}
	text := effect.Describe(m.revealLine(effect.Path), reason)
	if effect.TakenBackWith() != "" {
		text += "; /permissions removes it"
	}
	switch effect.Kind {
	case permission.EffectAllowlistFailed:
		m.commitWarning(text)
	case permission.EffectAllowlistHad:
		m.commitInfo([]span{{text, m.th.muted}})
	case permission.EffectAllowlistAdded, permission.EffectAllowlistUpdated, permission.EffectSessionGranted:
		m.commitDone([]span{{text, m.th.plain}})
	}
	if effect.Warning != "" {
		m.commitWarning(m.sanitize(effect.Warning))
	}
	return nil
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
		m.commitUsage("usage: /autopilot [on|off]")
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
		m.commitWarning(m.sanitize(err.Error()))
	case err != nil:
		m.commitError("couldn't switch autopilot: " + m.sanitize(err.Error()))
	case on:
		m.commitNotice(permission.AutopilotOnNotice)
	default:
		m.commitDone([]span{{"autopilot is off", m.th.plain}})
	}
}

func (m *model) allowlistDefaultsCommand(args []string) tea.Cmd {
	if len(args) != 0 {
		m.commitUsage("usage: /allowlist-defaults, with no arguments")
		return nil
	}
	if m.cfg.Allowlist == nil {
		m.commitError("there is no user config to add the entries to")
		return nil
	}
	missing := m.cfg.Allowlist.Current().MissingDefaults()
	if len(missing) == 0 {
		m.commitInfo([]span{{"nothing to add: the allowlist already has " + plainEntries(permission.DefaultEntries()), m.th.muted}})
		return nil
	}
	m.localPrompt++
	id := localPromptBase + m.localPrompt
	return m.openPrompt(&pendingApproval{kind: promptDefaults, id: id, defaults: missing, use: m.takeUse()})
}

func plainEntries(entries []permission.Entry) string {
	texts := make([]string, 0, len(entries))
	for _, e := range entries {
		texts = append(texts, e.Typed())
	}
	return conversation.JoinAnd(texts)
}

func (m *model) answerDefaults(add bool) {
	entries, use := m.approval.defaults, m.approval.use
	m.closeApproval()
	if !add {
		m.commitInfo([]span{{"nothing added", m.th.muted}})
		return
	}
	path := m.revealLine(m.cfg.Allowlist.Path())
	allowlist, added := m.cfg.Allowlist, 0
	m.save(func(context.Context) (err error) {
		added, err = allowlist.Add(entries)
		return err
	}, func(err error) {
		if err != nil {
			m.commitWarning("couldn't add to the allowlist: " + m.sanitize(err.Error()))
			return
		}
		m.countUse(use)
		if added == 0 {
			m.commitInfo([]span{{"nothing added: the allowlist in " + path + " already has them", m.th.muted}})
			return
		}
		m.commitDone([]span{{fmt.Sprintf("added %s to the allowlist in %s", agentdomain.CountOf(added, "entry", "entries"), path), m.th.plain}})
		m.noteSaved("")
	})
}

func (m *model) commitEdit(change permission.EditChange) {
	m.commitWrapped(span{glyphEdit + " ", m.th.command.Bold(true)}, m.editPath(change.Path), m.th.command)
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
		m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, what+line, m.th.danger)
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
	m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, text, m.th.success)
}
