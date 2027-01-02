package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	shortPause   = time.Second
	promptPause  = 500 * time.Millisecond
	inputText    = "cursor-row=› "
	emptyInput   = inputText + "Describe a task or hit / for commands"
	idleTerminal = "› Describe a task"
	suggestion   = "continue · Tab to use it"
	planText     = "/undo"
	finishedText = "run_completed"
	queuedText   = "queued: "
)

var endsOfRun = []string{`\x07`, "\a", `\x1b\[5 q`, "conversation compacted", "/retry", "${row.finished}"}

var (
	waitsForNoRun = regexp.MustCompile(`^(/[a-z-]+( |$)| *exit *$)`)
	worksInARun   = regexp.MustCompile(`^(/queue\b| *quit *$)`)
	holdsText     = regexp.MustCompile(`› \S`)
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
	Do   string `yaml:"do"`
	As   string `yaml:"as"`
	On   string `yaml:"on"`
	With struct {
		Command string `yaml:"command"`
		Args    names  `yaml:"args"`
		Text    string `yaml:"text"`
		Paste   string `yaml:"paste"`
		Keys    names  `yaml:"keys"`
	} `yaml:"with"`
	Wait         time.Duration     `yaml:"wait"`
	Eventually   yaml.Node         `yaml:"eventually"`
	Consistently yaml.Node         `yaml:"consistently"`
	Expect       map[string]claims `yaml:"expect"`
	terminal     bool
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
	return s.claims(kind, "$.stdout_text", text)
}

