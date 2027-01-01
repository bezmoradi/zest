package tui

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	serverRowName    = "Other server"
	serverRowAbout   = "(Ollama, OpenRouter, LM Studio and more)"
	serverRowValue   = "+"
	serverAddressEg  = "http://localhost:11434"
	serverNameEg     = "a name you choose, such as my-server"
	serverKeyEg      = "stays empty when the server needs none"
	serverLists      = "reading the server's model list"
	serverTests      = "sending %s one short test message with one tool"
	serverNoList     = "The server gives no list of models, so type the name of one"
	serverUnmatched  = "No model on the list matches; Enter tries `%s` by that name"
	serverSizeNote   = "The server doesn't say how much %s can see at once. Its settings or the model's page name the context size in tokens, such as 32768."
	serverSizeTyped  = "This size of %s stands in the config file, and it counts even when the server names another."
	serverSizeKeys   = "the context size in tokens" + separator + keysSaveBack
	serverAgain      = keysEnterTo + "try again" + separator + keysBack
	serverModelMax   = 256
	serverAddressMax = 2048
	serverSizeMax    = 20
)

type ServerSetup struct {
	NameProblem func(name string) error
	KeyProblem  func(value string) error
	Open        func(ctx context.Context, name, address, key string) (*OpenServer, error)
}

type OpenServer struct {
	Name   string
	Models []ModelChoice
	Test   func(ctx context.Context, model string) (ServerTested, error)
	Save   func(ctx context.Context, model string, window int64) error
}

type SizeQuestion struct {
	Server   string
	Typed    int64
	Unsolved string
	Save     func(ctx context.Context, model string, window int64) error
}

type UntestedModelError struct {
	Model string
}

func (e *UntestedModelError) Error() string {
	return e.Model + " was never tested"
}

type ServerTested struct {
	Window int64
	Cost   string
}

type serverStep int

const (
	serverFields serverStep = iota
	serverModel
	serverRefused
	serverSize
)

const (
	serverName = iota
	serverAddress
	serverKey
)

type serverForm struct {
	ctx      context.Context
	setup    ServerSetup
	clean    outsideText
	step     serverStep
	given    bool
	fields   []*formField
	at       int
	open     *OpenServer
	find     *choiceFilter
	shown    []settingChoice
	pick     int
	top      int
	model    string
	size     lineField
	sizeNote string
	tested   ServerTested

	busy    string
	stop    context.CancelFunc
	work    int
	problem string
	left    bool
	saved   bool
}

type serverWorkMsg struct {
	form *serverForm
	work int
	then func() tea.Cmd
}

func newServerForm(ctx context.Context, setup ServerSetup, clean outsideText) *serverForm {
	return &serverForm{ctx: ctx, setup: setup, clean: clean, fields: []*formField{
		{label: "Name", example: serverNameEg, limit: conversation.LongestServerName + 1},
		{label: "Address", example: serverAddressEg, limit: serverAddressMax},
		{label: "API key", example: serverKeyEg, hidden: true, limit: math.MaxInt},
	}}
}

func newModelTest(ctx context.Context, open *OpenServer, model string, clean outsideText) (*serverForm, tea.Cmd) {
	f := &serverForm{ctx: ctx, clean: clean, open: open, given: true, step: serverRefused, model: model}
	return f, f.test(model)
}

func newSizeForm(ctx context.Context, asked *SizeQuestion, model string, clean outsideText) *serverForm {
	open := &OpenServer{Name: asked.Server, Save: asked.Save}
	f := &serverForm{ctx: ctx, clean: clean, open: open, given: true, step: serverSize, sizeNote: serverSizeNote, model: model, size: lineField{limit: serverSizeMax}}
	if asked.Typed > 0 {
		f.sizeNote = serverSizeTyped
		f.size.set(strconv.FormatInt(asked.Typed, 10))
	}
	return f
}

func (f *serverForm) value(field int) string {
	return strings.TrimSpace(f.fields[field].text())
}

