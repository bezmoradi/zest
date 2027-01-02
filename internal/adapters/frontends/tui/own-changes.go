package tui

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	atRunEnd       = "applies when this run ends"
	applyingNow    = "applying it now"
	appliesItself  = "; a change here applies by itself"
	notApplied     = "what you changed is saved, but this session doesn't use it yet: `/reload` tries again"
	offerTitle     = "Start a new session now?"
	offerKept      = "Later, the next `/new` uses it"
	stillInSession = "still in session "
)

type ownChanges struct {
	apply    bool
	offer    []string
	applying []string
	goOn     func() tea.Cmd
}

func (o *ownChanges) open() bool {
	return o.apply || len(o.offer) > 0
}

func (m *model) applyDue(keys []string) {
	m.own.apply = true
	for _, key := range keys {
		if !slices.Contains(m.own.applying, key) {
			m.own.applying = append(m.own.applying, key)
		}
	}
}

func (m *model) offerDue(names ...string) {
	m.own.offer = names
}

func (m *model) offersProvider(name string, saved ProviderSaved) {
	switch {
	case saved.OnlyNew:
		m.offerDue()
	case saved.WayChanged || name != m.cfg.Provider:
		m.offerDue(m.settingName(providerNameKey))
	default:
		m.offerDue()
	}
}

func (m *model) warnWaits(saved ProviderSaved) {
	if !saved.OnlyNew {
		return
	}
	changed := "config file"
	if len(saved.Waits) > 0 {
		changed = m.settingNames(saved.Waits)
	}
	m.commitWarning("changed outside this session: " + changed + " · `/new` uses it")
}

func (m *model) settingNames(keys []string) string {
	names := make([]string, len(keys))
	for i, key := range keys {
		names[i] = m.settingName(key)
	}
	return strings.Join(names, ", ")
}

func (m *model) isApplying() bool {
	return m.own.apply || m.opening != nil && m.opening.purpose == openApply
}

func (m *model) appliesWord() string {
	if m.works() {
		return atRunEnd
	}
	return applyingNow
}

func (m *model) ownChanges() agentdomain.OwnChanges {
	return agentdomain.OwnChanges{OpenSession: m.own.apply, NewSession: len(m.own.offer) > 0, Running: m.works()}
}

func (m *model) ownChangeStep() agentdomain.OwnChangeStep {
	changes := m.ownChanges()
	if changes.NewSession && !changes.Running {
		_, err := m.sessions.Transcript(m.session.Info.ID)
		changes.HasPrompt = !errors.Is(err, fs.ErrNotExist)
	}
	return changes.Step()
}

func (m *model) goOnWithOwnChanges() tea.Cmd {
	if !m.own.open() || m.quitting || !m.ready || m.works() || m.opening != nil || m.undoing != "" || len(m.saves) > 0 {
		return nil
	}
	switch m.ownChangeStep() {
	case agentdomain.OwnChangeApplies:
		return m.applyOwnChanges()
	case agentdomain.OwnChangeStartsSession:
		if m.approval == nil && m.panel == nil {
			return m.newOwnSession()
		}
	case agentdomain.OwnChangeAsksForSession:
		if m.approval == nil && m.panel == nil {
			return m.offerSession()
		}
	}
	return nil
}

func (m *model) applyOwnChanges() tea.Cmd {
	m.own.apply = false
	kept, sessions := m.keptChoices(), m.sessions
	return m.openSession(openApply, "", func(ctx context.Context) (Session, error) {
		return sessions.Apply(ctx, kept)
	})
}

func (m *model) newOwnSession() tea.Cmd {
	m.own = ownChanges{}
	return m.startNewSession(true)
}

func (m *model) offerSession() tea.Cmd {
	names := strings.Join(m.own.offer, ", ")
	m.own.offer = nil
	m.localPrompt++
	return m.openPrompt(&pendingApproval{kind: promptLeave, id: localPromptBase + m.localPrompt, leave: leaving{
		title:   offerTitle,
		means:   "Only a new session can use what you changed: " + names + ". This one goes on as before if you stay, and is kept among your sessions if you leave.",
		yes:     "start it",
		heldYes: "starts a new session",
		heldNo:  "stays in this session",
		stayed:  stillInSession + m.reveal(m.session.Info.ID) + ". " + offerKept,
		left:    m.newOwnSession,
	}})
}

func (m *model) onApplied(o *openingSession, s Session, err error) tea.Cmd {
	keys := m.own.applying
	m.own.applying = nil
	if err != nil {
		m.applyFailed(o, err)
	} else {
		m.reopened(s)
		m.commitApplied(m.appliedRows(s, keys))
		m.showReopened(s)
	}
	m.redrawAfterApply()
	return tea.Batch(m.goOnAfterApply(o), m.keyAfterOpen(o.then))
}

func (m *model) applyFailed(o *openingSession, err error) {
	if o.stopping || errors.Is(err, context.Canceled) {
		m.commitWarning("stopped applying what you changed")
	} else {
		m.commitFailure(err, "")
	}
	m.commitNote(notApplied, asDetail)
}

func (m *model) appliedRows(s Session, keys []string) [][]cell {
	r := *s.Reloaded
	for _, key := range r.OnReload {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	r.OnReload = keys
	return m.useReloaded(r, keyUse{}, forOwnChange)
}

func (m *model) goOnAfterApply(o *openingSession) tea.Cmd {
	goOn := m.own.goOn
	m.own.goOn = nil
	switch {
	case goOn != nil:
		return goOn()
	case o.stopping:
		m.holdIfDue(agentdomain.WakeAfterOpening)
		return nil
	}
	return m.wakeIfDue()
}

func (m *model) redrawAfterApply() {
	switch p := m.panel; {
	case p == nil:
	case p.kind == settingScreen && p.screen != nil:
		m.drawScreen()
	case p.ext != nil:
		m.showWhichExtensionsWork()
	}
}
