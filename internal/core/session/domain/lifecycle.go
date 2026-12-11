package domain

import "fmt"

const (
	RunnerLocal     = "local"
	RunnerContainer = "container"
)

const (
	SettingModel  = "model"
	SettingRunner = "runner"
)

func ValidRunner(runner string) bool {
	return runner == RunnerLocal || runner == RunnerContainer
}

type Choice struct {
	Value string
	Given string
}

type FindRequest struct {
	ID       string
	Continue bool
	Root     string
	Model    Choice
	Runner   Choice
}

type FixedSettingError struct {
	SessionID string
	Setting   string
	Recorded  string
	Given     string
	Hint      string
}

func (e *FixedSettingError) Error() string {
	msg := fmt.Sprintf("session %s uses the %s %s, and a session's %s is fixed, so %s can't be used to resume it",
		e.SessionID, e.Setting, e.Recorded, e.Setting, e.Given)
	if e.Hint != "" {
		msg += "; " + e.Hint
	}
	return msg
}

func CheckFixed(id string, h Header, req FindRequest) error {
	if req.Model.Value != "" && req.Model.Value != h.Model {
		return &FixedSettingError{SessionID: id, Setting: SettingModel, Recorded: h.Model, Given: req.Model.Given}
	}
	if req.Runner.Value != "" && req.Runner.Value != h.ShellRunner {
		return &FixedSettingError{SessionID: id, Setting: SettingRunner, Recorded: h.ShellRunner, Given: req.Runner.Given}
	}
	return nil
}

type RecoveryReport struct {
	Resumed   Resumed
	Recovered []Entry
	Blocked   *RunningCall
}