func (f *serverForm) fieldProblem(field int) error {
	switch field {
	case serverName:
		return f.setup.NameProblem(f.value(serverName))
	case serverAddress:
		_, err := conversation.ServerAddresses(f.value(serverAddress))
		return err
	}
	if f.value(serverKey) == "" {
		return nil
	}
	return f.setup.KeyProblem(f.value(serverKey))
}

func (f *serverForm) doing(what string, work func(ctx context.Context) (then func() tea.Cmd)) tea.Cmd {
	ctx, stop := context.WithCancel(f.ctx)
	f.work++
	f.busy, f.stop, f.problem = what, stop, ""
	now := f.work
	return func() tea.Msg {
		defer stop()
		return serverWorkMsg{form: f, work: now, then: work(ctx)}
	}
}

func (f *serverForm) take(msg serverWorkMsg) tea.Cmd {
	if msg.form != f || msg.work != f.work || f.busy == "" {
		return nil
	}
	f.busy = ""
	return msg.then()
}

func (f *serverForm) halt() {
	f.stop()
	f.busy = ""
	f.work++
}

func (f *serverForm) fails(err error) func() tea.Cmd {
	return func() tea.Cmd {
		f.problem = f.clean.errorText(err)
		return nil
	}
}

func (f *serverForm) paste(text string) {
	if f.busy != "" {
		return
	}
	f.edit(func(line *lineField) { line.insert(text) })
}

func (f *serverForm) edit(change func(line *lineField)) {
	f.problem = ""
	switch f.step {
	case serverFields:
		change(&f.fields[f.at].lineField)
	case serverModel:
		change(&f.find.field)
		f.shown, f.pick, f.top = f.find.matching(), 0, 0
	case serverSize:
		change(&f.size)
	}
}

func (f *serverForm) press(k tea.KeyPressMsg) tea.Cmd {
	stroke := strokeOf(k)
	leaves := stroke == "esc" || stroke == "ctrl+c"
	switch {
	case f.busy != "" && leaves:
		f.halt()
		return nil
	case f.busy != "":
		return nil
	case leaves:
		f.back()
		return nil
	case stroke == "enter":
		return f.enter()
	}
	if f.moves(stroke) {
		return nil
	}
	f.edit(func(line *lineField) { line.key(k) })
	return nil
}

func (f *serverForm) moves(stroke string) (moves bool) {
	switch f.step {
	case serverFields:
		f.at, moves = moved(stroke, f.at, len(f.fields))
	case serverModel:
		f.pick, moves = moved(stroke, f.pick, len(f.shown))
	}
	return moves
}

func (f *serverForm) back() {
	f.problem = ""
	switch {
	case f.step == serverFields, f.given:
		f.left = true
	case f.step == serverModel && f.find.typed():
		f.edit(func(line *lineField) { line.set("") })
	case f.step == serverModel:
		f.step = serverFields
	default:
		f.step = serverModel
	}
}

func (f *serverForm) enter() tea.Cmd {
	switch f.step {
	case serverFields:
		return f.nextField()
	case serverModel:
		return f.chosen()
	case serverRefused:
		return f.test(f.model)
	}
	window, err := conversation.ContextSize(f.size.text())
	if err != nil {
		return f.fails(err)()
	}
	return f.save(window)
}

func (f *serverForm) nextField() tea.Cmd {
	for field := range f.fields[:f.at+1] {
		if err := f.fieldProblem(field); err != nil {
			f.at = field
			return f.fails(err)()
		}
	}
	if f.at < serverKey {
		f.at++
		f.problem = ""
		return nil
	}
	name, address, key := f.value(serverName), f.value(serverAddress), f.value(serverKey)
	return f.doing(serverLists, func(ctx context.Context) func() tea.Cmd {
		open, err := f.setup.Open(ctx, name, address, key)
		if err != nil {
			return f.fails(err)
		}
		return func() tea.Cmd {
			f.opened(open)
			return nil
		}
	})
}

