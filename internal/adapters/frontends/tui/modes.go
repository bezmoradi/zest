package tui

import (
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

func (m *model) saveMode(kind settingKind, on bool) error {
	if kind == settingAutopilot {
		return m.cfg.Settings.SaveAutopilot(on)
	}
	return m.cfg.Settings.SaveReadOnly(on)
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
		return onOff(on) + ", the saved value can't be read: " + m.sanitize(err.Error())
	case saved != on:
		return onOff(on) + thisSession
	}
	return onOff(on)
}

func (m *model) chooseMode(kind settingKind, value string) error {
	saved, err := m.savedMode(kind)
	if err != nil {
		return err
	}
	if (value == "on") == saved {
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
	if tightens(kind, on) || write == modeAsSaved {
		m.startMode(kind, on)
	}
	shown := modeNames[kind] + ": " + value
	tail := sessionLine(when)
	switch write {
	case modeAsSaved:
		tail = savedLine(alreadyInUse)
		if when != alreadyInUse {
			tail = ", as " + savedForNew
		}
	case modeSave:
		if err := m.saveMode(kind, on); err != nil {
			m.commitWarning(shown + when + ", but it couldn't be saved: " + m.sanitize(err.Error()))
			return nil
		}
		tail = savedLine(when)
	}
	switch {
	case when == alreadyInUse:
	case kind == settingAutopilot && on:
		m.commitWarning(shown + tail + ". " + permission.AutopilotOnEffect)
		return nil
	case kind == settingReadOnly && on:
		tail += m.runningShellsNote()
	}
	m.commitChoice(when, span{shown, m.th.plain}, span{tail, m.th.muted})
	return nil
}
