package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
)

const answerFirst = "move to an answer or type one first, so that an Enter meant for something else answers nothing"

type questionMsg struct {
	id    uint64
	q     agentdomain.UserQuestion
	reply chan<- questionReply
}

type questionGoneMsg struct {
	id uint64
}

type questionReply struct {
	answer    string
	cancelled bool
}

type questioner struct {
	ui *UI
}

var _ agentports.Questioner = (*questioner)(nil)

func (u *UI) Questioner() agentports.Questioner {
	return &questioner{ui: u}
}

func (q *questioner) AskQuestion(ctx context.Context, question agentdomain.UserQuestion) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("%w: %w", agentdomain.ErrQuestionCancelled, err)
	}
	id := q.ui.approvals.Add(1)
	reply := make(chan questionReply, 1)
	if err := q.ui.send(questionMsg{id: id, q: question, reply: reply}); err != nil {
		return "", fmt.Errorf("%w: %w", agentdomain.ErrQuestionCancelled, err)
	}
	select {
	case r := <-reply:
		if r.cancelled {
			return "", agentdomain.ErrQuestionCancelled
		}
		return r.answer, nil
	case <-ctx.Done():
		cancelled := fmt.Errorf("%w: %w", agentdomain.ErrQuestionCancelled, ctx.Err())
		if err := q.ui.send(questionGoneMsg{id: id}); err != nil {
			return "", errors.Join(cancelled, fmt.Errorf("taking the question off the screen: %w", err))
		}
		return "", cancelled
	case <-q.ui.done:
		return "", fmt.Errorf("%w: %w", agentdomain.ErrQuestionCancelled, errClosed)
	}
}

func (m *model) onQuestion(msg questionMsg) tea.Cmd {
	if m.approval != nil && !m.approval.isLocal() {
		msg.reply <- questionReply{cancelled: true}
		return nil
	}
	asked := &pendingApproval{kind: promptQuestion, id: msg.id, question: msg.q, answerTo: msg.reply}
	if !m.mayAsk(asked) {
		msg.reply <- questionReply{cancelled: true}
		return nil
	}
	closed := m.closeDetail()
	flushed := m.openPrompt(asked)
	if msg.q.FromModel() {
		m.notify(notifyModelAsks)
	} else {
		m.notify(notifyQuestion)
	}
	return tea.Batch(closed, flushed)
}

func (m *model) replyQuestion(r questionReply) {
	select {
	case m.approval.answerTo <- r:
	default:
	}
	m.closeApproval()
}

func (a *pendingApproval) takesWords() bool {
	return a.kind == promptQuestion && a.question.TakesWords()
}

func (a *pendingApproval) choiceKeys() string {
	if a.takesWords() {
		return ""
	}
	return "123456789"[:min(len(a.question.Choices), 9)]
}

func (a *pendingApproval) picksOwn() bool {
	return a.takesWords() && a.pick == len(a.question.Choices)
}

func (a *pendingApproval) rows() int {
	if a.takesWords() {
		return len(a.question.Choices) + 1
	}
	return len(a.question.Choices)
}

func (m *model) promptColor() lipgloss.Style {
	if m.approval.kind == promptQuestion {
		return m.th.accent
	}
	return m.th.warning
}

func (m *model) questionKey(stroke string) tea.Cmd {
	a := m.approval
	if pick, ok := moved(stroke, a.pick, a.rows()); ok && a.rows() > 1 {
		a.pick, a.touched = pick, true
		m.showPicked()
		return nil
	}
	switch stroke {
	case "esc":
		m.replyQuestion(questionReply{cancelled: true})
		return nil
	case "enter":
		if m.building != nil && !a.touched {
			return m.tellAtPrompt(answerFirst)
		}
		m.answerPicked()
		return nil
	}
	if n, err := strconv.Atoi(stroke); err == nil && a.answers(stroke) {
		m.replyQuestion(questionReply{answer: a.question.Choices[n-1].Text})
		return nil
	}
	m.scrollKey(stroke)
	return nil
}

func (m *model) answerPicked() {
	a := m.approval
	if !m.pickedOnScreen() {
		m.showPicked()
		return
	}
	if !a.picksOwn() {
		m.replyQuestion(questionReply{answer: a.question.Choices[a.pick].Text})
		return
	}
	if answer, ok := a.question.OwnAnswer(a.typed); ok {
		m.noteHiddenKey(a.typed, m.cfg.HideKeys(a.typed))
		m.replyQuestion(questionReply{answer: answer})
	}
}

