package tui

import (
	"context"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	keyGuard        = 400 * time.Millisecond
	typedFlush      = 8 * time.Millisecond
	largePasteBytes = 1 << 20
	minWidth        = 20
	cantSuspend     = " can't suspend Zest here: "
	tooNarrow       = sideMargin + "too narrow: widen the window"
	quitWindow      = 2 * time.Second
	hintDuration    = 4 * time.Second
	frameInterval   = 150 * time.Millisecond
	liveRedraw      = 50 * time.Millisecond
	backgroundWait  = 250 * time.Millisecond
	inputMaxHeight  = 8
	inputMaxLines   = 10_000
)

type (
	runDoneMsg     struct{ end agentdomain.RunEnd }
	compactDoneMsg struct{ end agentdomain.RunEnd }
	sessionMsg     struct {
		open    *openingSession
		session Session
		err     error
	}
	printedMsg        struct{}
	resizedMsg        struct{ gen int }
	frameMsg          struct{ gen int }
	backgroundTimeout struct{}
	repaintMsg        struct{ id uint64 }
	hintMsg           struct{ gen int }
	typedMsg          struct{}
	contextDoneMsg    struct{}
	suspendMsg        struct{}
	resumedMsg        struct{ err error }
	graceMsg          struct{}
)

type activeRun struct {
	cancel   context.CancelFunc
	done     chan struct{}
	started  time.Time
	stopping bool
	stopped  time.Time
	label    string
	hooks    []agentdomain.Hook
	waiting  agentdomain.RetryWait
	reading  agentdomain.Reading
	helpers  int

	awaitsSnapshot bool

	startSpent conversation.Spent
	lastNews   time.Time
}

type promptKind int

const (
	promptApproval promptKind = iota
	promptRecovery
	promptLeftovers
	promptLeave
	promptQuestion
)

type pendingApproval struct {
	kind      promptKind
	id        uint64
	req       permission.ApprovalRequest
	reply     chan<- permission.Answer
	call      session.RunningCall
	choose    chan<- session.RecoveryChoice
	quiet     time.Time
	viewed    time.Time
	held      *tea.KeyPressMsg
	heldDoes  string
	stray     string
	texting   bool
	draft     bool
	sent      bool
	scroll    int
	scrolled  bool
	always    *alwaysChoice
	session   bool
	batch     bool
	repaint   bool
	told      bool
	touched   bool
	leftovers []session.Leftover
	leave     leaving
	question  agentdomain.UserQuestion
	pick      int
	answerTo  chan<- questionReply
	typed     string
}

type alwaysChoice struct {
	choices []permission.Entry
	index   int
}

type liveText struct {
	stream     contracts.SanitizerStream
	text       strings.Builder
	shown      liveRender
	done       int
	doneBlocks int
}

type liveRender struct {
	lines   []string
	bytes   int
	width   int
	at      time.Time
	settled [][]string
}

