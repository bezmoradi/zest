package tui

import (
	"context"
	"errors"
)

const (
	VerbosityMinimal = "minimal"
	VerbosityNormal  = "normal"
	VerbosityVerbose = "verbose"
)

func verbosityChoices() []settingChoice {
	return []settingChoice{
		choiceOf(VerbosityMinimal, VerbosityMinimal, "each call on one line; more only when something went wrong"),
		choiceOf(VerbosityNormal, VerbosityNormal, "each call and its result line, the output of a failed command"),
		choiceOf(VerbosityVerbose, VerbosityVerbose, "also the last lines of every command's output"),
	}
}

func (m *model) verbosityCommand(args []string) {
	switch len(args) {
	case 1:
		if !m.listed(verbosityChoices(), args[0], "verbosity") {
			return
		}
		if err := m.chooseSetting(settingVerbosity, args[0]); err != nil {
			m.commitFailure(err, "the verbosity stays "+m.cfg.Verbosity)
		}
	default:
		m.commitError("usage: `/verbosity [minimal|normal|verbose]`")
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
		m.commitChoice(when, cell{shown, asValue}, cell{sessionLine(when), asDetail})
		return nil
	}
	settings := m.cfg.Settings
	m.saveChoice(when, []cell{{shown, asValue}}, func(ctx context.Context) error { return settings.SaveVerbosity(ctx, level) })
	return nil
}
