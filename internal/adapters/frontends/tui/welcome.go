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
	welcomeTitle   = "Welcome to Zest"
	welcomeSaving  = "saving in the config file"
	welcomeLoading = "listing the installed models"
	welcomeKeyHint = "Paste your %s API key and press Enter; Ctrl+C quits without storing it."
	welcomeWay     = "How do you want to connect to %s?"
	welcomeLabel   = 8
	blankTopRow    = "\r\n"
)

var ErrWelcomeStopped = errors.New("setup stopped: what it already wrote stays, and nothing more was written")

var welcomeListKeys = []string{"↑↓ to move · Enter to choose", "↑↓ · Enter", "Enter"}

type ModelChoice struct {
	ID    string
	Name  string
	About string
}

type WelcomeProvider struct {
	Name     string
	Label    string
	Key      ProviderKey
	SignIn   *SignIn
	Models   []ModelChoice
	Model    string
	Defaults string

	LoadModels func(ctx context.Context) ([]ModelChoice, error)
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
	stepWay
	stepSignIn
	stepKey
	stepModel
	stepDone
)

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
	field         *keyField
	way           int
	signing       *signInRun
	account       *Account
	models        []ModelChoice
	model         string
	saving        bool
	working       string
	behind        []tea.Msg
	keyLine       string
	keyNote       string
	modelLine     string
	problem       string
	choice        int
	top           int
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
	for i, c := range w.models {
		if c.ID == w.model {
			return i
		}
	}
	return 0
}

func (w *welcome) keptKey() string {
	key := w.provider().Key
	if key.From == "" && key.Problem == "" {
		return "not needed"
	}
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
		switch w.step {
		case stepKey:
			w.field.paste(msg.Content)
		case stepSignIn:
			w.signing.paste(msg.Content)
		}
	case welcomeSavedMsg:
		return w, w.saved(msg)
	case keyCheckedMsg:
		return w, w.checked(msg)
	case signInEventMsg:
		return w, w.signInEvent(msg)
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
	case stepWay:
		return w.wayKey(k)
	case stepSignIn:
		return w.signInKey(k)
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
	w.saving, w.problem, w.working = true, "", welcomeSaving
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
		return w.th.muted.Render(w.working)
	}
	return w.th.muted.Render(firstFitting(welcomeListKeys, w.width-welcomeLabel-3))
}

func (w *welcome) chooseProvider() tea.Cmd {
	picked, at := w.cfg.Providers[w.pick], w.pick
	if picked.LoadModels != nil {
		var models []ModelChoice
		load := w.save(func(ctx context.Context) (err error) {
			models, err = picked.LoadModels(ctx)
			return err
		}, func() tea.Cmd {
			w.cfg.Providers[at].Models, w.cfg.Providers[at].LoadModels = models, nil
			return w.chooseProvider()
		})
		w.working = welcomeLoading
		return load
	}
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
	w.keyLine, w.keyNote, w.account = "", "", nil
	w.field = newKeyField(w.provider().Label, w.provider().Key, w.cfg.Sanitizer)
	w.keyModels()
	if way := w.provider().SignIn; way != nil {
		w.step, w.way = stepWay, 0
		if !way.InUse && w.provider().Key.From != "" {
			w.way = 1
		}
		return nil
	}
	return w.toKey()
}

func (w *welcome) keyModels() {
	w.models, w.model = w.provider().Models, w.provider().Model
	w.choice = w.currentModel()
}

func (w *welcome) toKey() tea.Cmd {
	w.account, w.keyNote = nil, ""
	w.keyModels()
	if !w.keySaved() {
		w.keyLine = w.keptKey()
		return w.toModels()
	}
	w.step = stepKey
	return nil
}

func (w *welcome) wayKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.Keystroke() {
	case "up", "down":
		w.way = 1 - w.way
	case "1":
		w.way = 0
	case "2":
		w.way = 1
	case "esc":
		w.step, w.problem = stepProvider, ""
	case "enter":
		w.problem = ""
		if w.way == 1 {
			return w.toKey()
		}
		return w.signIn()
	}
	return nil
}

func (w *welcome) signIn() tea.Cmd {
	var start tea.Cmd
	w.signing, start = startSignIn(w.checks, w.provider().SignIn.Service, w.provider().SignIn.Run, w.cfg.Sanitizer)
	w.step = stepSignIn
	return start
}

func (w *welcome) signInKey(k tea.KeyPressMsg) tea.Cmd {
	if k.Keystroke() == "esc" {
		w.signing.stop()
		w.step = stepWay
		return nil
	}
	return w.signing.press(k)
}

func (w *welcome) signInEvent(msg signInEventMsg) tea.Cmd {
	done, next := msg.run.take(msg.event)
	if done == nil {
		return next
	}
	if w.step != stepSignIn || msg.run != w.signing {
		return nil
	}
	w.step = stepWay
	if done.err != nil {
		w.problem = w.cfg.Sanitizer.Sanitize(done.err.Error())
		return nil
	}
	if done.result.Key != "" {
		w.step = stepKey
		return w.field.check(w.checks, done.result.Key)
	}
	way := w.provider().SignIn
	way.Account, way.InUse = done.result.Account, true
	w.models, w.model = done.result.Models, done.result.Model
	w.account, w.keyNote = done.result.Account, w.cfg.Sanitizer.Sanitize(done.result.Note)
	w.choice, w.switched = w.currentModel(), true
	return w.toModels()
}

