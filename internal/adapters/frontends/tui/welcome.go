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
	welcomeKeyHint = "Paste your Anthropic API key and press Return/Enter; Ctrl+C quits without saving."
	welcomeLabel   = 7
	welcomeKeyMax  = 4096
)

var ErrWelcomeStopped = errors.New("setup stopped: what it already wrote stays, and nothing more was written")

type ModelChoice struct {
	ID    string
	Name  string
	About string
	Rates string
}

type WelcomeKey struct {
	From    string
	Problem string
	Save    func(value string) (string, error)
}

type WelcomeConfig struct {
	In        *os.File
	Out       *os.File
	Sanitizer contracts.Sanitizer
	Theme     Theme
	Key       WelcomeKey
	Models    []ModelChoice
	Model     string
	SaveModel func(id string) (string, error)
	Defaults  string
	Closing   string
}

type welcomeStep int

const (
	stepKey welcomeStep = iota
	stepModel
	stepDone
)

type welcome struct {
	cfg         WelcomeConfig
	step        welcomeStep
	field       lineField
	keyLine     string
	modelLine   string
	problem     string
	choice      int
	stopped     bool
	err         error
	width       int
	haveSize    bool
	haveProfile bool
	haveColors  bool
	dark        bool
	convert     func(color.Color) color.Color
	th          theme
}

func Welcome(ctx context.Context, cfg WelcomeConfig) error {
	if cfg.Sanitizer == nil {
		return errors.New("tui: no sanitizer")
	}
	if cfg.Theme.name == "" {
		cfg.Theme = DefaultTheme()
	}
	w := &welcome{cfg: cfg, width: 80, dark: true, convert: func(c color.Color) color.Color { return c }}
	w.th = newTheme(cfg.Theme, w.dark, w.convert)
	w.field = lineField{hidden: true, limit: welcomeKeyMax}
	w.choice = w.currentModel()
	if cfg.Key.Save == nil || cfg.Key.Problem != "" {
		w.keyLine = w.keptKey()
		w.step = stepModel
	}
	opts := []tea.ProgramOption{tea.WithoutSignalHandler()}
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
	close(watchDone)
	switch {
	case runErr != nil:
		return fmt.Errorf("the welcome screen: %w", runErr)
	case w.err != nil:
		return w.err
	case w.stopped:
		return ErrWelcomeStopped
	}
	return nil
}

func (w *welcome) currentModel() int {
	for i, c := range w.cfg.Models {
		if c.ID == w.cfg.Model {
			return i
		}
	}
	return 0
}

func (w *welcome) keptKey() string {
	if w.cfg.Key.From == "" {
		return "none stored: " + w.cfg.Sanitizer.Sanitize(w.cfg.Key.Problem)
	}
	return "kept, from " + w.cfg.Sanitizer.Reveal(w.cfg.Key.From)
}

func (w *welcome) Init() tea.Cmd {
	return tea.Batch(
		tea.RequestBackgroundColor,
		tea.Tick(backgroundWait, func(time.Time) tea.Msg { return backgroundTimeout{} }),
	)
}

func (w *welcome) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		w.width = max(msg.Width, 20)
		w.haveSize = true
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
		if w.step == stepKey {
			w.field.insert(msg.Content)
		}
	}
	return w, nil
}

func (w *welcome) onKey(k tea.KeyPressMsg) tea.Cmd {
	if k.Keystroke() == "ctrl+c" {
		w.stopped = true
		return tea.Quit
	}
	switch w.step {
	case stepKey:
		return w.keyKey(k)
	case stepModel:
		return w.modelKey(k)
	}
	return nil
}

func (w *welcome) keyKey(k tea.KeyPressMsg) tea.Cmd {
	if k.Keystroke() != "enter" {
		w.field.key(k)
		return nil
	}
	value := strings.TrimSpace(w.field.text())
	w.field.set("")
	if value == "" && w.cfg.Key.From != "" {
		w.keyLine = w.keptKey()
		w.problem = ""
		return w.toModels()
	}
	if value == "" {
		w.problem = "paste your API key first"
		return nil
	}
	where, err := w.cfg.Key.Save(value)
	if err != nil {
		w.problem = w.cfg.Sanitizer.Sanitize(err.Error())
		return nil
	}
	w.problem = ""
	w.keyLine = "stored in " + w.cfg.Sanitizer.Reveal(where)
	return w.toModels()
}

