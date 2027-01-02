package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type wordAsk struct {
	question screen.SuggestQuestion
	stop     context.CancelFunc
}

type wordCompletion struct {
	signs  []screen.OtherSign
	ask    *wordAsk
	given  []screen.Suggestion
	sel    int
	top    int
	picked bool
	closed string
}

type suggestedMsg struct {
	ask   *wordAsk
	given []screen.Suggestion
}

func (m *model) signedWord() (screen.OtherSign, string, bool) {
	if len(m.words.signs) == 0 || m.panel != nil || m.detail != nil {
		return screen.OtherSign{}, "", false
	}
	line, typing := m.lineBeforeCursor()
	if !typing || m.input.Value() == m.words.closed {
		return screen.OtherSign{}, "", false
	}
	if _, mentions := m.atToken(); mentions {
		return screen.OtherSign{}, "", false
	}
	return screen.SignedWord(line, m.words.signs)
}

func (m *model) askWords() tea.Cmd {
	sign, word, ok := m.signedWord()
	if !ok {
		m.leaveWords()
		return nil
	}
	q := screen.SuggestQuestion{Session: m.session.Info.ID, Root: m.session.Info.Root, ReadOnly: m.readOnly, Sign: sign, Word: word}
	before := m.words.ask
	if before != nil {
		if before.question == q {
			return nil
		}
		before.stop()
		if before.question.Sign != sign {
			m.words.given = nil
		}
	}
	m.words.sel, m.words.top, m.words.picked = 0, 0, false
	ctx, stop := context.WithCancel(m.parent)
	ask := &wordAsk{question: q, stop: stop}
	m.words.ask = ask
	drawers := m.cfg.Drawers
	return func() tea.Msg { return suggestedMsg{ask: ask, given: drawers.Suggest(ctx, q)} }
}

func (m *model) leaveWords() {
	if m.words.ask != nil {
		m.words.ask.stop()
	}
	m.words.ask, m.words.given = nil, nil
}

func (m *model) onSuggested(msg suggestedMsg) {
	msg.ask.stop()
	m.sayDrawn()
	if msg.ask != m.words.ask {
		return
	}
	before := m.wordItems()
	m.words.given = msg.given
	now := -1
	if m.words.picked && m.words.sel < len(before) {
		now = slices.Index(m.wordItems(), before[m.words.sel])
	}
	m.words.sel, m.words.top, m.words.picked = max(now, 0), 0, now >= 0
}

func (m *model) wordItems() []screen.Suggestion {
	if m.words.ask == nil || len(m.words.given) == 0 {
		return nil
	}
	if _, _, ok := m.signedWord(); !ok {
		return nil
	}
	return screen.StillFitting(m.words.given, m.words.ask.question.Word)
}

func (m *model) wordKey(stroke string, items []screen.Suggestion) bool {
	m.words.sel = min(m.words.sel, len(items)-1)
	if pick, ok := moved(stroke, m.words.sel, len(items)); ok {
		m.words.sel, m.words.picked = pick, true
		return true
	}
	switch {
	case stroke == "tab", stroke == "enter" && m.words.picked:
		q := m.words.ask.question
		m.setInput(strings.TrimSuffix(m.typedText(), q.Sign.Sign+q.Word) + q.Sign.Sign + m.typable(items[m.words.sel].Text) + " ")
	case stroke == "esc":
		m.words.closed = m.input.Value()
	default:
		return false
	}
	return true
}

func (m *model) suggestionLines(items []screen.Suggestion, room int) []string {
	sign := m.words.ask.question.Sign
	rows := make([]screen.Record, 0, len(items))
	for _, item := range items {
		row := screen.Record{Name: extensionMarked(sign.Sign + m.revealLine(item.Text))}
		if item.About != "" {
			row.Text = []screen.Value{exactly(screen.Muted, m.revealLine(item.About))}
		}
		rows = append(rows, row)
	}
	l := &list{pick: m.words.sel, top: m.words.top, rows: rows, marks: []string{extensionMarked(sign.Extension)}, keys: completionKeys(m.words.picked)}
	lines := m.completionLines(l, room)
	m.words.top = l.top
	return lines
}
