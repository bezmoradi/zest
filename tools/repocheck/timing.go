package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	runningText  = "Ctrl+C to stop"
	approvalText = "Run this command?"
	idleText     = "busy=no"
	busyText     = "busy=yes"
	refusedText  = "a run is in progress"
	pasteGuard   = 600 * time.Millisecond
)

var (
	waitsForNoRun = regexp.MustCompile(`^(/[a-z-]+( |$)| *(exit|quit) *$)`)
	worksInARun   = regexp.MustCompile(`^/(queue)\b`)
	startsWork    = regexp.MustCompile(`^/(compact|review|undo|fork)\b`)
)

type paneState int

const (
	idle paneState = iota
	prompted
	working
	knownBusy
	asked
)

type specStep struct {
	ID   string `yaml:"id"`
	With struct {
		Command string `yaml:"command"`
		Args    names  `yaml:"args"`
	} `yaml:"with"`
	Wait         time.Duration     `yaml:"wait"`
	Eventually   yaml.Node         `yaml:"eventually"`
	Consistently yaml.Node         `yaml:"consistently"`
	Expect       map[string]claims `yaml:"expect"`
}

type claims map[string]yaml.Node

func (c *claims) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	return node.Decode((*map[string]yaml.Node)(c))
}

type specScenario struct {
	ID    string     `yaml:"id"`
	Steps []specStep `yaml:"steps"`
}

type specFile struct {
	Tables    []specScenario `yaml:"tables"`
	Scenarios []specScenario `yaml:"scenarios"`
}

func (s specStep) names(kind, text string) bool {
	node := s.Expect[kind]["$.stdout_text"]
	if node.Kind == yaml.ScalarNode {
		return strings.Contains(node.Value, text)
	}
	for _, one := range node.Content {
		if strings.Contains(one.Value, text) {
			return true
		}
	}
	return false
}

func (s specStep) namesAny(kind string) bool {
	_, named := s.Expect[kind]["$.stdout_text"]
	return named
}

func checkTiming(root string) ([]string, error) {
	var problems []string
	for _, suite := range []string{"proctor", "proctor-docker", "proctor-macos"} {
		paths, err := filepath.Glob(filepath.Join(root, suite, "specs", "*.yaml"))
		if err != nil {
			return nil, fmt.Errorf("list the specs of %s: %w", suite, err)
		}
		if len(paths) == 0 {
			return nil, fmt.Errorf("%s has no specs", suite)
		}
		for _, path := range paths {
			found, err := timingProblems(path)
			if err != nil {
				return nil, err
			}
			problems = append(problems, found...)
		}
	}
	return problems, nil
}

func timingProblems(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read a spec: %w", err)
	}
	var file specFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var problems []string
	for _, scenario := range append(file.Tables, file.Scenarios...) {
		for _, step := range commandsBeforeTheEnd(scenario.Steps) {
			problems = append(problems, fmt.Sprintf("%s: %s: step %s types a command or Ctrl+D while the run before it may still be working or saving its undo snapshot: first wait, with eventually, for a tmux-screen that contains %q, or %q if the scenario wants the run to go on", path, scenario.ID, step, idleText, busyText))
		}
		for _, step := range scenario.Steps {
			if step.looksOnce() {
				problems = append(problems, fmt.Sprintf("%s: %s: step %s looks at the screen once after a wait, which a busy machine fails: use eventually, or consistently for something that must not happen", path, scenario.ID, step.ID))
			}
		}
		for _, step := range entersInsideAPaste(scenario.Steps) {
			problems = append(problems, fmt.Sprintf("%s: %s: step %s presses Enter less than %s after a paste, which Zest may take for a line break", path, scenario.ID, step, pasteGuard))
		}
	}
	return problems, nil
}

func commandsBeforeTheEnd(steps []specStep) []string {
	var found []string
	panes := map[string]paneState{}
	for _, step := range steps {
		if len(step.With.Args) == 0 {
			continue
		}
		if step.With.Command != "tmux" {
			pane := step.With.Args[0]
			panes[pane] = step.shows(panes[pane])
			continue
		}
		if len(step.With.Args) < 3 {
			continue
		}
		pane := step.With.Args[1]
		next, refused := step.sends(panes[pane])
		if refused {
			found = append(found, step.ID)
		}
		panes[pane] = next
	}
	return found
}

func (s specStep) shows(before paneState) paneState {
	switch {
	case s.names("contains", approvalText):
		return asked
	case s.names("contains", runningText), s.names("contains", busyText), s.names("contains", refusedText):
		return knownBusy
	case s.Eventually.Kind == 0:
		return before
	case s.names("contains", idleText), before != working && s.names("excludes", runningText):
		return idle
	case before == knownBusy && s.namesAny("contains"):
		return working
	default:
		return before
	}
}

func (s specStep) sends(before paneState) (after paneState, refused bool) {
	op, text := s.With.Args[0], s.With.Args[2]
	last := s.With.Args[len(s.With.Args)-1]
	unknown := before == prompted || before == working
	switch {
	case strings.HasPrefix(op, "start"):
		if strings.Contains(last, " ") {
			return prompted, false
		}
		return idle, false
	case op == "keys" && last == "C-d":
		return before, unknown
	case op == "keys" && last == "C-c" && before == knownBusy, before == asked && (op == "keys" || op == "type"):
		return working, false
	case op != "type" || len(text) < 2:
		return before, false
	case before == knownBusy, worksInARun.MatchString(text):
		return before, false
	case startsWork.MatchString(text):
		return working, unknown
	case waitsForNoRun.MatchString(text):
		return before, unknown
	case strings.HasPrefix(text, "/"):
		return before, false
	default:
		return prompted, false
	}
}

func (s specStep) looksOnce() bool {
	return strings.HasPrefix(s.With.Command, "tmux-") && s.With.Command != "tmux-server" && s.Wait > 0 && s.Eventually.Kind == 0 && s.Consistently.Kind == 0
}

func entersInsideAPaste(steps []specStep) []string {
	var found []string
	pasted := map[string]bool{}
	for _, step := range steps {
		if step.With.Command != "tmux" || len(step.With.Args) < 3 {
			continue
		}
		op, pane, last := step.With.Args[0], step.With.Args[1], step.With.Args[len(step.With.Args)-1]
		if op == "keys" && last == "Enter" && pasted[pane] && step.Wait < pasteGuard {
			found = append(found, step.ID)
		}
		pasted[pane] = strings.HasPrefix(op, "paste")
	}
	return found
}