func (w *welcome) toModels() tea.Cmd {
	if len(w.cfg.Models) == 0 {
		return w.finish()
	}
	w.step = stepModel
	return nil
}

func (w *welcome) modelKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.Keystroke() {
	case "up":
		w.choice = (w.choice + len(w.cfg.Models) - 1) % len(w.cfg.Models)
	case "down":
		w.choice = (w.choice + 1) % len(w.cfg.Models)
	case "esc":
		if w.cfg.Key.Save != nil && w.cfg.Key.Problem == "" {
			w.step = stepKey
			w.problem = ""
		}
	case "enter":
		picked := w.cfg.Models[w.choice]
		if picked.ID == w.cfg.Model {
			w.modelLine = w.reveal(picked.Name) + " (kept)"
			return w.finish()
		}
		if _, err := w.cfg.SaveModel(picked.ID); err != nil {
			w.problem = w.cfg.Sanitizer.Sanitize(err.Error())
			return nil
		}
		w.problem = ""
		w.modelLine = w.reveal(picked.Name)
		return w.finish()
	default:
		if s := k.Keystroke(); len(s) == 1 && s[0] >= '1' && int(s[0]-'1') < len(w.cfg.Models) {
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
	v.SetContent(strings.Join(w.lines(), "\n"))
	return v
}

func (w *welcome) lines() []string {
	th := w.th
	lines := []string{spans(span{welcomeTitle, th.strong}), ""}
	switch w.step {
	case stepKey:
		lines = append(lines, w.row(span{"? ", th.accent}, "API key", w.field.view(w.width-welcomeLabel-5, th.plain.Reverse(true))))
		hint := welcomeKeyHint
		if w.cfg.Key.From != "" {
			hint = "Return/Enter keeps the key from " + w.reveal(w.cfg.Key.From) + "; type a new one to replace it."
		}
		lines = append(lines, w.indented(hint, th.muted))
	case stepModel:
		lines = append(lines, w.row(span{"✓ ", th.success}, "API key", w.keyLine))
		lines = append(lines, w.row(span{"? ", th.accent}, "Model", th.muted.Render("↑↓ to move, Return/Enter to choose")))
		lines = append(lines, w.modelRows()...)
	case stepDone:
		lines = append(lines, w.row(span{"✓ ", th.success}, "API key", w.keyLine))
		if w.modelLine != "" {
			lines = append(lines, w.row(span{"✓ ", th.success}, "Model", w.modelLine))
		}
		if w.cfg.Defaults != "" {
			lines = append(lines, w.indented(w.cfg.Defaults, th.muted))
		}
		if w.cfg.Closing != "" {
			lines = append(lines, w.indented(w.cfg.Closing, th.plain))
		}
		lines = append(lines, "")
	}
	if w.problem != "" && w.step != stepDone {
		lines = append(lines, spans(span{glyphError + " ", th.danger.Bold(true)}, span{fit(w.problem, w.width-2), th.danger}))
	}
	return lines
}

func (w *welcome) row(mark span, label, value string) string {
	return fit(spans(mark, span{label + strings.Repeat(" ", welcomeLabel-len(label)+2), w.th.plain})+value, w.width)
}

func (w *welcome) indented(text string, style lipgloss.Style) string {
	return "  " + style.Render(fit(text, w.width-2))
}

func (w *welcome) modelRows() []string {
	choices := make([]settingChoice, 0, len(w.cfg.Models))
	for i, c := range w.cfg.Models {
		choices = append(choices, settingChoice{value: c.ID, cols: []string{strconv.Itoa(i+1) + " " + w.reveal(c.Name), w.reveal(c.About), w.reveal(c.Rates)}})
	}
	rows := choiceRows(w.th, choices, w.choice, w.width-2)
	for i, r := range rows {
		rows[i] = "  " + r
	}
	return rows
}