func (s specStep) claims(kind, path, text string) bool {
	node := s.Expect[kind][path]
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
	for _, suite := range []string{"main", "docker", "macos", "undo"} {
		paths, err := filepath.Glob(filepath.Join(root, "proctor", suite, "specs", "*.yaml"))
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
		steps := asTmux(scenario.Steps)
		for _, step := range commandsBeforeTheEnd(steps) {
			problems = append(problems, fmt.Sprintf("%s: %s: step %s types a command or leaves while the run before it may still be working or saving its undo snapshot: first wait, with eventually, for a tmux-screen that contains %q, or a zest.screen that contains %q or, after a stopped run, %q; if the scenario wants the run to go on, for %q or %q", path, scenario.ID, step, idleText, idleTerminal, suggestion, busyText, runningText))
		}
		for _, step := range steps {
			if step.looksOnce() {
				problems = append(problems, fmt.Sprintf("%s: %s: step %s looks at the screen once after a wait, which a busy machine fails: use eventually, or consistently for something that must not happen", path, scenario.ID, step.ID))
			}
		}
		for _, step := range commandsBeforeTheBell(steps) {
			problems = append(problems, fmt.Sprintf("%s: %s: step %s sends a command while the run before it may still be working or saving its undo snapshot: first wait, with eventually, for the bell that ends the run (matches: '(?s).*ANSWER.*\\x07.*'), or for %q in the session's journal; if the scenario wants a refusal, its next look names %q", path, scenario.ID, step, finishedText, refusedText))
		}
		for _, step := range needlessWaits(steps) {
			problems = append(problems, fmt.Sprintf("%s: %s: step %s waits a fixed time behind a sign that Zest takes keys: remove its wait", path, scenario.ID, step))
		}
		for _, step := range mistimedAnswers(steps) {
			problems = append(problems, fmt.Sprintf("%s: %s: step %s doesn't answer a prompt %s after the look that shows it: Zest ignores the keys of the first 400 ms, and a longer wait is time lost", path, scenario.ID, step, promptPause))
		}
		for _, step := range entersInsideAPaste(steps) {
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
	case op == "keys" && (last == "C-d" || before != knownBusy && s.leavesByInterrupt()):
		return before, unknown
	case op == "keys" && last == "C-c" && before == knownBusy, before == asked && (op == "keys" || op == "type"):
		return working, false
	case op == "paste":
		return prompted, false
	case op != "type" || len(text) < 2:
		return before, false
	case before == knownBusy, worksInARun.MatchString(text):
		return before, false
	case startsWork.MatchString(text) && (text != planText || !s.terminal):
		return working, unknown
	case waitsForNoRun.MatchString(text):
		return before, unknown
	case strings.HasPrefix(text, "/"):
		return before, false
	default:
		return prompted, false
	}
}

func (s specStep) leavesByInterrupt() bool {
	return strings.HasSuffix(strings.Join(s.With.Args, " "), " C-c C-c")
}

func (s specStep) looksOnce() bool {
	return strings.HasPrefix(s.With.Command, "tmux-") && s.With.Command != "tmux-server" && s.Wait > 0 && s.Eventually.Kind == 0 && s.Consistently.Kind == 0
}

func commandsBeforeTheBell(steps []specStep) []string {
	var found []string
	unsure := map[string]bool{}
	for i, step := range steps {
		session, text := step.On, step.With.Text
		switch {
		case strings.HasSuffix(step.Do, ".start"):
			unsure[step.As] = false
		case step.Do == "files.read" && step.claims("contains", "$.text", finishedText):
			clear(unsure)
		case strings.HasSuffix(step.Do, ".output") && step.Eventually.Kind != 0 && step.showsTheEnd():
			unsure[session] = false
		case !strings.HasSuffix(step.Do, ".stdin"):
		case waitsForNoRun.MatchString(strings.TrimSuffix(text, "\r")) || text == "\x04":
			if unsure[session] && !refusedOnPurpose(session, steps[i+1:]) {
				found = append(found, step.ID)
			}
		case len(text) > 1 && strings.HasSuffix(text, "\r") && !strings.HasPrefix(text, "/") && !worksInARun.MatchString(strings.TrimSuffix(text, "\r")):
			unsure[session] = true
		}
	}
	return found
}

func (s specStep) showsTheEnd() bool {
	return slices.ContainsFunc(endsOfRun, func(end string) bool { return s.names("matches", end) || s.names("contains", end) })
}

func refusedOnPurpose(session string, later []specStep) bool {
	for _, step := range later {
		if step.On == session && strings.HasSuffix(step.Do, ".output") {
			return step.names("contains", refusedText) || step.names("matches", queuedText)
		}
	}
	return false
}

type paneInput struct {
	shown, empty, typed, pasted, opening, back bool
}

func (p paneInput) takesAtOnce(op, key string) bool {
	if p.back || p.pasted {
		return false
	}
	if key == "Enter" {
		return p.empty && p.typed
	}
	return p.shown && !p.typed && (op == "type" || op == "keys")
}

func needlessWaits(steps []specStep) []string {
	var found []string
	panes := map[string]paneInput{}
	for _, step := range steps {
		if len(step.With.Args) == 0 {
			continue
		}
		if step.With.Command == "tmux-screen" {
			name := step.With.Args[0]
			sure := step.Eventually.Kind != 0
			shown, empty := step.names("contains", inputText), step.names("contains", emptyInput)
			panes[name] = paneInput{
				shown:  sure && shown,
				empty:  sure && empty,
				pasted: panes[name].pasted,
				back:   panes[name].back || panes[name].opening && shown && !empty,
			}
			continue
		}
		if step.With.Command != "tmux" || len(step.With.Args) < 3 {
			continue
		}
		op, name, last := step.With.Args[0], step.With.Args[1], step.With.Args[len(step.With.Args)-1]
		pane := panes[name]
		if step.Wait > 0 && step.Wait <= shortPause && pane.takesAtOnce(op, last) {
			found = append(found, step.ID)
		}
		plain := op == "type" && !pane.typed && !strings.ContainsAny(last, "\r\n\t@")
		pasted := strings.HasPrefix(op, "paste") || strings.HasPrefix(op, "hex") || op == "type-file" || op == "type" && strings.ContainsAny(last, "\r\n\t") || pane.pasted && last != "Enter"
		panes[name] = paneInput{empty: pane.empty && plain, typed: op == "type", pasted: pasted, opening: last == "Enter" || strings.HasPrefix(op, "start"), back: pane.back && last != "Enter"}
	}
	return found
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

func mistimedAnswers(steps []specStep) []string {
	var found []string
	asks := map[string]bool{}
	for _, step := range steps {
		if !step.terminal {
			continue
		}
		if step.With.Command == "tmux-screen" {
			asks[step.On] = step.Eventually.Kind != 0 && slices.ContainsFunc(step.texts("contains"), isQuestion)
			continue
		}
		if asks[step.On] && step.With.Args[2] != "C-c" && step.Wait != promptPause && step.Wait <= shortPause {
			found = append(found, step.ID)
		}
		asks[step.On] = false
	}
	return found
}

func isQuestion(text string) bool {
	return strings.HasSuffix(text, "?")
}

func (s specStep) texts(kind string) []string {
	node := s.Expect[kind]["$.stdout_text"]
	if node.Kind == yaml.ScalarNode {
		return []string{node.Value}
	}
	var texts []string
	for _, one := range node.Content {
		texts = append(texts, one.Value)
	}
	return texts
}

func asTmux(steps []specStep) []specStep {
	terminals := map[string]bool{}
	for _, step := range steps {
		if strings.HasSuffix(step.Do, ".screen") {
			terminals[step.On] = true
		}
	}
	var out []specStep
	for _, step := range steps {
		if !terminals[step.On] && !terminals[step.As] {
			out = append(out, step)
			continue
		}
		switch op := step.Do[strings.LastIndex(step.Do, ".")+1:]; op {
		case "start":
			out = append(out, step.asCommand("tmux", "start", step.As, strings.Join(step.With.Args[max(len(step.With.Args)-1, 0):], "")))
		case "screen":
			out = append(out, step.asTmuxLook())
		case "stdin":
			out = append(out, step.asTmuxKeys()...)
		}
	}
	return out
}

func (s specStep) asCommand(command string, args ...string) specStep {
	s.Do, s.terminal = "", true
	s.With.Command, s.With.Args = command, args
	return s
}

func (s specStep) asTmuxLook() specStep {
	look := s.asCommand("tmux-screen", s.On)
	look.Expect = map[string]claims{}
	for kind, texts := range s.Expect {
		look.Expect[kind] = claims{"$.stdout_text": texts["$.text"]}
	}
	shown := look.texts("contains")
	seen := slices.Concat(shown, look.texts("matches"))
	names := func(text string) bool {
		return slices.ContainsFunc(seen, func(one string) bool { return strings.Contains(one, text) })
	}
	idles := names(idleTerminal) || names(suggestion)
	switch {
	case slices.ContainsFunc(shown, isQuestion):
	case idles || !slices.ContainsFunc(shown, holdsText.MatchString):
		shown = append(shown, emptyInput)
	default:
		shown = append(shown, inputText)
	}
	if idles {
		shown = append(shown, idleText)
	}
	list := yaml.Node{Kind: yaml.SequenceNode}
	for _, text := range shown {
		list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: text})
	}
	look.Expect["contains"] = claims{"$.stdout_text": list}
	return look
}

func (s specStep) asTmuxKeys() []specStep {
	var out []specStep
	if s.With.Paste != "" {
		out = append(out, s.asCommand("tmux", "paste", s.On, s.With.Paste))
	}
	if s.With.Text != "" {
		out = append(out, s.asCommand("tmux", "type", s.On, s.With.Text))
	}
	if len(s.With.Keys) > 0 {
		args := []string{"keys", s.On}
		for _, key := range s.With.Keys {
			args = append(args, strings.NewReplacer("Ctrl+C", "C-c", "Ctrl+D", "C-d").Replace(key))
		}
		out = append(out, s.asCommand("tmux", args...))
	}
	for i := 1; i < len(out); i++ {
		out[i].Wait = 0
	}
	return out
}
