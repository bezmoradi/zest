package domain

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

func (s Spot) foundWritesHold(starts []string, started map[int]Reached, call Call) string {
	judged := map[string]bool{}
	for _, at := range slices.Sorted(maps.Keys(started)) {
		for _, target := range s.writtenWhereFound(started[at], "") {
			if judged[target] {
				continue
			}
			judged[target] = true
			if hold := s.startWritesHold(target, starts, call); hold != "" {
				return hold
			}
		}
	}
	return ""
}

func (s Spot) startWritesHold(target string, starts []string, call Call) string {
	for _, start := range starts {
		if !s.Effort.Spend(builtSteps(target, start)) {
			return HoldExhausted
		}
		below := strings.TrimRight(start, "/") + "/" + foundPath
		if hold := s.writesHold(slices.Values([]string{foundAt(target, start), foundAt(target, below)}), call); hold != "" {
			return hold
		}
		if s.aboveHome(start, call) {
			return HoldOn(HoldMayWriteHome, Tilde(start, s.Places.Home))
		}
	}
	return ""
}

func (s Spot) writtenWhereFound(reached Reached, spared string) []string {
	var out []string
	add := func(context Context, targets ...string) {
		for _, target := range targets {
			if found, starts := context.startingAtFound(target); starts {
				out = append(out, found)
			}
		}
	}
	for _, command := range reached.Commands {
		add(command.Context, s.targetsOf(command, spared)...)
	}
	for _, script := range reached.Scripts {
		inner, known := s.scripts[script.Text]
		if !known || !strings.Contains(script.Text, foundPath) && len(script.Listed) == 0 {
			continue
		}
		for _, write := range inner.Writes {
			add(Context{Listed: write.Listed}, write.Path)
		}
		inner.Any(func(step Step) bool {
			for _, command := range step.Commands {
				add(command.Context, s.targetsOf(command, spared)...)
			}
			return s.Effort.Spent()
		})
	}
	return out
}

func (s Spot) targetsOf(command Call, spared string) []string {
	name := ProgramKey(command.Words[0])
	if name == spared || !s.Effort.Spend(len(command.Words)) {
		return nil
	}
	var out []string
	for target := range changedTargets(name, command.Words[1:]) {
		if !s.Effort.Spend(1 + len(target)/pathBytesPerStep) {
			break
		}
		out = append(out, target)
	}
	return out
}

func foundAt(target, start string) string {
	built := strings.ReplaceAll(Written(target), foundPath, Written(start))
	if Unread(target) || Unread(start) {
		return UnreadWord(built)
	}
	return built
}

func (s Spot) aboveHome(start string, call Call) bool {
	if Unread(start) || s.Places.Home == "" {
		return false
	}
	folders := []string{s.absolute(start)}
	if call.AfterCd && !filepath.IsAbs(start) {
		folders = nil
		for _, folder := range call.Folders {
			if filepath.IsAbs(folder) {
				folders = append(folders, filepath.Join(folder, start))
			}
		}
	}
	homes := s.spellings(s.Places.Home)
	return slices.ContainsFunc(s.withReal(folders), func(folder string) bool {
		return slices.ContainsFunc(homes, func(home string) bool { return within(home, folder) })
	})
}
