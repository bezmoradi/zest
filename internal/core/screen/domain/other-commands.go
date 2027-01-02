package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxOtherCommands   = 8
	maxCommandAbout    = 100
	maxScreenRows      = 100
	maxScreenChars     = 10_000
	maxScreenTitle     = 100
	minAnswers         = 2
	maxAnswers         = 9
	maxInputTextChars  = 4000
	maxInputTextLines  = 100
	MaxScreensInARow   = 20
	commandNameStarter = "/"
)

type OtherCommand struct {
	Extension string
	Name      string
	About     string
	Off       string
}

type CommandQuestion struct {
	Session  string
	Root     string
	ReadOnly bool
	Command  string
	Chosen   []string
}

type ScreenShape string

const (
	ListScreen     ScreenShape = "list"
	ReportScreen   ScreenShape = "report"
	QuestionScreen ScreenShape = "question"
)

type OtherScreen struct {
	Shape ScreenShape
	Title string
	Rows  []Record
}

func (s OtherScreen) Chooses() bool { return s.Shape != ReportScreen }

func (s OtherScreen) Shows() bool { return s.Shape != "" }

type CommandReply struct {
	Screen      OtherScreen
	Input       string
	NetworkUses int
}

type StoppedError struct {
	Failures int
	Why      string
}

func (e *StoppedError) Error() string {
	return fmt.Sprintf("it stopped after %d failures in a row: %s", e.Failures, e.Why)
}

func CheckOtherCommands(commands []OtherCommand) error {
	if len(commands) < 1 || len(commands) > maxOtherCommands {
		return fmt.Errorf("describe declares %d commands; it may declare 1 to %d", len(commands), maxOtherCommands)
	}
	for at, command := range commands {
		if !validOtherName(command.Name) {
			return fmt.Errorf("describe's command: the name %q must be %s", command.Name, otherNameShape)
		}
		if slices.ContainsFunc(commands[:at], func(c OtherCommand) bool { return c.Name == command.Name }) {
			return fmt.Errorf("describe names the command %s twice", commandNameStarter+command.Name)
		}
		if err := checkShown(command.About, Muted, maxCommandAbout); err != nil {
			return fmt.Errorf("describe's text about %s: %w", commandNameStarter+command.Name, err)
		}
		if strings.TrimSpace(command.About) == "" {
			return fmt.Errorf("describe says nothing about %s", commandNameStarter+command.Name)
		}
	}
	return nil
}

func checkShown(text string, role Role, most int) error {
	if !slices.Contains(screenRoles(), role) {
		return fmt.Errorf("no role is called %q here; the roles are %s", role, listed(screenRoles()))
	}
	if err := checkOtherForm(Form{Text: text, Role: role}); err != nil {
		return err
	}
	if chars := utf8.RuneCountInString(text); chars > most {
		return fmt.Errorf("it has %d characters, and at most %d are allowed", chars, most)
	}
	if sign, own := startsWithOwnMark(text); own {
		return fmt.Errorf("it begins with %q, one of the marks that only Zest itself may draw, or one like it", sign)
	}
	return nil
}

func screenRoles() []Role {
	return slices.DeleteFunc(otherRoles(), func(r Role) bool { return r == Warning })
}

func startsWithOwnMark(text string) (string, bool) {
	_, size := utf8.DecodeRuneInString(strings.TrimSpace(text))
	sign := strings.TrimSpace(text)[:size]
	return sign, slices.ContainsFunc(OwnMarks(), func(o OwnMark) bool {
		return sign != "" && (sign == o.Text || strings.Contains(o.Alike, sign))
	})
}

func CheckCommandReply(r CommandReply) error {
	if r.Screen.Shows() {
		return r.Screen.check()
	}
	if err := checkInputText(r.Input); err != nil {
		return fmt.Errorf("its text for the input: %w", err)
	}
	return nil
}

func checkInputText(text string) error {
	switch {
	case strings.TrimSpace(text) == "":
		return errors.New("it is empty")
	case strings.ContainsAny(strings.TrimSpace(text)[:1], "/!"):
		return errors.New("it begins with / or !, and only you start a command")
	case !utf8.ValidString(text):
		return errors.New("it isn't UTF-8")
	case strings.ContainsRune(text, utf8.RuneError):
		return errors.New("it holds the character U+FFFD, which the input leaves out")
	case utf8.RuneCountInString(text) > maxInputTextChars:
		return fmt.Errorf("it has more than %d characters", maxInputTextChars)
	case strings.Count(text, "\n") >= maxInputTextLines:
		return fmt.Errorf("it has more than %d lines", maxInputTextLines)
	}
	return nil
}

func (s OtherScreen) check() error {
	if err := checkShown(s.Title, Plain, maxScreenTitle); err != nil {
		return fmt.Errorf("its title: %w", err)
	}
	fewest, most := 1, maxScreenRows
	switch {
	case s.Shape == QuestionScreen && strings.TrimSpace(s.Title) == "":
		return errors.New("its question has no title, which is what it asks")
	case s.Shape == QuestionScreen:
		fewest, most = minAnswers, maxAnswers
	case s.Shape == ReportScreen && strings.TrimSpace(s.Title) != "":
		fewest = 0
	}
	if len(s.Rows) < fewest || len(s.Rows) > most {
		return fmt.Errorf("its %s has %d rows, and must have %d to %d", s.Shape, len(s.Rows), fewest, most)
	}
	if err := checkRecords(s.Rows, maxScreenChars, func(text string, role Role) error { return checkShown(text, role, maxOtherChars) }); err != nil {
		return err
	}
	if !s.Chooses() {
		return nil
	}
	for at, row := range s.Rows {
		if strings.TrimSpace(row.Name) == "" {
			return fmt.Errorf("its row %d has no name, by which Zest says that you chose it", at+1)
		}
		if slices.ContainsFunc(s.Rows[:at], func(r Record) bool { return r.Name == row.Name }) {
			return fmt.Errorf("it names the row %q twice", row.Name)
		}
	}
	return nil
}