type model struct {
	cfg           Config
	pasted        time.Time
	lastTyped     time.Time
	leftTyping    bool
	letterGen     int
	typed         []byte
	waiting       waitingKeys
	historyDue    bool
	historyComes  bool
	ups           int
	upsBefore     int
	upsOn         string
	replaying     bool
	reheld        int
	burst         typedBurst
	flushing      bool
	pasteHead     string
	hiddenAt      time.Time
	hiddenAlone   bool
	typedJoins    bool
	typedInput    *typedInput
	shownView     *tea.View
	shownAt       time.Time
	onlyWords     bool
	sessions      Sessions
	parent        context.Context
	session       Session
	forkedFrom    string
	providerNext  string
	own           ownChanges
	wayNext       bool
	wantsModels   bool
	readingModels bool
	home          string

	width, height   int
	narrowWidth     int
	stops           chan os.Signal
	watchStop       chan struct{}
	heldFor         string
	heldBecause     string
	wakeAfterList   bool
	unicode         unicodeMode
	away            bool
	releaseTerminal func() error
	output          *terminalOutput
	lastEnd         tabState
	restoreTerminal func() error
	haveSize        bool
	haveProfile     bool
	haveColors      bool
	askedColors     bool
	ready           bool
	dark            bool
	convert         func(color.Color) color.Color
	unstyled        bool
	colorless       bool
	theme           Theme
	th              theme
	look            *look
	fixedLook       *look
	layout          screen.Layout

	input       textarea.Model
	placeholder string

	queue         []message
	printing      bool
	pendingAlerts string
	poll          *shellPoll

	building   *buildWork
	buildAsked string
	inWork     bool
	stopKey    stopState

	usage     conversation.Usage
	spent     conversation.Spent
	sizeAsked sizeAsked
	sizeAgain bool
	run       *activeRun
	review    *agentdomain.PanelProgress
	undoPlan  *session.UndoPlan
	undoing   string
	stopUndo  context.CancelFunc
	putting   *puttingBack
	picking   bool
	picked    int
	live      *liveText
	liveSplit bool
	approval  *pendingApproval
	setAside  []*pendingApproval
	hintDue   bool
	moreAsk   bool
	panel     *settingsPanel
	opening   *openingSession

	hint           string
	hintWarn       bool
	hintUntilTyped bool
	hintGen        int
	quitArm        time.Time

	frame    int
	frameGen int
	cursor   inputCursor

	quitting     bool
	quitAfterRun bool
	exitCode     int

	quitAfterUndo bool

	printed      []func() string
	blankAbove   bool
	asked        askedItems
	others       otherItems
	commands     []screen.OtherCommand
	words        wordCompletion
	views        otherViews
	answers      otherLook
	conversation screen.Drawing
	resizeGen    int
	focus        focusState
	shiftEnter   bool

	openCalls
	refused       refusedCalls
	autopilotOn   bool
	readOnly      bool
	builderOn     bool
	builderChosen bool
	localPrompt   uint64

	menuFor         string
	themeNames      []string
	themesFailed    string
	menuSel         int
	menuTop         int
	menuClosed      string
	menuUsed        []slashCommand
	uses            agentdomain.CommandUses
	usesWarned      bool
	using           string
	at              fileCompletion
	haveSymbols     bool
	symbolsMeasured bool
	resume          string
	steering        []queuedPrompt
	last            *lastOutput
	detail          *detailView
	wideSymbols     bool
	updating        *runningUpdate
	installed       string

	history       []pastPrompt
	resumedImages []pastPrompt
	recalledPaths []string
	recalledNamed []pastedText
	pictures      int
	pictureJobs   int
	reading       pictureJob
	morePictures  []pictureJob
	slowPictures  bool
	saves         []*saveJob
	startWith     map[settingKind]bool
	held          []heldMsg
	arrived       time.Time
	answered      time.Time
	lastImage     int
	histPos       int
	loaded        *loadedPrompt
	drafts        []draft
	draftsSaved   bool
	lateCut       bool
	leftBehind    *leftDrafts
	late          []heldMsg
	spill         string
	cleared       []draft
	runs          int
	recalled      string
	aside         *inputState

	queued      []queuedPrompt
	pastes      []pastedText
	lastStarted time.Time
}

func newModel(ctx context.Context, cfg Config, sessions Sessions) *model {
	m := &model{
		cfg:      cfg,
		sessions: sessions,
		parent:   ctx,
		session: Session{Info: agentdomain.SessionInfo{
			Model:       cfg.Model,
			Root:        cfg.Root,
			ZestVersion: cfg.Version,
		}},
		home:      homeDir(),
		openCalls: newOpenCalls(),
		width:     80,
		height:    24,
		dark:      true,
		convert:   func(c color.Color) color.Color { return c },
		theme:     cfg.Theme,

		conversation: cfg.Theme.conversation,
	}
	m.repaint()
	m.input = newInput()
	m.styleInput()
	m.input.SetWidth(m.width)
	return m
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		return resolved
	}
	return home
}