func (w *welcome) keyKey(k tea.KeyPressMsg) tea.Cmd {
	stroke := k.Keystroke()
	switch {
	case w.field.checking:
	case stroke == "esc":
		w.step = stepProvider
		if w.provider().SignIn != nil {
			w.step = stepWay
		}
	case stroke != "enter":
		w.field.press(k)
	case w.field.blank() && w.provider().Key.From != "":
		w.keyLine, w.keyNote = w.keptKey(), ""
		w.field.line.set("")
		w.field.problem = ""
		if way := w.provider().SignIn; way != nil {
			return w.save(func(ctx context.Context) error {
				_, err := way.UseKey(ctx)
				return err
			}, w.toModels)
		}
		return w.toModels()
	default:
		return w.field.submit(w.checks)
	}
	return nil
}

func (w *welcome) checked(msg keyCheckedMsg) tea.Cmd {
	if w.step != stepKey || !w.field.passed(msg) {
		return nil
	}
	key := w.provider().Key
	if err := key.Save(w.checks, msg.value); err != nil {
		w.field.fail(err)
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
	if len(w.models) == 0 {
		return w.finish()
	}
	w.step = stepModel
	return nil
}

func (w *welcome) modelKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.Keystroke() {
	case "up":
		w.choice = (w.choice + len(w.models) - 1) % len(w.models)
	case "down":
		w.choice = (w.choice + 1) % len(w.models)
	case "esc":
		w.step, w.problem = stepProvider, ""
		switch {
		case w.provider().SignIn != nil:
			w.step = stepWay
		case w.keySaved():
			w.step = stepKey
		}
	case "enter":
		picked := w.models[w.choice]
		if picked.ID == w.model && !w.switched {
			w.modelLine = w.reveal(picked.Name) + " (kept)"
			return w.finish()
		}
		return w.save(func(ctx context.Context) error { return w.cfg.SaveModel(ctx, picked.ID) }, func() tea.Cmd {
			w.modelLine = w.reveal(picked.Name)
			return w.finish()
		})
	default:
		if s := k.Keystroke(); len(s) == 1 && s[0] >= '1' && int(s[0]-'1') < len(w.models) {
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
	over := max(len(lines)-w.room(), 0)
	v.SetContent(strings.Join(lines[over:], "\n"))
	return v
}

func (w *welcome) lines() []string {
	th := w.th
	lines := []string{spans(span{sideMargin, th.plain}, span{welcomeTitle, th.strong}), ""}
	var problem []string
	if w.problem != "" && w.step != stepDone {
		problem = problemRows(th, w.problem, w.width)
	}
	list := func(choices []settingChoice, pick int) {
		lines = append(lines, w.indentedChoices(choices, pick, w.room()-len(lines)-len(problem))...)
	}
	switch w.step {
	case stepProvider:
		lines = append(lines, w.row(span{"? ", th.accent}, "Provider", w.listHint()))
		list(w.providerChoices(), w.pick)
	case stepWay:
		lines = append(lines, w.providerRow())
		lines = append(lines, w.row(span{"? ", th.accent}, "Connect", w.listHint()))
		lines = append(lines, w.indented(fmt.Sprintf(welcomeWay, w.reveal(w.provider().Label)), th.plain)...)
		from := w.provider().Key.From
		if from != "" {
			from = "Set, from " + w.reveal(from)
		}
		list(wayChoices(w.provider().SignIn, from, w.cfg.Sanitizer), w.way)
	case stepSignIn:
		lines = append(lines, w.providerRow())
		lines = append(lines, w.row(span{"? ", th.accent}, "Connect", th.muted.Render(w.signing.state())))
		lines = append(lines, w.signing.lines(th, w.width)...)
	case stepKey:
		lines = append(lines, w.providerRow())
		lines = append(lines, w.row(span{"? ", th.accent}, "API key", w.field.view(th, w.width-welcomeLabel-4)))
		key := w.provider().Key
		hint := fmt.Sprintf(welcomeKeyHint, w.reveal(w.provider().Label))
		if key.From != "" {
			hint = "Enter keeps the key from " + w.reveal(key.From) + "; type a new one to replace it."
		}
		lines = append(lines, w.indented(hint, th.muted)...)
		if w.field.problem != "" {
			lines = append(lines, problemRows(th, w.field.problem, w.width)...)
		}
	case stepModel:
		lines = append(lines, w.providerRow())
		lines = append(lines, w.keyRows()...)
		lines = append(lines, w.row(span{"? ", th.accent}, "Model", w.listHint()))
		list(w.modelChoices(), w.choice)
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
	return append(lines, problem...)
}

func (w *welcome) room() int {
	return max(w.height-1, 1)
}

func (w *welcome) keyRows() []string {
	if w.account != nil {
		rows := []string{w.row(span{"✓ ", w.th.success}, "Connect", w.reveal(w.provider().SignIn.Service)+separator+w.reveal(w.account.shown()))}
		if w.keyNote != "" {
			rows = append(rows, w.indented(w.keyNote, w.th.muted)...)
		}
		return rows
	}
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

func (w *welcome) providerChoices() []settingChoice {
	choices := make([]settingChoice, 0, len(w.cfg.Providers))
	for _, p := range w.cfg.Providers {
		choices = append(choices, settingChoice{value: p.Name, cols: []string{w.reveal(p.Label)}})
	}
	return choices
}

func (w *welcome) modelChoices() []settingChoice {
	choices := make([]settingChoice, 0, len(w.models))
	for i, c := range w.models {
		choices = append(choices, settingChoice{value: c.ID, cols: []string{strconv.Itoa(i+1) + " " + w.reveal(c.Name), w.reveal(c.About)}})
	}
	return choices
}

func (w *welcome) indentedChoices(choices []settingChoice, pick, room int) []string {
	shown, hidden, top := choiceRows(w.th, choices, pick, w.width-2).marked(pick, w.top, room)
	w.top = top
	shown = append(shown, hidden.lines(w.th, w.width-2)...)
	for i, line := range shown {
		shown[i] = "  " + line
	}
	return shown
}
