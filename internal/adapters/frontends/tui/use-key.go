package tui

import (
	"errors"
	"slices"
	"strconv"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	modelKey         = "model.id"
	providerNameKey  = "provider.name"
	exploreModelKey  = "explore.model"
	builderModelKey  = "builder.model"
	builderKey       = "agent.builder"
	autopilotKey     = "agent.autopilot"
	readOnlyKey      = "agent.read_only"
	webKey           = "web.enabled"
	promptHistoryKey = "ui.prompt_history"
	effortSuffix     = ".effort"
	keyDuringRun     = "a run is going on, and this setting can't change during one: wait until it ends or stop it with Ctrl+C; nothing was written"
	keyWaits         = "this session doesn't use it: correct the rest of the config file, then `/reload`"
)

type keyUse struct {
	key  string
	when KeyTiming
}

var betweenRuns = []string{modelKey, exploreModelKey, builderModelKey, builderKey, readOnlyKey, webKey}

func (m *model) waitsForRun(key string) bool {
	return m.works() && slices.Contains(betweenRuns, key)
}

func (m *model) useKey(key, value string) {
	fileWrong := m.noteSaved(key)
	if s, ok := settingOfKey(key, m.cfg.Provider); ok {
		m.cfg.SessionOnly.drop(s.kind)
	}
	now, err := m.cfg.Settings.UseKey(key)
	if err != nil {
		m.keyBesideProblem(key, value, err, fileWrong)
		return
	}
	used := keyUse{key: key, when: now.When}
	if m.run != nil && key == m.effortKey() {
		used.when = KeyNextPrompt
	}
	if err := m.useNow(key, now); err != nil {
		m.commitWarning(m.settingName(key) + " is saved for new sessions, but this one doesn't use it: " + m.errorText(err))
		used = keyUse{}
	} else if fileWrong {
		m.sayKeyUse(used)
	}
	if m.cfg.Reload != nil && !fileWrong {
		m.reload(used)
	}
}

func (m *model) valueInUse(key string) string {
	switch key {
	case autopilotKey:
		return strconv.FormatBool(m.autopilotOn)
	case readOnlyKey:
		return strconv.FormatBool(m.readOnly)
	}
	return strconv.Itoa(m.cfg.PromptHistory)
}

func (m *model) sayKeyUse(used keyUse) {
	from, inUse := map[KeyTiming]string{KeyNow: " now", KeyNextPrompt: fromNextPrompt, KeyNextRequest: " from the next request"}[used.when]
	if !inUse {
		m.commitNote(keyWaits, asDetail)
		return
	}
	m.commitNote(m.settingName(used.key)+" applies"+from, asDetail)
}

func (m *model) keyBesideProblem(key, value string, problem error, fileWrong bool) {
	s, _ := settingOfKey(key, m.cfg.Provider)
	if kind, on := s.kind, value == "true"; isMode(kind) && tightens(kind, on) {
		m.startMode(kind, on)
		if err := m.switchMode(kind, on); err != nil {
			m.commitFailure(err, "")
		}
		return
	}
	if fileWrong {
		m.sayKeyUse(keyUse{key: key})
		return
	}
	m.commitFailure(problem, "it is saved, but "+keyWaits)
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
		return m.useWeb(now.Web)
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
		if err := m.helperTakesEffort(now.ExploreModel, m.cfg.Effort.Effort()); err != nil {
			return err
		}
		if err := m.session.Explore.SetExploreModel(now.ExploreModel); err != nil {
			return err
		}
		m.session.ExploreModel = now.ExploreModel
	case builderModelKey:
		if m.session.BuilderModelSwitch == nil {
			return errors.New("the builder's model can't be changed in this session")
		}
		if err := m.helperTakesEffort(now.BuilderModel, m.cfg.Effort.Effort()); err != nil {
			return err
		}
		if err := m.session.BuilderModelSwitch.SetBuilderModel(now.BuilderModel); err != nil {
			return err
		}
		m.session.BuilderModel = now.BuilderModel
	case promptHistoryKey:
		m.usePromptHistory(now.PromptHistory)
	case m.effortKey():
		return m.useEffort(now.Effort)
	}
	return nil
}

func (m *model) usePromptHistory(prompts int) {
	m.historyDue = prompts > m.cfg.PromptHistory
	m.cfg.PromptHistory = prompts
	m.trimHistory()
}

func (m *model) useAutopilot(on bool) error {
	before := m.autopilotOn
	if err := m.switchMode(settingAutopilot, on); err != nil {
		return err
	}
	if on && !before {
		m.commitWarning(permission.AutopilotOnNotice)
		m.sayWithoutUndo()
	}
	return nil
}