func (m *model) answerWords(stroke string, k tea.KeyPressMsg) tea.Cmd {
	a := m.approval
	switch text := k.Key().Text; {
	case slices.Contains([]string{"backspace", "ctrl+h", "ctrl+u", "ctrl+w"}, stroke):
		typed := []rune(a.typed)
		field := lineField{value: typed, at: len(typed)}
		field.key(k)
		a.typed = field.text()
		m.typeAnswer("")
	case text == "":
		return m.questionKey(stroke)
	case len(a.typed)+len(text) <= agentdomain.MaxAnswerBytes:
		m.typeAnswer(text)
	}
	return nil
}

func (m *model) typeAnswer(text string) {
	a := m.approval
	a.typed += text
	a.touched = a.typed != ""
	a.pick = len(a.question.Choices)
	m.showPicked()
}

type lineRange struct {
	from, to int
}

func (m *model) pickedLines(visible int) lineRange {
	a := m.approval
	_, rows := m.questionLines()
	at := rows[a.pick]
	if a.picksOwn() {
		at.from = max(at.from, at.to-visible)
	}
	return at
}

func (m *model) pickedOnScreen() bool {
	visible, _, tooSmall := m.approvalWindow()
	at := m.pickedLines(visible)
	return !tooSmall && at.from >= m.approval.scroll && min(at.to, at.from+visible) <= m.approval.scroll+visible
}

func (m *model) showPicked() {
	a := m.approval
	visible, _, tooSmall := m.approvalWindow()
	if tooSmall {
		return
	}
	at := m.pickedLines(visible)
	if a.pick == 0 && at.to <= visible {
		at.from = 0
	}
	a.scroll = min(max(a.scroll, at.to-visible), at.from)
	m.markApprovalSeen()
}

func (m *model) questionBody() []bodyLine {
	lines, _ := m.questionLines()
	return lines
}

func (m *model) questionLines() ([]bodyLine, []lineRange) {
	th := m.th
	a := m.approval
	out := m.wordLines(span{"", th.plain}, []span{{m.askedWords(a.question.Question), th.plain}})
	var rows []lineRange
	for i, c := range a.question.Choices {
		from, label := len(out), ""
		if !a.takesWords() {
			label = fmt.Sprintf("%d  ", i+1)
		}
		lead, style := choiceLead(th, i == a.pick, label)
		out = append(out, m.wordLines(lead, []span{{m.askedWords(c.Text), style}})...)
		if c.Detail != "" {
			indent := strings.Repeat(" ", cellWidth(lead.text)+len(belowMark))
			out = append(out, m.wordLines(span{indent, th.plain}, []span{{m.askedWords(c.Detail), th.muted}})...)
		}
		rows = append(rows, lineRange{from, len(out)})
	}
	if !a.takesWords() {
		return out, rows
	}
	from, lead := len(out), span{"> ", th.muted}
	if len(a.question.Choices) > 0 {
		lead, _ = choiceLead(th, a.picksOwn(), "> ")
	}
	if a.typed == "" && !a.picksOwn() {
		out = append(out, m.wordLines(lead, []span{{"type an answer of your own", th.muted}})...)
	} else {
		out = append(out, m.exactLines(lead, m.askedWords(a.typed)+"▏", th.plain)...)
	}
	return out, append(rows, lineRange{from, len(out)})
}

func (m *model) questionKeys(key func(k, what string) []span, join func(groups ...[]span) []span) []span {
	a := m.approval
	var groups [][]span
	if a.rows() > 1 {
		groups = append(groups, key(keysArrows, "move"))
	}
	if _, ok := a.question.OwnAnswer(a.typed); ok || !a.picksOwn() {
		groups = append(groups, key("Enter", "answer"))
	}
	if keys := a.choiceKeys(); len(keys) == 1 {
		groups = append(groups, key("1", "choose"))
	} else if keys != "" {
		groups = append(groups, key(fmt.Sprintf("1-%d", len(keys)), "choose"))
	}
	return join(append(groups, key("Esc", "don't answer"), m.stopHint(key))...)
}
