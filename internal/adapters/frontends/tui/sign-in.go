package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	signInWay      = "Continue with "
	keyWay         = "Use an API key"
	signInWaiting  = "waiting for your browser"
	signInStarting = "starting"
	signInOpen     = "To sign in to %s, open this address:"
	signInKeys     = "Tab to copy the address" + separator + keysBack
	signInCopied   = "address copied, if your terminal allows it" + separator + keysBack
	signInEvents   = 8
)

type Account struct {
	Address string
}

func (a Account) As() string {
	if a.Address == "" {
		return ""
	}
	return " as " + a.Address
}

func (a Account) shown() string {
	if a.Address == "" {
		return "signed in, without an email address"
	}
	return a.Address
}

type SignIn struct {
	Service  string
	About    string
	KeyAbout string
	Account  *Account
	InUse    bool
	Run      func(ctx context.Context, screen SignInScreen) (SignedIn, error)
	Another  func(ctx context.Context, screen SignInScreen) (SignedIn, error)
	UseKey   func(ctx context.Context) (*ProviderKey, error)
	SignOut  func(ctx context.Context) (string, error)
}

type Plan struct {
	Name  string
	Usage string
}

func (p Plan) With() string {
	if p.Name == "" {
		return ""
	}
	return " with your " + p.Name
}

type SignInScreen struct {
	Show func(address string)
	Note func(text string)
}

type SignedIn struct {
	Account    *Account
	Note       string
	Models     []ModelChoice
	Model      string
	ModelSaved bool
}

type signInRun struct {
	service string
	clean   outsideText
	stop    context.CancelFunc
	events  chan any
	address string
	notes   []string
	copied  bool
}

type (
	signInEventMsg struct {
		run   *signInRun
		event any
	}
	signInAddress string
	signInNote    string
	signInDone    struct {
		result SignedIn
		err    error
	}
)

func startSignIn(parent context.Context, service string, run func(ctx context.Context, screen SignInScreen) (SignedIn, error), clean outsideText) (*signInRun, tea.Cmd) {
	ctx, stop := context.WithCancel(parent)
	r := &signInRun{service: service, clean: clean, stop: stop, events: make(chan any, signInEvents)}
	screen := SignInScreen{
		Show: func(address string) { r.events <- signInAddress(address) },
		Note: func(text string) { r.events <- signInNote(text) },
	}
	work := func() tea.Msg {
		result, err := run(ctx, screen)
		stop()
		r.events <- signInDone{result: result, err: err}
		return nil
	}
	return r, tea.Batch(work, r.next())
}

func (r *signInRun) next() tea.Cmd {
	return func() tea.Msg { return signInEventMsg{run: r, event: <-r.events} }
}

func (r *signInRun) take(event any) (*signInDone, tea.Cmd) {
	switch e := event.(type) {
	case signInAddress:
		r.address = string(e)
	case signInNote:
		r.notes = append(r.notes, r.clean.sanitize(string(e)))
	case signInDone:
		return &e, nil
	}
	return nil, r.next()
}

func (r *signInRun) press(k tea.KeyPressMsg) tea.Cmd {
	if strokeOf(k) != "tab" || r.address == "" {
		return nil
	}
	r.copied = true
	return tea.SetClipboard(r.address)
}

func (r *signInRun) state() string {
	if r.address == "" {
		return signInStarting
	}
	return signInWaiting
}

func (r *signInRun) lines(th theme, width int) []string {
	if r.address == "" {
		return nil
	}
	lines := messageLines(th, width, noMark, []cell{{strings.Replace(signInOpen, "%s", r.clean.reveal(r.service), 1), asValue}})
	lines = append(lines, r.addressRows(th, width)...)
	for _, note := range r.notes {
		lines = append(lines, warningLines(th, width, note)...)
	}
	keys := signInKeys
	if r.copied {
		keys = signInCopied
	}
	return append(lines, noteLines(th, width, keys)...)
}

func (r *signInRun) addressRows(th theme, width int) []string {
	rest := r.clean.sanitize(r.address)
	style := th.accentRegular.Hyperlink(rest, linkID(rest))
	var rows []string
	for len(rest) > 0 {
		cut := min(max(width-len(sideMargin), 1), len(rest))
		rows = append(rows, sideMargin+style.Render(rest[:cut]))
		rest = rest[cut:]
	}
	return rows
}

func wayChoices(way *SignIn, key string, clean outsideText) []settingChoice {
	account, about := way.About, way.KeyAbout
	if way.Account != nil {
		account = clean.reveal(way.Account.shown())
	}
	if key != "" {
		about = key
	}
	return []settingChoice{
		choiceOf(waySignIn, signInWay+clean.reveal(way.Service), account),
		choiceOf(wayKey, keyWay, about),
	}
}

const (
	waySignIn = "sign-in"
	wayKey    = "key"
)
