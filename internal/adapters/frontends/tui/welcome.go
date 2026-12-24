package tui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	welcomeTitle    = "Welcome to Zest"
	welcomeChecking = "checking"
	welcomeSaving   = "saving in the config file"
	welcomeRefused  = "%s refused this key"
	welcomeKeyHint  = "Paste your %s API key and press Enter; Ctrl+C quits without storing it."
	welcomeLabel    = 8
	welcomeKeyMax   = 4096
	blankTopRow     = "\r\n"
)

var (
	ErrWelcomeStopped = errors.New("setup stopped: what it already wrote stays, and nothing more was written")
	ErrKeyRejected    = errors.New("the key was refused")
)

var welcomeListKeys = []string{"↑↓ to move · Enter to choose", "↑↓ · Enter", "Enter"}

type ModelChoice struct {
	ID    string
	Name  string
	About string
	Rates string
}

type WelcomeKey struct {
	From    string
	Problem string
	Where   string
	Valid   func(value string) error
	Check   func(ctx context.Context, value string) error
	Save    func(value string) error
}

type WelcomeProvider struct {
	Name     string
	Label    string
	Key      WelcomeKey
	Models   []ModelChoice
	Model    string
	Defaults string
}

type WelcomeConfig struct {
	In           *os.File
	Out          *os.File
	Sanitizer    contracts.Sanitizer
	Theme        Theme
	Providers    []WelcomeProvider
	Provider     string
	SaveProvider func(ctx context.Context, name string) error
	SaveModel    func(ctx context.Context, id string) error
	Closing      string
}

type welcomeStep int

const (
	stepProvider welcomeStep = iota
	stepKey
	stepModel
	stepDone
)

type keyCheckedMsg struct {
	value string
	err   error
}

type welcomeSavedMsg struct {
	then func() tea.Cmd
	err  error
}

type welcome struct {
	narrowWidth   int
	unicode       unicodeMode
	cfg           WelcomeConfig
	checks        context.Context
	step          welcomeStep
	pick          int
	chosen        int
	savedProvider string
	switched      bool
	providerLine  string
	field         lineField
	checking      bool
	saving        bool
	behind        []tea.Msg
	keyLine       string
	keyNote       string
	modelLine     string
	problem       string
	choice        int
	stopped       bool
	err           error
	width         int
	height        int
	haveSize      bool
	resizeGen     int
	haveProfile   bool
	haveColors    bool
	dark          bool
	convert       func(color.Color) color.Color
	th            theme
}

type Welcomed struct {
	screen *welcome
}

func (d *Welcomed) render(width int, th theme) string {
	d.screen.width, d.screen.th = width, th
	return strings.TrimSuffix(strings.Join(d.screen.lines(), "\n"), "\n")
}

func Welcome(ctx context.Context, cfg WelcomeConfig) (*Welcomed, error) {
	if cfg.Sanitizer == nil {
		return nil, errors.New("tui: no sanitizer")
	}
	if len(cfg.Providers) == 0 {
		return nil, errors.New("tui: no providers to choose from")
	}
	if cfg.Theme.name == "" {
		cfg.Theme = DefaultTheme()
	}
	checks, stopChecks := context.WithCancel(ctx)
	defer stopChecks()
	w := &welcome{cfg: cfg, checks: checks, width: 80, dark: true, convert: func(c color.Color) color.Color { return c }}
	w.th = newTheme(cfg.Theme, w.dark, w.convert)
	w.field = lineField{hidden: true, limit: welcomeKeyMax}
	w.savedProvider = cfg.Provider
	for i, p := range cfg.Providers {
		if p.Name == cfg.Provider {
			w.pick = i
		}
	}
	opts := []tea.ProgramOption{tea.WithoutSignalHandler(), tea.WithEnvironment(programEnviron())}
	if cfg.In != nil {
		opts = append(opts, tea.WithInput(cfg.In))
	}
	if cfg.Out != nil {
		opts = append(opts, tea.WithOutput(cfg.Out))
	}
	p := tea.NewProgram(w, opts...)
	watchDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			p.Send(contextDoneMsg{})
		case <-watchDone:
		}
	}()
	_, runErr := p.Run()
	runErr = errors.Join(runErr, w.unicode.putBack(cfg.Out))
	close(watchDone)
	switch {
	case runErr != nil:
		return nil, fmt.Errorf("the welcome screen: %w", runErr)
	case w.err != nil:
		return nil, w.err
	case w.stopped:
		return nil, ErrWelcomeStopped
	}
	return &Welcomed{screen: w}, nil
}

