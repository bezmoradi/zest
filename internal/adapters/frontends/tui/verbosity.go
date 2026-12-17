package tui

import "errors"

const (
	VerbosityMinimal = "minimal"
	VerbosityNormal  = "normal"
	VerbosityVerbose = "verbose"
)

func verbosityChoices() []settingChoice {
	return []settingChoice{
		{value: VerbosityMinimal, cols: []string{VerbosityMinimal, "each call on one line; a result only when something went wrong"}},
		{value: VerbosityNormal, cols: []string{VerbosityNormal, "each call and its result line, the output of a failed command"}},
		{value: VerbosityVerbose, cols: []string{VerbosityVerbose, "also the last lines of every command's output"}},
	}
}

func (m *model) verbosityCommand(args []string) {
	switch len(args) {
	case 0:
		m.openPicker(settingVerbosity)
	case 1:
		if !m.listed(verbosityChoices(), args[0], "verbosity") {
			return
		}
		if err := m.chooseSetting(settingVerbosity, args[0]); err != nil {
			m.commitFailure(err, "the verbosity stays "+m.cfg.Verbosity)
		}
	default:
		m.commitUsage("usage: /verbosity [minimal|normal|verbose]")
	}
}

func (m *model) applyVerbosity(level string, save bool) error {
	if m.cfg.Settings == nil {
		return errors.New("the verbosity can't be changed in this session")
	}
	when := " now"
	if level == m.cfg.Verbosity {
		when = alreadyInUse
	}
	m.cfg.Verbosity = level
	shown := "verbosity " + level
	if !save {
		m.commitChoice(when, span{shown, m.th.plain}, span{sessionLine(when), m.th.muted})
		return nil
	}
	if err := m.cfg.Settings.SaveVerbosity(level); err != nil {
		m.commitWarning(shown + when + ", but it couldn't be saved: " + m.sanitize(err.Error()))
		return nil
	}
	m.commitChoice(when, span{shown, m.th.plain}, span{savedLine(when), m.th.muted})
	return nil
}
