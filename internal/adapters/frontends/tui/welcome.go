package tui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bezmoradi/zest/internal/core/contracts"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	welcomeTitle   = "Welcome to Zest"
	welcomeSaving  = "saving in the config file"
	welcomeKeyHint = "Paste your %s API key and press Enter; Ctrl+C exits without storing it."
	welcomeWay     = "How do you want to connect to %s?"
	blankTopRow    = "\r\n"
)

var ErrWelcomeStopped = errors.New("setup stopped: what it already wrote stays, and nothing more was written")

var welcomeListKeys = []string{keysPick, keysPickShort, "Enter"}

type ModelChoice struct {
	ID    string
	Name  string
	About string
	Free  bool
}

type WelcomeProvider struct {
	Name     string
	Label    string
	Key      ProviderKey
	SignIn   *SignIn
	Models   []ModelChoice
	Model    string
	Defaults string

	Problem    error
	ReadModels ReadModels
}

type welcomeModelsMsg struct {
	at     int
	models []ModelChoice
	err    error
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
	Server       ServerSetup
	Test         *OpenServer
	TestModel    string
	Closing      func() string
}

type welcomeStep int

const (
	stepProvider welcomeStep = iota
	stepWay
	stepSignIn
	stepKey
	stepModel
	stepServer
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
	closing       string
	field         *keyField
	server        *serverForm
	way           int
	signing       *signInRun
	account       *Account
	models        []ModelChoice
	modelsNote    string
	model         string
	saving        bool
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
	if len(cfg.Providers) == 0 && cfg.Test == nil {
		return nil, errors.New("tui: no providers to choose from")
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
	return key.Save != nil && key.Problem == nil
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
	if key.From == "" && key.Problem == nil {
		return "not needed"
	}
	if key.From == "" {
		return "none stored: " + w.outside().errorText(key.Problem)
	}
	return "kept, from " + w.outside().reveal(key.From)
}

func (w *welcome) Init() tea.Cmd {
	return tea.Sequence(tea.Raw(blankTopRow), tea.Batch(
		w.startTest(),
		tea.RequestBackgroundColor,
		tea.Tick(backgroundWait, func(time.Time) tea.Msg { return backgroundTimeout{} }),
	))
}

func (w *welcome) startTest() tea.Cmd {
	if w.cfg.Test == nil {
		return nil
	}
	var start tea.Cmd
	w.server, start = newModelTest(w.checks, w.cfg.Test, w.cfg.TestModel, w.outside())
	w.step = stepServer
	return start
}

func (w *welcome) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if w.saving && typedByUser(msg) {
		if k, ok := msg.(tea.KeyPressMsg); !ok || strokeOf(k) != "ctrl+c" {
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
		case stepServer:
			w.server.paste(msg.Content)
		}
	case welcomeSavedMsg:
		return w, w.saved(msg)
	case keyCheckedMsg:
		return w, w.checked(msg)
	case serverWorkMsg:
		if w.step == stepServer {
			return w, tea.Batch(w.server.take(msg), w.serverSettled())
		}
	case signInEventMsg:
		return w, w.signInEvent(msg)
	case welcomeModelsMsg:
		w.modelsRead(msg)
	}
	return w, nil
}

func (w *welcome) onKey(k tea.KeyPressMsg) tea.Cmd {
	if strokeOf(k) == "ctrl+c" {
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
	case stepServer:
		return tea.Batch(w.server.press(k), w.serverSettled())
	}
	return nil
}

func (w *welcome) serverSettled() tea.Cmd {
	f := w.server
	switch {
	case f.left && f.given:
		w.stopped = true
		return tea.Quit
	case f.left:
		w.server, w.step = nil, stepProvider
	case f.saved && f.given:
		w.serverChosen()
		return w.finish()
	case f.saved:
		f.saved = false
		return w.save(func(ctx context.Context) error { return w.cfg.SaveProvider(ctx, f.open.Name) }, func() tea.Cmd {
			w.serverChosen()
			return w.finish()
		})
	}
	return nil
}

func (w *welcome) serverChosen() {
	f := w.server
	w.providerLine, w.modelLine, w.keyLine = w.reveal(f.open.Name), w.reveal(f.model), ""
	if f.tested.Cost != "" {
		w.modelLine += ", the test message cost " + w.reveal(f.tested.Cost)
	}
}