func newInput() textarea.Model {
	in := textarea.New()
	in.ShowLineNumbers = false
	in.EndOfBufferCharacter = ' '
	in.CharLimit = 0
	in.MaxWidth = 0
	in.MaxHeight = inputMaxHeight
	in.MinHeight = 1
	in.DynamicHeight = true
	in.MaxContentHeight = math.MaxInt
	in.KeyMap.InsertNewline.SetKeys("shift+enter", "alt+enter", "ctrl+j")
	in.KeyMap.Paste.SetEnabled(false)
	in.KeyMap.CopySelection.SetEnabled(false)
	in.SetVirtualCursor(false)
	in.SetHeight(1)
	in.Focus()
	return in
}

func (m *model) styleInput() {
	s := textarea.Styles{}
	s.Focused = textarea.StyleState{
		Base:             m.th.plain,
		Text:             m.th.plain,
		LineNumber:       m.th.plain,
		CursorLineNumber: m.th.plain,
		CursorLine:       m.th.plain,
		EndOfBuffer:      m.th.plain,
		Placeholder:      m.th.muted,
		Prompt:           m.th.plain,
		Selection:        m.th.plain.Reverse(true),
	}
	s.Blurred = s.Focused
	s.Blurred.Text = m.th.muted
	s.Blurred.CursorLine = m.th.muted
	s.Cursor = textarea.CursorStyle{Shape: tea.CursorBar, Blink: true}
	m.input.SetStyles(s)
	user := m.th.user
	m.input.SetPromptFunc(2, func(info textarea.PromptInfo) string {
		if info.LineNumber == 0 {
			return user.Render(glyphUser) + " "
		}
		return "  "
	})
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(
		m.probeSymbols(),
		tea.RequestBackgroundColor,
		tea.Tick(backgroundWait, func(time.Time) tea.Msg { return backgroundTimeout{} }),
	)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.arrived, m.onlyWords = time.Now(), false
	if typed, ok := msg.(typedAt); ok {
		msg, m.arrived = typed.msg, typed.at
		m.typedInput.took(typed.seq)
	}
	if typedByUser(msg) {
		m.cursor.show()
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && !m.quitting {
		if m.enterCameBefore(k) {
			return m, nil
		}
		if m.addsToBurst(k) {
			if cmd, done := m.gatherKey(k); done {
				return m, cmd
			}
		}
		if m.pictures == 0 && len(m.waiting.keys) == 0 && !m.spillEnds() && m.typeable(k) {
			return m, m.bufferKey(k.Text)
		}
	}
	if m.waitsOn(msg) {
		return m, m.waitLater()
	}
	if m.moreTextComes(msg) {
		return m, m.flushLater()
	}
	before := m.input.Value()
	cmd := tea.Batch(m.update(msg), m.releaseBehind(), m.releaseHeld(), m.goOnIfLifted(), m.wakeAfterTheList(), m.loadRaisedHistory(), m.goOnWithOwnChanges(), m.startSave(), m.beginOpening(), m.readModels())
	m.bringBackAside()
	if m.sizeAgain {
		m.askSize()
	}
	if m.input.Value() == "" {
		m.loaded = nil
	}
	m.noteEdit(before)
	m.noteStopKey()
	m.refreshPlaceholder()
	m.syncMenu()
	m.fitInput()
	m.keepCursorInView()
	m.askOtherItems()
	cmd = tea.Batch(cmd, m.askLook(), m.listFiles(), m.askWords(), m.flush())
	if m.output != nil {
		m.output.tab.Store(int32(m.tabState()))
	}
	m.onlyWords = m.onlyWords && cmd == nil && len(m.queue) == 0
	return m, cmd
}

func (m *model) update(msg tea.Msg) tea.Cmd {
	if typedByUser(msg) {
		m.upsBefore, m.ups = m.ups, 0
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && m.quitting && strokeOf(k) == "ctrl+c" {
		m.stopSaves()
	}
	if m.quitting && typedByUser(msg) {
		if !m.keyFieldOpen() {
			m.late = append(m.late, heldMsg{msg: msg, at: m.arrived})
		}
		return nil
	}
	if cmd, held := m.hold(msg); held {
		return cmd
	}
	if cmd, done := m.gather(msg); done {
		return cmd
	}
	switch msg := msg.(type) {
	case tea.CursorPositionMsg:
		return m.onSymbolProbe(&msg)
	case symbolProbeTimeout:
		return m.onSymbolProbe(nil)
	case probeClearedMsg:
		m.symbolsAreWide(msg.wide)
		return m.checkReady()
	case tea.WindowSizeMsg:
		width := max(msg.Width, minWidth)
		wasNarrow := m.narrowWidth > 0
		m.narrowWidth = 0
		if msg.Width < minWidth {
			m.narrowWidth = max(msg.Width, 1)
		}
		var redraw tea.Cmd
		if m.haveSize && (width != m.width || wasNarrow && m.narrowWidth == 0 || m.shownRows() > msg.Height) {
			m.resizeGen++
			gen := m.resizeGen
			redraw = tea.Tick(resizeSettle, func(time.Time) tea.Msg { return resizedMsg{gen: gen} })
		}
		if m.haveSize && !wasNarrow && m.narrowWidth > 0 {
			redraw = tea.Sequence(tea.Raw(eraseScreen), tea.ClearScreen)
		}
		if a := m.approval; a != nil && !a.scrolled && width != m.width {
			a.scroll = 0
		}
		m.width, m.height = width, max(msg.Height, 1)
		m.markApprovalSeen()
		m.haveSize = true
		m.input.SetWidth(m.width)
		return tea.Batch(m.checkReady(), redraw)
	case tea.ColorProfileMsg:
		profile := msg.Profile
		m.convert = profile.Convert
		m.unstyled = profile.String() == "NoTTY"
		m.colorless = m.unstyled || profile.String() == "Ascii"
		m.haveProfile = true
		m.restyle()
		return m.checkReady()
	case tea.BackgroundColorMsg:
		if !m.haveColors || m.askedColors {
			m.askedColors = false
			m.dark = msg.IsDark()
			m.haveColors = true
			m.restyle()
		}
		return m.checkReady()
	case backgroundTimeout:
		m.haveColors = true
		return m.checkReady()
	case awayMsg:
		m.away = true
		return nil
	case handledMsg:
		close(msg.handled)
		return nil
	case tea.ModeReportMsg:
		m.unicode.note(msg)
		measureLikeTerminal(msg)
		if m.live != nil {
			m.live.shown = liveRender{}
		}
		return nil
	case tea.KeyPressMsg:
		if m.stopsUpdate(msg) {
			return nil
		}
		return m.onKey(msg)
	case tea.PasteMsg:
		if m.quitting {
			return nil
		}
		if m.approval != nil {
			return m.pasteAtPrompt(msg)
		}
		if m.panel != nil {
			if m.panel.server != nil {
				m.panel.server.paste(msg.Content)
				return nil
			}
			if m.panel.entry != nil {
				m.panel.entry.paste(msg.Content)
				return nil
			}
			if m.panel.connect != nil {
				return nil
			}
			switch {
			case m.panel.saved != nil:
				m.promptsPasted(msg.Content)
			case m.filters():
				m.panel.find.field.insert(msg.Content)
				m.panel.narrow()
			case !m.panel.editing:
				m.panel.filter.insert(msg.Content)
				m.filterEdited()
			case m.panel.text:
				m.panel.field.insert(msg.Content)
				m.limitEdited()
			}
			return nil
		}
		return m.takePaste(msg)
	case picturesMsg:
		return m.onPictures(msg)
	case afterOpenMsg:
		return m.keyAfterOpen(msg.open.then)
	case slowPicturesMsg:
		m.onSlowPictures(msg)
		return nil
	case clipboardMsg:
		return m.onClipboard(msg)
	case eventMsg:
		if m.quitting {
			return nil
		}
		return m.onMainEvent(msg.ev)
	case approvalMsg:
		return m.onApproval(msg)
	case approvalGoneMsg:
		if m.approval != nil && m.approval.kind == promptApproval && m.approval.id == msg.id {
			m.withdrawPrompt()
		}
		return nil
	case choiceMsg:
		return m.onChoice(msg)
	case questionMsg:
		return m.onQuestion(msg)
	case questionGoneMsg:
		if m.approval != nil && m.approval.kind == promptQuestion && m.approval.id == msg.id {
			m.withdrawPrompt()
		}
		return nil
	case choiceGoneMsg:
		if m.approval != nil && m.approval.kind == promptRecovery && m.approval.id == msg.id {
			m.withdrawPrompt()
		}
		return nil
	case repaintMsg:
		if m.approval != nil && m.approval.id == msg.id {
			m.approval.repaint = false
		}
		return nil
	case effectMsg:
		return m.onEffect(msg.effect)
	case runDoneMsg:
		cmd := m.onRunDone(msg.end)
		m.others.due = true
		m.releaseNews()
		m.retryHint(msg.end)
		finished := msg.end.Reason == agentdomain.EndFinished
		next := m.goOn(finished, finished || msg.end.Reason == agentdomain.EndLimit)
		m.notifyRunEnd(msg.end)
		if finished {
			m.askSize()
		}
		return tea.Batch(cmd, next)
	case watchReadyMsg:
		return m.onWatchReady(msg)
	case leftoversMsg:
		return m.onLeftovers(msg)
	case leftoversStoppedMsg:
		m.onLeftoversStopped(msg)
		return nil
	case skillFailedMsg:
		return m.onSkillFailed(msg)
	case tea.KeyboardEnhancementsMsg:
		m.shiftEnter = msg.SupportsKeyDisambiguation()
		return nil
	case tea.FocusMsg:
		m.onFocus(true)
		return nil
	case tea.BlurMsg:
		m.onFocus(false)
		return nil
	case extensionDoneMsg:
		m.extensionDone(msg)
		return m.countExtensionData()
	case extensionDataMsg:
		m.extensionDataCounted(msg)
		return nil
	case otherScreenMsg:
		m.onOtherScreen(msg)
		return nil
	case suggestedMsg:
		m.onSuggested(msg)
		return nil
	case viewedMsg:
		m.onViewed(msg)
		return nil
	case lookMsg:
		m.onLook(msg)
		return nil
	case itemsChangedMsg:
		m.onItemsChanged()
		return nil
	case compactDoneMsg:
		return tea.Batch(m.onCompactDone(msg.end), m.goOn(msg.end.Reason == agentdomain.EndFinished, msg.end.Reason != agentdomain.EndCancelled))
	case reviewDoneMsg:
		return m.onReviewDone(msg)
	case agentDoneMsg:
		return m.onAgentDone(msg)
	case ownCommandDoneMsg:
		m.others.due = true
		return m.onOwnCommandDone(msg)
	case updateProgressMsg:
		return m.onUpdateProgress(msg)
	case modelsReadMsg:
		m.onModelsRead(msg)
		return nil
	case modelFoundMsg:
		return m.onModelFound(msg)
	case updateDoneMsg:
		m.onUpdateDone(msg)
		return nil
	case historyMsg:
		m.onHistory(msg)
		return m.recallWaiting()
	case filesMsg:
		return m.onFiles(msg)
	case sessionMsg:
		return m.onSession(msg)
	case diffMsg:
		return m.onDiff(msg)
	case undoPlannedMsg:
		return m.onUndoPlanned(msg)
	case signInEventMsg:
		return m.onSignInEvent(msg)
	case serverWorkMsg:
		return m.onServerWork(msg)
	case keyCheckedMsg:
		m.onKeyChecked(msg)
		return nil
	case savedMsg:
		m.onSaved(msg)
		return m.startServerTest()
	case slowSaveMsg:
		m.onSlowSave(msg)
		return nil
	case undoProgressMsg:
		return m.onUndoProgress(msg)
	case undoneMsg:
		return m.onUndone(msg)
	case forkUndoneMsg:
		return m.onForkUndone(msg)
	case printedMsg:
		m.printing = false
		return nil
	case resizedMsg:
		return m.reprint(msg.gen)
	case frameMsg:
		if msg.gen != m.frameGen || m.opening == nil && !m.works() {
			return nil
		}
		m.frame++
		m.cursor.blink()
		return m.nextFrame()
	case waitedMsg:
		return m.onWaited()
	case typedMsg:
		return m.flushTyped()
	case letterMsg:
		return m.onLetter(msg)
	case hintMsg:
		if msg.gen == m.hintGen {
			m.hint, m.hintWarn = m.standingHint(), false
		}
		return nil
	case suspendMsg:
		return m.suspend()
	case resumedMsg:
		if m.approval != nil {
			m.approval.quiet = time.Now()
		}
		m.backFromAway()
		if msg.err != nil {
			m.commitWarning(m.keysHere().Shown(screen.Suspend) + ": " + m.errorText(msg.err))
		}
		return nil
	case contextDoneMsg:
		return m.onContextDone()
	case graceMsg:
		if m.run != nil && m.quitAfterRun {
			m.cfg.Kill()
			return m.quit(agentdomain.ExitInterrupted)
		}
		return nil
	}
	if m.approval == nil && m.panel == nil && !m.quitting {
		return m.updateInput(msg)
	}
	return nil
}

func (m *model) takePaste(msg tea.PasteMsg) tea.Cmd {
	flushed := m.flushTyped()
	if m.spillEnds() {
		m.spill = ""
	}
	m.pasted = m.arrived
	msg.Content = pastedForm(msg.Content)
	if len(msg.Content) >= largePasteBytes {
		flushed = tea.Batch(flushed, releaseMemory)
	}
	return tea.Batch(flushed, m.dropOrPaste(msg.Content))
}

func (m *model) restyle() {
	m.repaint()
	m.redrawWork()
	if m.live != nil {
		m.live.shown = liveRender{}
	}
	m.styleInput()
	m.input.SetWidth(m.width)
}

func (m *model) checkReady() tea.Cmd {
	if m.ready || !m.haveSize || !m.haveProfile || !m.haveColors || !m.haveSymbols {
		return nil
	}
	m.ready = true
	if welcomed := m.cfg.Welcomed; welcomed != nil {
		m.printed = append(m.printed, func() string { return welcomed.render(m.width, m.th) })
	}
	m.commitHeader()
	m.loadUses()
	return tea.Batch(m.openSession(openFirst, "", m.sessions.Open), m.loadHistory())
}

func (m *model) flush() tea.Cmd {
	if m.printing {
		return nil
	}
	if len(m.queue) == 0 || !m.ready {
		if m.quitting && len(m.saves) == 0 {
			m.typedInput.release()
			return tea.Quit
		}
		if len(m.queue) == 0 {
			return m.takeAlerts()
		}
		return nil
	}
	if m.quitting {
		m.keepOwnViews()
	}
	printable := m.takePrintable()
	if len(printable) == 0 {
		return nil
	}
	blocks := make([]string, 0, len(printable))
	for _, message := range printable {
		if b := message.draw(); b != "" {
			blocks = append(blocks, b)
			m.printed = append(m.printed, message.draw)
		}
	}
	if len(blocks) == 0 {
		return m.flush()
	}
	body := m.plain(strings.Join(blocks, "\n"))
	if m.unstyled {
		body = ansi.Strip(body)
	}
	if m.blankAbove {
		body = clearAll + body
		m.blankAbove = false
	}
	m.printing = true
	return tea.Sequence(tea.Println(body), tea.ClearScreen, func() tea.Msg { return printedMsg{} })
}

func (m *model) commit(render func() string) {
	m.commitMessage(message{draw: render})
}

func (m *model) commitMessage(given message) {
	m.settlePoll()
	m.queue = append(m.queue, given)
}

func (m *model) setHint(text string, warn bool) tea.Cmd {
	m.hint = text
	m.hintWarn, m.hintUntilTyped = warn, false
	m.hintGen++
	gen := m.hintGen
	return tea.Tick(hintDuration, func(time.Time) tea.Msg { return hintMsg{gen: gen} })
}

func (m *model) setHintUntilTyped(text string) tea.Cmd {
	show := m.setHint(text, true)
	m.hintUntilTyped = true
	return show
}

func (m *model) clearHint() {
	m.hint, m.hintUntilTyped = "", false
	m.hintGen++
}

func (m *model) quit(code int) tea.Cmd {
	m.settlePoll()
	m.quitting = true
	m.exitCode = code
	m.input.Blur()
	return nil
}

func (m *model) startRun(shown, prompt string, att attached) tea.Cmd {
	if m.builderWork().CallID == "" || m.building != nil && m.building.ended {
		m.forgetBuild()
	}
	m.commitUser(shown)
	m.commitAttached(att.listed)
	m.lastImage = max(m.lastImage, att.last)
	sent := sentMessage(prompt, att)
	sent.places = []session.PromptPlace{{Session: m.session.Info.ID}}
	m.rememberPrompt(sent)
	m.promptSent()
	return m.startWork(unlabeledRun, m.runPrompt(prompt, att.images))
}

func (m *model) startWork(label string, work func(context.Context) tea.Msg) tea.Cmd {
	ctx, cancel := context.WithCancel(m.parent)
	done := make(chan struct{})
	m.resume = ""
	m.runs++
	m.run = &activeRun{cancel: cancel, done: done, started: time.Now(), label: label, startSpent: m.spent}
	m.refused = refusedCalls{held: map[string]permission.Action{}}
	m.frameGen++
	m.cursor.show()
	run := func() tea.Msg {
		defer close(done)
		msg := work(ctx)
		cancel()
		return msg
	}
	return tea.Batch(run, m.nextFrame())
}

func (m *model) nextFrame() tea.Cmd {
	gen := m.frameGen
	return tea.Tick(frameInterval, func(time.Time) tea.Msg { return frameMsg{gen: gen} })
}

func (m *model) stopRun() {
	if m.run == nil || m.run.stopping {
		return
	}
	m.run.stopping, m.run.stopped = true, time.Now()
	m.run.cancel()
}

func (m *model) onRunDone(end agentdomain.RunEnd) tea.Cmd {
	m.lastEnd = tabStateAfter(end)
	m.settlePoll()
	m.commitInterrupted()
	m.liveSplit = false
	if m.approval != nil && !m.approval.isLocal() && !m.builderAsks() {
		m.closeApproval()
	}
	m.moreAsk = false
	m.hintPermissions()
	m.leftTyping = false
	m.lastStarted = time.Time{}
	if m.run != nil {
		m.lastStarted = m.run.started
		m.run.cancel()
	}
	m.run = nil
	m.frameGen++
	if m.quitAfterRun {
		return m.quit(agentdomain.ExitInterrupted)
	}
	if m.builderAtWork() {
		return m.nextFrame()
	}
	return nil
}

func (m *model) onContextDone() tea.Cmd {
	if m.quitting {
		return nil
	}
	if m.putting != nil {
		m.quitAfterUndo = true
		m.putting.stop()
		m.stopUndo, m.undoing = nil, hintStopping
		return m.setHint(m.undoing, false)
	}
	if m.run == nil {
		m.stopOpening()
		return m.quit(agentdomain.ExitSuccess)
	}
	m.quitAfterRun = true
	m.stopRun()
	if m.approval != nil {
		m.answer(permission.ChoiceDeny)
	}
	return tea.Tick(shutdownGrace, func(time.Time) tea.Msg { return graceMsg{} })
}