func (w *welcome) provider() WelcomeProvider {
	return w.cfg.Providers[w.chosen]
}

func (w *welcome) keySaved() bool {
	key := w.provider().Key
	return key.Save != nil && key.Problem == ""
}

func (w *welcome) currentModel() int {
	p := w.provider()
	for i, c := range p.Models {
		if c.ID == p.Model {
			return i
		}
	}
	return 0
}

func (w *welcome) keptKey() string {
	key := w.provider().Key
	if key.From == "" {
		return "none stored: " + w.cfg.Sanitizer.Sanitize(key.Problem)
	}
	return "kept, from " + w.cfg.Sanitizer.Reveal(key.From)
}

func (w *welcome) Init() tea.Cmd {
	return tea.Sequence(tea.Raw(blankTopRow), tea.Batch(
		tea.RequestBackgroundColor,
		tea.Tick(backgroundWait, func(time.Time) tea.Msg { return backgroundTimeout{} }),
	))
}

func (w *welcome) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if w.saving && typedByUser(msg) {
		if k, ok := msg.(tea.KeyPressMsg); !ok || k.Keystroke() != "ctrl+c" {
			w.behind = append(w.behind, msg)
			return w, nil
		}
	}
	switch msg := msg.(type) {
	case tea.ModeReportMsg:
		w.unicode.note(msg)
		measureLikeTerminal(msg)
	case tea.WindowSizeMsg:
		width, wasNarrow := max(msg.Width, minWidth), w.narrowWidth > 0
		w.narrowWidth = 0
		if msg.Width < minWidth {
			w.narrowWidth = max(msg.Width, 1)
		}
		resized := w.haveSize && (width != w.width || wasNarrow != (w.narrowWidth > 0))
		w.width, w.height = width, msg.Height
		w.haveSize = true
		if resized {
			w.resizeGen++
			gen := w.resizeGen
			return w, tea.Tick(resizeSettle, func(time.Time) tea.Msg { return resizedMsg{gen: gen} })
		}
	case resizedMsg:
		if msg.gen == w.resizeGen {
			return w, clearScreen()
		}
	case tea.ColorProfileMsg:
		w.convert = msg.Convert
		w.haveProfile = true
		w.th = newTheme(w.cfg.Theme, w.dark, w.convert)
	case tea.BackgroundColorMsg:
		if !w.haveColors {
			w.dark = msg.IsDark()
			w.haveColors = true
			w.th = newTheme(w.cfg.Theme, w.dark, w.convert)
		}
	case backgroundTimeout:
		w.haveColors = true
	case contextDoneMsg:
		w.stopped = true
		return w, tea.Quit
	case tea.KeyPressMsg:
		return w, w.onKey(msg)
	case tea.PasteMsg:
		if w.step == stepKey && !w.checking {
			w.field.insert(msg.Content)
			w.edited()
		}
	case welcomeSavedMsg:
		return w, w.saved(msg)
	case keyCheckedMsg:
		return w, w.checked(msg)
	}
	return w, nil
}

func (w *welcome) onKey(k tea.KeyPressMsg) tea.Cmd {
	if k.Keystroke() == "ctrl+c" {
		w.stopped = true
		return tea.Quit
	}
	switch w.step {
	case stepProvider:
		return w.providerKey(k)
	case stepKey:
		return w.keyKey(k)
	case stepModel:
		return w.modelKey(k)
	}
	return nil
}

func (w *welcome) providerKey(k tea.KeyPressMsg) tea.Cmd {
	n := len(w.cfg.Providers)
	switch k.Keystroke() {
	case "up":
		w.pick = (w.pick + n - 1) % n
	case "down":
		w.pick = (w.pick + 1) % n
	case "enter":
		return w.chooseProvider()
	default:
		if s := k.Keystroke(); len(s) == 1 && s[0] >= '1' && int(s[0]-'1') < n {
			w.pick = int(s[0] - '1')
		}
	}
	return nil
}

func (w *welcome) save(work func(ctx context.Context) error, then func() tea.Cmd) tea.Cmd {
	w.saving, w.problem = true, ""
	ctx := w.checks
	return func() tea.Msg { return welcomeSavedMsg{then: then, err: work(ctx)} }
}

