package domain

import (
	"slices"
	"strings"
)

type ExtensionHolds struct {
	Doors   []Door
	Outside []string
}

var askingDoors = []DoorKind{DoorExec, DoorFilesWrite, DoorHTTP, DoorNetConnect, DoorNetListen, DoorEnv}

var readOnlyClosed = []DoorKind{DoorExec, DoorFilesWrite, DoorHTTP, DoorNetConnect, DoorNetListen}

func (c ExtensionCall) open(kinds []DoorKind) []Door {
	return slices.DeleteFunc(c.openDoors(), func(d Door) bool { return !slices.Contains(kinds, d.Kind) })
}

func (c ExtensionCall) openDoors() []Door {
	if c.Holds == nil {
		return nil
	}
	var out []Door
	for _, d := range c.Holds.Doors {
		if !c.ReadOnly || !slices.Contains(readOnlyClosed, d.Kind) {
			out = append(out, d)
		}
	}
	return out
}

func (h *ExtensionHolds) BuilderOnly() bool {
	return h != nil && slices.ContainsFunc(h.Doors, func(d Door) bool { return d.Kind != DoorEnv && slices.Contains(askingDoors, d.Kind) })
}

func (c ExtensionCall) DoorsInQuestion() string { return DoorNames(c.openDoors()) }

func (c ExtensionCall) AskingDoors() []Door { return c.open(askingDoors) }

func (c ExtensionCall) Changes() bool { return len(c.open(readOnlyClosed)) > 0 }

func (c ExtensionCall) ReachesOutside(rootHoldsHome bool) []string {
	if c.Holds == nil {
		return nil
	}
	if !rootHoldsHome {
		return c.Holds.Outside
	}
	var out []string
	for _, d := range c.Holds.Doors {
		if d.Files() {
			out = append(out, d.String())
		}
	}
	return out
}

func DoorNames(doors []Door) string {
	names := make([]string, len(doors))
	for i, d := range doors {
		names[i] = d.String()
	}
	return strings.Join(names, ", ")
}
