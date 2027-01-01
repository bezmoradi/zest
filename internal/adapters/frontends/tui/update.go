package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

type UpdateOutcome struct {
	Text      string
	Installed string
}

type Updater func(ctx context.Context, notice, progress func(string) error) (UpdateOutcome, error)

type updateDoneMsg struct {
	done    UpdateOutcome
	notices []string
	err     error
}

type updateProgressMsg struct {
	text string
	more <-chan string
}

type runningUpdate struct {
	cancel   context.CancelFunc
	stopping bool
	use      string
}

func (m *model) updateCommand(args []string) tea.Cmd {
	if len(args) != 0 {
		m.commitError("usage: `/update`, with no arguments")
		return nil
	}
	if m.cfg.Update == nil {
		m.commitError("`/update` isn't available in this session")
		return nil
	}
	if m.updating != nil {
		m.commitNote("an update is already running", asDetail)
		return nil
	}
	if m.installed != "" {
		m.commitNote("Zest "+m.sanitize(m.installed)+" is already installed; it runs from the next start", asDetail)
		return nil
	}
	ctx, cancel := context.WithCancel(m.parent)
	m.updating = &runningUpdate{cancel: cancel, use: m.takeUse()}
	m.commitNote("looking for a newer Zest release", asDetail)
	update := m.cfg.Update
	steps := make(chan string, 1)
	run := func() tea.Msg {
		defer close(steps)
		var notices []string
		done, err := update(ctx, func(notice string) error {
			notices = append(notices, notice)
			return nil
		}, func(step string) error {
			steps <- step
			return nil
		})
		return updateDoneMsg{done: done, notices: notices, err: err}
	}
	return tea.Batch(run, nextUpdateStep(steps))
}

func nextUpdateStep(steps <-chan string) tea.Cmd {
	return func() tea.Msg {
		text, ok := <-steps
		if !ok {
			return nil
		}
		return updateProgressMsg{text: text, more: steps}
	}
}

func (m *model) onUpdateProgress(msg updateProgressMsg) tea.Cmd {
	if m.updating != nil && !m.updating.stopping {
		m.commitNote(m.sanitize(msg.text)+separator+"Ctrl+C stops it", asDetail)
	}
	return nextUpdateStep(msg.more)
}

func (m *model) stopsUpdate(k tea.KeyPressMsg) bool {
	free := m.run == nil && m.opening == nil && m.undoing == "" && m.approval == nil && m.panel == nil && m.input.Value() == ""
	if strokeOf(k) != "ctrl+c" || m.updating == nil || m.updating.stopping || !free {
		return false
	}
	m.updating.stopping = true
	m.updating.cancel()
	return true
}

func (m *model) onUpdateDone(msg updateDoneMsg) {
	stopped, use := m.updating.stopping, m.updating.use
	m.updating.cancel()
	m.updating = nil
	for _, notice := range msg.notices {
		m.commitWarning(m.sanitize(notice))
	}
	if msg.err != nil {
		if stopped {
			m.commitNote("update stopped; Zest wasn't changed", asDetail)
			return
		}
		m.commitFailure(msg.err, "")
		return
	}
	m.countUse(use)
	line := []cell{{m.sanitize(msg.done.Text), asValue}}
	if msg.done.Installed != "" {
		m.installed = msg.done.Installed
		m.commitDone(line)
		return
	}
	m.commitInfo(line)
}