func (w *welcome) saved(msg welcomeSavedMsg) tea.Cmd {
	w.saving = false
	if msg.err != nil {
		w.problem, w.behind = w.cfg.Sanitizer.Sanitize(msg.err.Error()), nil
		return nil
	}
	cmds := []tea.Cmd{msg.then()}
	behind := w.behind
	w.behind = nil
	for _, typed := range behind {
		_, cmd := w.Update(typed)
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

func (w *welcome) listHint() string {
	if w.saving {
		return w.th.muted.Render(welcomeSaving)
	}
	return w.th.muted.Render(firstFitting(welcomeListKeys, w.width-welcomeLabel-3))
}

func (w *welcome) chooseProvider() tea.Cmd {
	picked := w.cfg.Providers[w.pick]
	if picked.Name == w.savedProvider {
		return w.providerChosen(w.reveal(picked.Label) + " (kept)")
	}
	return w.save(func(ctx context.Context) error { return w.cfg.SaveProvider(ctx, picked.Name) }, func() tea.Cmd {
		w.savedProvider, w.switched = picked.Name, true
		return w.providerChosen(w.reveal(picked.Label))
	})
}

func (w *welcome) providerChosen(line string) tea.Cmd {
	w.providerLine = line
	w.chosen, w.problem = w.pick, ""
	w.keyLine, w.keyNote = "", ""
	w.field.set("")
	w.choice = w.currentModel()
	if !w.keySaved() {
		w.keyLine = w.keptKey()
		return w.toModels()
	}
	w.step = stepKey
	return nil
}

func (w *welcome) keyKey(k tea.KeyPressMsg) tea.Cmd {
	if w.checking {
		return nil
	}
	if k.Keystroke() == "esc" {
		w.step, w.problem = stepProvider, ""
		w.field.set("")
		return nil
	}
	if k.Keystroke() != "enter" {
		w.field.key(k)
		w.edited()
		return nil
	}
	key := w.provider().Key
	value := strings.TrimSpace(w.field.text())
	w.field.set("")
	if value == "" && key.From != "" {
		w.keyLine, w.keyNote = w.keptKey(), ""
		w.problem = ""
		return w.toModels()
	}
	if value == "" {
		w.problem = "paste your API key first"
		return nil
	}
	if err := key.Valid(value); err != nil {
		w.problem = w.cfg.Sanitizer.Sanitize(err.Error())
		return nil
	}
	w.problem = ""
	w.checking = true
	check, ctx := key.Check, w.checks
	return func() tea.Msg {
		return keyCheckedMsg{value: value, err: check(ctx, value)}
	}
}

func (w *welcome) edited() {
	if w.problem != "" && w.provider().Key.Valid(strings.TrimSpace(w.field.text())) == nil {
		w.problem = ""
	}
}

func (w *welcome) checked(msg keyCheckedMsg) tea.Cmd {
	if w.step != stepKey || !w.checking {
		return nil
	}
	w.checking = false
	if errors.Is(msg.err, ErrKeyRejected) {
		w.problem = fmt.Sprintf(welcomeRefused, w.reveal(w.provider().Label))
		return nil
	}
	key := w.provider().Key
	if err := key.Save(msg.value); err != nil {
		w.problem = w.cfg.Sanitizer.Sanitize(err.Error())
		return nil
	}
	stored := "stored in " + w.reveal(key.Where)
	w.keyLine, w.keyNote = "works, "+stored, ""
	if msg.err != nil {
		w.keyLine = stored + ", not checked"
		w.keyNote = "Zest couldn't check it: " + w.cfg.Sanitizer.Sanitize(msg.err.Error())
	}
	return w.toModels()
}

func (w *welcome) toModels() tea.Cmd {
	if len(w.provider().Models) == 0 {
		return w.finish()
	}
	w.step = stepModel
	return nil
}

func (w *welcome) modelKey(k tea.KeyPressMsg) tea.Cmd {
	p := w.provider()
	switch k.Keystroke() {
	case "up":
		w.choice = (w.choice + len(p.Models) - 1) % len(p.Models)
	case "down":
		w.choice = (w.choice + 1) % len(p.Models)
	case "esc":
		w.step, w.problem = stepProvider, ""
		if w.keySaved() {
			w.step = stepKey
		}
	case "enter":
		picked := p.Models[w.choice]
		if picked.ID == p.Model && !w.switched {
			w.modelLine = w.reveal(picked.Name) + " (kept)"
			return w.finish()
		}
		return w.save(func(ctx context.Context) error { return w.cfg.SaveModel(ctx, picked.ID) }, func() tea.Cmd {
			w.modelLine = w.reveal(picked.Name)
			return w.finish()
		})
	default:
		if s := k.Keystroke(); len(s) == 1 && s[0] >= '1' && int(s[0]-'1') < len(p.Models) {
			w.choice = int(s[0] - '1')
		}
	}
	return nil
}

func (w *welcome) finish() tea.Cmd {
	w.step = stepDone
	return tea.Quit
}

func (w *welcome) reveal(text string) string {
	return w.cfg.Sanitizer.Reveal(text)
}

func (w *welcome) View() tea.View {
	var v tea.View
	if !w.haveSize || !w.haveProfile || !w.haveColors {
		return v
	}
	if w.stopped {
		return v
	}
	if w.narrowWidth > 0 {
		v.SetContent(fit(tooNarrow, w.narrowWidth))
		return v
	}
	lines := w.lines()
	over := max(len(lines)-max(w.height-1, 1), 0)
	v.SetContent(strings.Join(lines[over:], "\n"))
	return v
}

func (w *welcome) lines() []string {
	th := w.th
	lines := []string{spans(span{welcomeTitle, th.strong}), ""}
	switch w.step {
	case stepProvider:
		lines = append(lines, w.row(span{"? ", th.accent}, "Provider", w.listHint()))
		lines = append(lines, w.providerRows()...)
	case stepKey:
		lines = append(lines, w.providerRow())
		value := w.field.view(w.width-welcomeLabel-4, th.plain.Reverse(true))
		if w.checking {
			value = th.muted.Render(welcomeChecking)
		}
		lines = append(lines, w.row(span{"? ", th.accent}, "API key", value))
		key := w.provider().Key
		hint := fmt.Sprintf(welcomeKeyHint, w.reveal(w.provider().Label))
		if key.From != "" {
			hint = "Enter keeps the key from " + w.reveal(key.From) + "; type a new one to replace it."
		}
		lines = append(lines, w.indented(hint, th.muted)...)
	case stepModel:
		lines = append(lines, w.providerRow())
		lines = append(lines, w.keyRows()...)
		lines = append(lines, w.row(span{"? ", th.accent}, "Model", w.listHint()))
		lines = append(lines, w.modelRows()...)
	case stepDone:
		lines = append(lines, w.providerRow())
		lines = append(lines, w.keyRows()...)
		if w.modelLine != "" {
			lines = append(lines, w.row(span{"✓ ", th.success}, "Model", w.modelLine))
		}
		if defaults := w.provider().Defaults; defaults != "" {
			lines = append(lines, w.indented(defaults, th.muted)...)
		}
		if w.cfg.Closing != "" {
			lines = append(lines, w.indented(w.cfg.Closing, th.plain)...)
		}
		lines = append(lines, "")
	}
	if w.problem != "" && w.step != stepDone {
		lines = append(lines, problemRows(th, w.problem, w.width)...)
	}
	return lines
}

func (w *welcome) keyRows() []string {
	if w.keyNote == "" {
		return []string{w.row(span{"✓ ", w.th.success}, "API key", w.keyLine)}
	}
	return append([]string{w.row(span{glyphNotice + " ", w.th.warning.Bold(true)}, "API key", w.keyLine)}, w.indented(w.keyNote, w.th.warning)...)
}

func (w *welcome) providerRow() string {
	return w.row(span{"✓ ", w.th.success}, "Provider", w.providerLine)
}

func (w *welcome) row(mark span, label, value string) string {
	return fit(spans(mark, span{label + strings.Repeat(" ", welcomeLabel-len(label)+1), w.th.plain})+value, w.width)
}

func (w *welcome) indented(text string, style lipgloss.Style) []string {
	rows := wrapSpans([]span{{text, style}}, w.width-2)
	for i, row := range rows {
		rows[i] = "  " + row
	}
	return rows
}

func (w *welcome) providerRows() []string {
	choices := make([]settingChoice, 0, len(w.cfg.Providers))
	for _, p := range w.cfg.Providers {
		choices = append(choices, settingChoice{value: p.Name, cols: []string{w.reveal(p.Label)}})
	}
	return w.indentedChoices(choices, w.pick)
}

func (w *welcome) modelRows() []string {
	models := w.provider().Models
	choices := make([]settingChoice, 0, len(models))
	for i, c := range models {
		choices = append(choices, settingChoice{value: c.ID, cols: []string{strconv.Itoa(i+1) + " " + w.reveal(c.Name), w.reveal(c.About), w.reveal(c.Rates)}})
	}
	return w.indentedChoices(choices, w.choice)
}

func (w *welcome) indentedChoices(choices []settingChoice, pick int) []string {
	var out []string
	for _, row := range choiceRows(w.th, choices, pick, w.width-2) {
		for _, line := range row {
			out = append(out, "  "+line)
		}
	}
	return out
}
