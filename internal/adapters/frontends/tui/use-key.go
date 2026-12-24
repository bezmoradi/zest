package tui

import (
	"errors"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	modelKey         = "model.id"
	exploreModelKey  = "explore.model"
	builderKey       = "agent.builder"
	autopilotKey     = "agent.autopilot"
	readOnlyKey      = "agent.read_only"
	webKey           = "web.enabled"
	promptHistoryKey = "ui.prompt_history"
	effortSuffix     = ".effort"
	keyDuringRun     = "a run is going on, and this key can't change during one: wait until it ends or stop it with Ctrl+C; nothing was written"
)

type keyUse struct {
	key  string
	when KeyTiming
}

var betweenRuns = []string{modelKey, exploreModelKey, builderKey, readOnlyKey, webKey}

var modeKeys = map[settingKind]string{
	settingAutopilot: autopilotKey,
	settingReadOnly:  readOnlyKey,
}

var rowOfKey = map[string]settingKind{
	modelKey:       settingModel,
	runCostKey:     settingLimit,
	builderKey:     settingBuilder,
	"ui.theme":     settingTheme,
	"ui.notify":    settingNotify,
	"ui.verbosity": settingVerbosity,
}

func (m *model) useKey(key, value string) {
	kind, ok := rowOfKey[key]
	if key == m.effortKey() {
		kind, ok = settingEffort, true
	}
	if ok {
		delete(m.sessionOnly, kind)
	}
	now, err := m.cfg.Settings.UseKey(key)
	if err != nil {
		m.keyBesideProblem(key, value, err)
		return
	}
	used := keyUse{key: key, when: now.When}
	if err := m.useNow(key, now); err != nil {
		m.commitWarning(key + " is saved for new sessions, but this one doesn't use it: " + m.sanitize(err.Error()))
		used = keyUse{}
	}
	if m.cfg.Reload != nil {
		m.reload(used)
	}
}

func (m *model) keyBesideProblem(key, value string, problem error) {
	for kind, name := range modeKeys {
		on := value == "true"
		if key != name || !tightens(kind, on) {
			continue
		}
		m.startMode(kind, on)
		if err := m.switchMode(kind, on); err != nil {
			m.commitFailure(err, "")
		}
		m.noteFileProblem()
		return
	}
	m.commitFailure(problem, "it is saved, but this session doesn't use it: correct the rest of the config file, then /reload")
}

func (m *model) effortKey() string {
	return "provider." + m.cfg.Provider + effortSuffix
}

func (m *model) useNow(key string, now InUse) error {
	if now.When == KeyOnReload {
		return nil
	}
	switch key {
	case autopilotKey:
		return m.useAutopilot(now.Autopilot)
	case readOnlyKey:
		return m.switchMode(settingReadOnly, now.ReadOnly)
	case builderKey:
		return m.useBuilder(now.Builder)
	case webKey:
		reaches, err := m.useWeb(now.Web)
		if err == nil && !reaches {
			return errors.New("it started without the web tools and its tool list can't change")
		}
		return err
	case modelKey:
		if m.session.Model == nil {
			return errors.New("the model can't be changed in this session")
		}
		if err := m.useModel(now.Model); err != nil {
			return err
		}
		if m.releaseIfLifted() {
			m.holdIfDue(agentdomain.WakeAfterSwitch)
		}
	case exploreModelKey:
		if m.session.Explore == nil {
			return errors.New("the explore model can't be changed in this session")
		}
		if err := m.session.Explore.SetExploreModel(now.ExploreModel); err != nil {
			return err
		}
		m.session.ExploreModel = now.ExploreModel
	case promptHistoryKey:
		m.cfg.PromptHistory = now.PromptHistory
		m.trimHistory()
	case m.effortKey():
		if m.cfg.Effort == nil {
			return errors.New("the effort can't be changed in this session")
		}
		return m.cfg.Effort.SetEffort(now.Effort)
	}
	return nil
}

func (m *model) useAutopilot(on bool) error {
	before := m.autopilotOn
	if err := m.switchMode(settingAutopilot, on); err != nil {
		return err
	}
	if on && !before {
		m.commitWarning(permission.AutopilotOnNotice)
	}
	return nil
}
