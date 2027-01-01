package domain

import (
	"fmt"
	"slices"
)

type Value struct {
	Text   string
	Role   Role
	Exact  bool
	Number bool
}

type State string

const (
	Asked   State = "asked"
	Running State = "running"
	Ended   State = "ended"
	Stopped State = "stopped"
	Failed  State = "failed"
)

type Record struct {
	Group     string
	GroupNote string
	Warns     bool
	State     State
	Name      string
	Values    []Value
	Text      []Value
	After     string
	About     string
	Below     []Value
	Action    string
	Safety    bool
}

type Changes struct {
	Shown bool
	Lines string
	Note  string
}

type ReportGroup struct {
	Title   string
	Note    string
	Warning string
	Records []Record
	Changes Changes
}

type Report struct {
	Title   string
	Note    string
	Groups  []ReportGroup
	Closing string
	Warning string
	Safety  bool
}

func recordRoles() []Role {
	return []Role{Plain, Muted, Active, Good, Warning, Failure}
}

func rowStates() []State {
	return []State{Running, Ended, Stopped, Failed}
}

func stepStates() []State {
	return []State{Asked, Ended}
}

func CheckValue(v Value) error {
	if !slices.Contains(recordRoles(), v.Role) {
		return fmt.Errorf("a text of a record can't have the role %q; the roles are %s", v.Role, listed(recordRoles()))
	}
	return nil
}

func CheckRowState(s State) error {
	if s != "" && !slices.Contains(rowStates(), s) {
		return fmt.Errorf("a row can't have the state %q; the states are %s", s, listed(rowStates()))
	}
	return nil
}

func CheckStepState(s State) error {
	if !slices.Contains(stepStates(), s) {
		return fmt.Errorf("a step can't have the state %q; the states are %s", s, listed(stepStates()))
	}
	return nil
}
