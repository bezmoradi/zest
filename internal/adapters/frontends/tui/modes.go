package tui

import (
	"context"
	"errors"
	"fmt"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type modeWrite int

const (
	modeSessionOnly modeWrite = iota
	modeSave
	modeAsSaved
)

var modeNames = map[settingKind]string{
	settingAutopilot: "autopilot",
	settingReadOnly:  readOnlyText,
}

func isMode(kind settingKind) bool {
	_, ok := modeNames[kind]
	return ok
}

func modeWriteOf(save bool) modeWrite {
	if save {
		return modeSave
	}
	return modeSessionOnly
}

func (m *model) modeOn(kind settingKind) bool {
	if kind == settingAutopilot {
		return m.autopilotOn
	}
	return m.readOnly
}

func (m *model) savedMode(kind settingKind) (bool, error) {
	if m.cfg.Settings == nil {
		return false, errors.New(modeNames[kind] + " can't be saved in this session")
	}
	if kind == settingAutopilot {
		return m.cfg.Settings.SavedAutopilot()
	}
	return m.cfg.Settings.SavedReadOnly()
}

func (m *model) modeSaver(kind settingKind, on bool) func(ctx context.Context) error {
	settings := m.cfg.Settings
	return func(ctx context.Context) error {
		if kind == settingAutopilot {
			return settings.SaveAutopilot(ctx, on)
		}
		return settings.SaveReadOnly(ctx, on)
	}
}

func (m *model) startMode(kind settingKind, on bool) {
	if kind == settingAutopilot {
		m.cfg.Settings.StartAutopilot(on)
		return
	}
	m.cfg.Settings.StartReadOnly(on)
}

func tightens(kind settingKind, on bool) bool {
	return on == (kind == settingReadOnly)
}

func (m *model) modeRow(kind settingKind) string {
	on := m.modeOn(kind)
	saved, err := m.savedMode(kind)
	switch {
	case err != nil:
		return onOff(on) + ", the saved value " + cantBeRead
	case saved != on:
		return onOff(on) + thisSession
	}
	return onOff(on)
}

func (m *model) chooseMode(kind settingKind, value string) error {
	on := value == "on"
	saved, err := m.savedMode(kind)
	if err != nil && !tightens(kind, on) {
		return err
	}
	if err == nil && on == saved {
		return m.applyMode(kind, value, modeAsSaved)
	}
	switch m.scopeFor(true) {
	case scopeAsk:
		m.askScope(kind, value)
		return nil
	case scopeSession:
		return m.applyMode(kind, value, modeSessionOnly)
	}
	return m.applyMode(kind, value, modeSave)
}

func (m *model) switchMode(kind settingKind, on bool) error {
	if kind == settingAutopilot {
		switcher := m.session.Autopilot
		if switcher == nil {
			return errors.New("autopilot can't be switched in this session")
		}
		err := switcher.SetAutopilot(m.parent, on)
		m.autopilotOn = switcher.Autopilot()
		switch {
		case errors.Is(err, permission.ErrAutopilotAtHome):
			return err
		case err != nil:
			return fmt.Errorf("couldn't switch autopilot: %w", err)
		}
		return nil
	}
	if m.session.ReadOnly == nil {
		return errors.New(readOnlyFixed)
	}
	if err := m.session.ReadOnly.SetReadOnly(m.parent, on); err != nil {
		return fmt.Errorf("couldn't switch read-only mode: %w", err)
	}
	m.readOnly = m.session.ReadOnly.ReadOnly()
	return nil
}

func (m *model) applyMode(kind settingKind, value string, write modeWrite) error {
	on := value == "on"
	when := ""
	if on == m.modeOn(kind) {
		when = alreadyInUse
	}
	if err := m.switchMode(kind, on); err != nil {
		return err
	}
	if m.startWith == nil {
		m.startWith = map[settingKind]bool{}
	}
	m.startWith[kind] = on
	if tightens(kind, on) || write == modeAsSaved {
		m.startMode(kind, on)
	}
	switch write {
	case modeSessionOnly:
		m.modeChosen(kind, on, when, sessionLine(when))
	case modeAsSaved:
		tail := savedLine(alreadyInUse)
		if when != alreadyInUse {
			tail = ", as " + savedForNew
		}
		m.modeChosen(kind, on, when, tail)
	case modeSave:
		use := m.takeUse()
		m.save(m.modeSaver(kind, on), func(err error) {
			if err != nil {
				m.commitWarning(modeNames[kind] + ": " + value + when + ", but it couldn't be saved: " + m.errorText(err))
				if kind == settingAutopilot && when != alreadyInUse {
					m.sayWithoutUndo()
				}
				return
			}
			m.countUse(use)
			if m.startWith[kind] == on {
				m.startMode(kind, on)
			}
			m.modeChosen(kind, on, when, savedLine(when))
			m.noteSaved("")
		})
	}
	return nil
}

func (m *model) modeChosen(kind settingKind, on bool, when, tail string) {
	shown := modeNames[kind] + ": " + onOff(on)
	switch {
	case when == alreadyInUse:
	case kind == settingAutopilot && on:
		m.commitWarning(shown + tail)
		m.sayWithoutUndo()
		return
	case kind == settingReadOnly && on:
		tail += m.hooksOffTail() + m.runningShellsNote()
	}
	m.commitChoice(when, cell{shown, asValue}, cell{tail, asDetail})
}
