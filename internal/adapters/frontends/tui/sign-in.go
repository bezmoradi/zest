package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	signInWay      = "Continue with "
	keyWay         = "Use an API key"
	signInWaiting  = "waiting for your browser"
	signInForCode  = "waiting for the code"
	signInStarting = "starting"
	signInEnding   = "signing in"
	signInOpen     = "To sign in to %s, open this address:"
	signInPaste    = "Open it on any computer, sign in there, paste the code it shows and press Enter:"
	signInKeys     = "Tab copies the address · Esc to go back"
	signInCopied   = "address copied, if your terminal allows it · Esc to go back"
	signInEvents   = 8
	codeMaxText    = 4096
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
	Key      *ProviderKey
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
	Code func(ctx context.Context) (string, error)
}

type SignedIn struct {
	Key        string
	Account    *Account
	Note       string
	Models     []ModelChoice
	Model      string
	ModelSaved bool
}

type signInRun struct {
	service string
	clean   contracts.Sanitizer
	stop    context.CancelFunc
	events  chan any
	codes   chan string
	address string
	notes   []string
	code    *lineField
	copied  bool
	ending  bool
}

type (
	signInEventMsg struct {
		run   *signInRun
		event any
	}
	signInAddress string
	signInNote    string
	signInAsks    struct{}
	signInDone    struct {
		result SignedIn
		err    error
	}
)

func startSignIn(parent context.Context, service string, run func(ctx context.Context, screen SignInScreen) (SignedIn, error), clean contracts.Sanitizer) (*signInRun, tea.Cmd) {
	ctx, stop := context.WithCancel(parent)
	r := &signInRun{service: service, clean: clean, stop: stop, events: make(chan any, signInEvents), codes: make(chan string, 1)}
	screen := SignInScreen{
		Show: func(address string) { r.events <- signInAddress(address) },
		Note: func(text string) { r.events <- signInNote(text) },
		Code: func(ctx context.Context) (string, error) {
			r.events <- signInAsks{}
			select {
			case code := <-r.codes:
				return code, nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		},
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
		r.notes = append(r.notes, r.clean.Sanitize(string(e)))
	case signInAsks:
		r.code = &lineField{limit: codeMaxText}
	case signInDone:
		return &e, nil
	}
	return nil, r.next()
}

func (r *signInRun) paste(text string) {
	if r.code != nil {
		r.code.insert(text)
	}
}

func (r *signInRun) press(k tea.KeyPressMsg) tea.Cmd {
	stroke := k.Keystroke()
	switch {
	case stroke == "tab" && r.address != "":
		r.copied = true
		return tea.SetClipboard(r.address)
	case r.code == nil:
	case stroke != "enter":
		r.code.key(k)
	case strings.TrimSpace(r.code.text()) != "":
		r.codes <- strings.TrimSpace(r.code.text())
		r.code, r.ending = nil, true
	}
	return nil
}

func (r *signInRun) state() string {
	switch {
	case r.ending:
		return signInEnding
	case r.address == "":
		return signInStarting
	case r.code != nil:
		return signInForCode
	}
	return signInWaiting
}

func (r *signInRun) lines(th theme, width int) []string {
	if r.address == "" || r.ending {
		return nil
	}
	lines := inMargin([]span{{strings.Replace(signInOpen, "%s", r.clean.Reveal(r.service), 1), th.plain}}, width)
	lines = append(lines, r.addressRows(th, width)...)
	if r.code != nil {
		lines = append(lines, inMargin([]span{{signInPaste, th.plain}}, width)...)
		lines = append(lines, spans(span{glyphUser + " ", th.accentRegular})+r.code.view(width-2, th.plain.Reverse(true)))
	}
	for _, note := range r.notes {
		lines = append(lines, inMargin([]span{{note, th.warning}}, width)...)
	}
	keys := signInKeys
	if r.copied {
		keys = signInCopied
	}
	return append(lines, inMargin([]span{{keys, th.muted}}, width)...)
}

func (r *signInRun) addressRows(th theme, width int) []string {
	rest := r.clean.Sanitize(r.address)
	style := th.accentRegular.Hyperlink(rest, linkID(rest))
	var rows []string
	for len(rest) > 0 {
		cut := min(max(width-len(sideMargin), 1), len(rest))
		rows = append(rows, sideMargin+style.Render(rest[:cut]))
		rest = rest[cut:]
	}
	return rows
}

func wayChoices(way *SignIn, key string, clean contracts.Sanitizer) []settingChoice {
	account, about := way.About, way.KeyAbout
	if way.Account != nil {
		account = clean.Reveal(way.Account.shown())
	}
	if key != "" {
		about = key
	}
	return []settingChoice{
		{value: waySignIn, cols: []string{signInWay + clean.Reveal(way.Service), account}},
		{value: wayKey, cols: []string{keyWay, about}},
	}
}

const (
	waySignIn = "sign-in"
	wayKey    = "key"
)
