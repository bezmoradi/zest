package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	notifyTitle    = "Zest"
	notifyApproval = "Zest needs your approval"
	notifyFinished = "Zest finished"
	bell           = "\a"
)

type Notifier struct {
	code func(text string) string
}

func BellNotifier() Notifier {
	return Notifier{code: func(string) string { return bell }}
}

func TerminalNotifier(getenv func(string) string) Notifier {
	term, program := getenv("TERM"), getenv("TERM_PROGRAM")
	switch {
	case getenv("TMUX") != "" || strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen"):
		return BellNotifier()
	case term == "xterm-kitty" || getenv("KITTY_WINDOW_ID") != "":
		return Notifier{code: func(text string) string { return ansi.DesktopNotification(text) }}
	case program == "ghostty" || term == "xterm-ghostty" || getenv("GHOSTTY_RESOURCES_DIR") != "" || term == "foot" || strings.HasPrefix(term, "foot-"):
		return Notifier{code: func(text string) string { return ansi.URxvtExt("notify", notifyTitle, text) }}
	case program == "iTerm.app" || program == "WezTerm":
		return Notifier{code: ansi.Notify}
	}
	return BellNotifier()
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

func (m *model) notifyRunEnd(end agentdomain.RunEnd) tea.Cmd {
	if end.Reason == agentdomain.EndCancelled || m.quitting || m.run != nil {
		return nil
	}
	return m.notify(notifyFinished)
}

func (m *model) notify(text string) tea.Cmd {
	if !m.cfg.Notify.on() || (m.focus.known && m.focus.focused) {
		return nil
	}
	return tea.Raw(m.cfg.Notify.code(text))
}