func (w *welcome) providerKey(k tea.KeyPressMsg) tea.Cmd {
	n := len(w.cfg.Providers) + 1
	w.pick, _ = moved(strokeOf(k), w.pick, n)
	switch strokeOf(k) {
	case "enter":
		return w.chooseProvider()
	default:
		if s := strokeOf(k); len(s) == 1 && s[0] >= '1' && int(s[0]-'1') < n {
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
		w.problem, w.behind = w.outside().errorText(msg.err), nil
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
		return welcomeSaving
	}
	return firstFitting(welcomeListKeys, w.width-stepLabel-2)
}

func (w *welcome) chooseProvider() tea.Cmd {
	if w.pick == len(w.cfg.Providers) {
		w.problem = ""
		w.server, w.step = newServerForm(w.checks, w.cfg.Server, w.outside()), stepServer
		return nil
	}
	picked := w.cfg.Providers[w.pick]
	if picked.Problem != nil {
		w.problem = w.outside().errorText(picked.Problem)
		return nil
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
	w.field = newKeyField(w.provider().Label, w.provider().Key, w.outside())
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
	w.way, _ = moved(strokeOf(k), w.way, len(wayChoices(w.provider().SignIn, "", w.outside())))
	switch strokeOf(k) {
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
	w.signing, start = startSignIn(w.checks, w.provider().SignIn.Service, w.provider().SignIn.Run, w.outside())
	w.step = stepSignIn
	return start
}

func (w *welcome) signInKey(k tea.KeyPressMsg) tea.Cmd {
	if strokeOf(k) == "esc" {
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
		w.problem = w.outside().errorText(done.err)
		return nil
	}
	way := w.provider().SignIn
	way.Account, way.InUse = done.result.Account, true
	w.models, w.model = done.result.Models, done.result.Model
	w.account, w.keyNote = done.result.Account, w.outside().sanitize(done.result.Note)
	w.choice, w.switched = w.currentModel(), true
	return w.toModels()
}

func (w *welcome) keyKey(k tea.KeyPressMsg) tea.Cmd {
	stroke := strokeOf(k)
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
		w.keyNote = "Zest couldn't check it: " + w.outside().errorText(msg.err)
		return w.showModels()
	}
	return w.toModels()
}

func (w *welcome) showModels() tea.Cmd {
	if len(w.models) == 0 {
		return w.finish()
	}
	w.step, w.modelsNote = stepModel, ""
	return nil
}

func (w *welcome) toModels() tea.Cmd {
	read, at, ctx := w.provider().ReadModels, w.chosen, w.checks
	if len(w.models) == 0 || read == nil || w.account != nil {
		return w.showModels()
	}
	w.showModels()
	return func() tea.Msg {
		models, err := read(ctx)
		return welcomeModelsMsg{at: at, models: models, err: err}
	}
}

func (w *welcome) modelsRead(msg welcomeModelsMsg) {
	if w.step != stepModel || msg.at != w.chosen || w.account != nil {
		return
	}
	if msg.err != nil {
		w.modelsNote = fmt.Sprintf("%s's model list can't be read, so %s: %s", w.reveal(w.provider().Label), onlyKnownModels, w.outside().errorText(msg.err))
		return
	}
	w.models = slices.Clone(w.models)
	for _, c := range msg.models {
		if !slices.ContainsFunc(w.models, func(shown ModelChoice) bool { return shown.ID == c.ID }) {
			w.models = append(w.models, c)
		}
	}
}

func (w *welcome) modelKey(k tea.KeyPressMsg) tea.Cmd {
	w.choice, _ = moved(strokeOf(k), w.choice, len(w.models))
	switch strokeOf(k) {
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
		if s := strokeOf(k); len(s) == 1 && s[0] >= '1' && int(s[0]-'1') < len(w.models) {
			w.choice = int(s[0] - '1')
		}
	}
	return nil
}

func (w *welcome) finish() tea.Cmd {
	w.step, w.closing = stepDone, w.cfg.Closing()
	return tea.Quit
}

func (w *welcome) reveal(text string) string {
	return w.outside().reveal(text)
}

func (w *welcome) outside() outsideText {
	return outsideText{w.cfg.Sanitizer}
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
	v.SetContent(withoutSaidMarks(strings.Join(lines[over:], "\n")))
	return v
}

func (w *welcome) lines() []string {
	th := w.th
	lines := append(titleLines(th, w.width, welcomeTitle, ""), "")
	var problem []string
	if w.problem != "" && w.step != stepDone {
		problem = problemRows(th, w.problem, w.width)
	}
	list := func(choices []settingChoice, pick int) {
		lines = append(lines, w.indentedChoices(choices, pick, w.room()-len(lines)-len(problem))...)
	}
	switch w.step {
	case stepProvider:
		lines = append(lines, w.asks("Provider", w.listHint()))
		list(w.providerChoices(), w.pick)
	case stepWay:
		lines = append(lines, w.providerRow())
		lines = append(lines, w.asks("Connect", w.listHint()))
		lines = append(lines, underStep(w.th, w.width, value(screen.Plain, fmt.Sprintf(welcomeWay, w.reveal(w.provider().Label))))...)
		from := w.provider().Key.From
		if from != "" {
			from = "Set, from " + w.reveal(from)
		}
		list(wayChoices(w.provider().SignIn, from, w.outside()), w.way)
	case stepSignIn:
		lines = append(lines, w.providerRow())
		lines = append(lines, w.asks("Connect", w.signing.state()))
		lines = append(lines, w.signing.lines(th, w.width)...)
	case stepKey:
		lines = append(lines, w.providerRow())
		lines = append(lines, fit(spans(fieldMark(th), span{stepName("API key"), th.plain})+w.field.view(th, w.width-stepLabel-3), w.width))
		key := w.provider().Key
		hint := fmt.Sprintf(welcomeKeyHint, w.reveal(w.provider().Label))
		if key.From != "" {
			hint = "Enter keeps the key from " + w.reveal(key.From) + "; type a new one to replace it."
		}
		lines = append(lines, underStep(w.th, w.width, quiet(hint))...)
		if w.field.problem != "" {
			lines = append(lines, problemRows(th, w.field.problem, w.width)...)
		}
	case stepModel:
		lines = append(lines, w.providerRow())
		lines = append(lines, w.keyRows()...)
		lines = append(lines, w.asks("Model", w.listHint()))
		var note []string
		if w.modelsNote != "" {
			note = underStep(w.th, w.width, quiet(w.modelsNote))
		}
		lines = append(lines, note...)
		list(w.modelChoices(), w.choice)
	case stepServer:
		lines = append(lines, w.server.lines(th, w.width, w.room()-len(lines)-len(problem))...)
	case stepDone:
		lines = append(lines, w.providerRow())
		if w.keyLine != "" || w.account != nil {
			lines = append(lines, w.keyRows()...)
		}
		if w.modelLine != "" {
			lines = append(lines, w.settled("Model", w.modelLine))
		}
		if w.server == nil && w.provider().Defaults != "" {
			lines = append(lines, underStep(w.th, w.width, quiet(w.provider().Defaults))...)
		}
		if w.closing != "" {
			lines = append(lines, underStep(w.th, w.width, value(screen.Plain, w.closing))...)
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
		rows := []string{w.settled("Connect", w.reveal(w.provider().SignIn.Service)+separator+w.reveal(w.account.shown()))}
		if w.keyNote != "" {
			rows = append(rows, underStep(w.th, w.width, quiet(w.keyNote))...)
		}
		return rows
	}
	if w.keyNote == "" {
		return []string{w.settled("API key", w.keyLine)}
	}
	return append([]string{stepRow(w.th, w.width, screen.Record{Warns: true, Name: "API key", Text: []screen.Value{exactly(screen.Plain, w.keyLine)}})}, underStep(w.th, w.width, value(screen.Warning, w.keyNote))...)
}

func (w *welcome) providerRow() string {
	return w.settled("Provider", w.providerLine)
}

func (w *welcome) asks(name, keys string) string {
	return stepRow(w.th, w.width, screen.Record{State: screen.Asked, Name: name, Text: []screen.Value{exactly(screen.Muted, keys)}})
}

func (w *welcome) settled(name, text string) string {
	return stepRow(w.th, w.width, screen.Record{State: screen.Ended, Name: name, Text: []screen.Value{exactly(screen.Plain, text)}})
}

func (w *welcome) providerChoices() []settingChoice {
	choices := make([]settingChoice, 0, len(w.cfg.Providers))
	for _, p := range w.cfg.Providers {
		choices = append(choices, choiceOf(p.Name, w.reveal(p.Label)))
	}
	return append(choices, choiceOf(serverRowValue, serverRowName, serverRowAbout))
}

func (w *welcome) modelChoices() []settingChoice {
	choices := make([]settingChoice, 0, len(w.models))
	for i, c := range w.models {
		choices = append(choices, choiceOf(c.ID, strconv.Itoa(i+1)+" "+w.reveal(c.Name), w.reveal(c.About)).free(c.Free))
	}
	return choices
}

func (w *welcome) indentedChoices(choices []settingChoice, pick, room int) []string {
	l := choiceList(w.th, w.width, choices, pick)
	l.top = w.top
	shown := l.lines(room)
	w.top = l.top
	return shown
}
