package tui

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	notifyTitle     = "Zest"
	notifyApproval  = "Zest needs your approval"
	notifyQuestion  = "An extension has a question for you"
	notifyModelAsks = "The model has a question for you"
	notifyFinished  = "Zest finished"
	bell            = "\a"
	notifyAuto      = "auto"
	notifyBell      = "bell"
	notifyOff       = "off"
)

type Notifier struct {
	setting string
	code    func(text string) string
}

func OffNotifier() Notifier {
	return Notifier{setting: notifyOff}
}

func BellNotifier() Notifier {
	return Notifier{setting: notifyBell, code: func(string) string { return bell }}
}

func TerminalNotifier(getenv func(string) string) Notifier {
	return Notifier{setting: notifyAuto, code: terminalCode(getenv)}
}

func terminalCode(getenv func(string) string) func(text string) string {
	term, program := getenv("TERM"), getenv("TERM_PROGRAM")
	switch {
	case getenv("TMUX") != "" || strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen"):
		return BellNotifier().code
	case term == "xterm-kitty" || getenv("KITTY_WINDOW_ID") != "":
		return func(text string) string { return ansi.DesktopNotification(text) }
	case program == "ghostty" || term == "xterm-ghostty" || getenv("GHOSTTY_RESOURCES_DIR") != "" || term == "foot" || strings.HasPrefix(term, "foot-"):
		return func(text string) string { return ansi.URxvtExt("notify", notifyTitle, text) }
	case program == "iTerm.app" || program == "WezTerm":
		return ansi.Notify
	}
	return BellNotifier().code
}

func notifyChoices() []settingChoice {
	return []settingChoice{
		choiceOf(notifyAuto, notifyAuto, "a desktop notification where the terminal shows one, else the bell"),
		choiceOf(notifyBell, notifyBell, "always the terminal bell"),
		choiceOf(notifyOff, notifyOff, "no notification and no bell"),
	}
}

func (m *model) setNotify(n Notifier) {
	if n.on() != m.cfg.Notify.on() {
		m.focus = focusState{}
	}
	m.cfg.Notify = n
}

func (m *model) applyNotify(setting string, save bool) error {
	if m.cfg.Settings == nil || m.cfg.Notifier == nil {
		return errors.New("notifications can't be changed in this session")
	}
	when := " now"
	if setting == m.cfg.Notify.setting {
		when = alreadyInUse
	}
	m.setNotify(m.cfg.Notifier(setting))
	shown := "notifications " + setting
	if !save {
		m.commitChoice(when, cell{shown, asValue}, cell{sessionLine(when), asDetail})
		return nil
	}
	settings := m.cfg.Settings
	m.saveChoice(when, []cell{{shown, asValue}}, func(ctx context.Context) error { return settings.SaveNotify(ctx, setting) })
	return nil
}

func (n Notifier) on() bool {
	return n.code != nil
}

type focusState struct {
	known   bool
	focused bool
}

func (f focusState) shows() bool {
	return !f.known || f.focused
}

func (m *model) onFocus(focused bool) {
	m.focus = focusState{known: true, focused: focused}
}

func (m *model) notifyRunEnd(end agentdomain.RunEnd) {
	if end.Reason == agentdomain.EndCancelled || m.quitting || m.works() {
		return
	}
	m.notify(notifyFinished)
}

func (m *model) notify(text string) {
	if !m.cfg.Notify.on() || (m.focus.known && m.focus.focused) {
		return
	}
	m.pendingAlerts += m.cfg.Notify.code(text)
}

func (m *model) takeAlerts() tea.Cmd {
	if m.pendingAlerts == "" {
		return nil
	}
	codes := m.pendingAlerts
	m.pendingAlerts = ""
	return tea.Raw(codes)
}
