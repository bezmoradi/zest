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
		}
	}
	return ""
}

func (s Spot) writtenWhereFound(reached Reached, spared string) []string {
	targets := s.targetsOf(reached.Commands, spared)
	for _, script := range reached.Scripts {
		inner, known := s.scripts[script.Text]
		if !known || !strings.Contains(script.Text, foundPath) {
			continue
		}
		for _, write := range inner.Writes {
			targets = append(targets, write.Path)
		}
		inner.Any(func(step Step) bool {
			targets = append(targets, s.targetsOf(step.Commands, spared)...)
			return s.Effort.Spent()
		})
	}
	return slices.DeleteFunc(targets, func(target string) bool {
		return !strings.HasPrefix(inputQuotes.Replace(Written(target)), foundPath)
	})
}

func (s Spot) targetsOf(commands []Call, spared string) []string {
	var out []string
	for _, command := range commands {
		if !s.Effort.Spend(len(command.Words)) {
			break
		}
		name := ProgramKey(command.Words[0])
		if name == spared {
			continue
		}
		for target := range writeTargets(name, command.Words[1:]) {
			if !s.Effort.Spend(1 + len(target)/pathBytesPerStep) {
				return out
			}
			out = append(out, target)
		}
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