func (f *serverForm) opened(open *OpenServer) {
	f.open, f.step = open, serverModel
	every := make([]settingChoice, 0, len(open.Models))
	for _, c := range open.Models {
		every = append(every, modelRow(f.clean.reveal, c))
	}
	f.find = filterOf(every)
	f.find.field.limit = serverModelMax
	f.shown, f.pick, f.top = every, 0, 0
}

func (f *serverForm) chosen() tea.Cmd {
	model := strings.TrimSpace(f.find.field.text())
	if len(f.shown) > 0 {
		model = f.shown[f.pick].value
	}
	if model == "" {
		f.problem = "type the name of a model first"
		return nil
	}
	return f.test(model)
}

func (f *serverForm) test(model string) tea.Cmd {
	f.model = model
	test := f.open.Test
	return f.doing(fmt.Sprintf(serverTests, f.clean.reveal(model)), func(ctx context.Context) func() tea.Cmd {
		tested, err := test(ctx, model)
		if err != nil {
			return f.fails(err)
		}
		return func() tea.Cmd {
			f.tested = tested
			if tested.Window == 0 {
				f.step, f.sizeNote, f.size = serverSize, serverSizeNote, lineField{limit: serverSizeMax}
				return nil
			}
			return f.save(0)
		}
	})
}

func (f *serverForm) save(window int64) tea.Cmd {
	model, save := f.model, f.open.Save
	return f.doing(keysSavingNow, func(ctx context.Context) func() tea.Cmd {
		if err := save(ctx, model, window); err != nil {
			return f.fails(err)
		}
		return func() tea.Cmd {
			f.saved = true
			return nil
		}
	})
}

func (f *serverForm) title() string {
	if f.open == nil {
		return serverRowName
	}
	return f.clean.reveal(f.open.Name)
}

func (f *serverForm) lines(th theme, width, room int) []string {
	var problem []string
	if f.problem != "" {
		problem = problemRows(th, f.problem, width)
	}
	return append(f.body(th, width, room-len(problem)), problem...)
}

func (f *serverForm) keys(usual string) string {
	if f.busy != "" {
		return f.busy + separator + keysStop
	}
	return usual
}

func (f *serverForm) body(th theme, width, room int) []string {
	switch f.step {
	case serverFields:
		head := titleLines(th, width, f.title(), f.keys(keysGoOn+separator+keysMove+separator+keysBack))
		return append(head, formLines(th, width, f.fields, f.at)...)
	case serverRefused:
		return titleLines(th, width, f.title(), f.keys(serverAgain))
	case serverSize:
		head := titleLines(th, width, f.title(), f.keys(serverSizeKeys))
		head = append(head, f.size.line(th, width))
		return append(head, noteLines(th, width, fmt.Sprintf(f.sizeNote, f.clean.reveal(f.model)))...)
	}
	if len(f.find.every) == 0 {
		head := titleLines(th, width, f.title(), f.keys("the model's name"+separator+keysNextBack))
		head = append(head, f.find.field.line(th, width))
		return append(head, noteLines(th, width, serverNoList)...)
	}
	return f.modelLines(th, width, room)
}

func (f *serverForm) modelLines(th theme, width, room int) []string {
	keys := f.keys(f.find.count(len(f.shown)) + separator + keysChoose + separator + keysBack)
	if f.busy != "" {
		return titleLines(th.aboveList(), width, f.title(), keys)
	}
	head := filterTitle(th.aboveList(), width, f.title(), &f.find.field, keys)
	if len(f.shown) == 0 {
		typed := asSaid(f.clean.reveal(strings.TrimSpace(f.find.field.text())))
		return append(head, noteLines(th, width, fmt.Sprintf(serverUnmatched, typed))...)
	}
	models := choiceList(th, width, f.shown, f.pick)
	models.top = f.top
	drawn := models.lines(max(room-len(head), fewestRows))
	f.top = models.top
	return append(head, drawn...)
}
