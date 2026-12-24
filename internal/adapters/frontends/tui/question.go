package tui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
)

type questionMsg struct {
	id    uint64
	q     agentdomain.DoorQuestion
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

func (q *questioner) AskQuestion(ctx context.Context, question agentdomain.DoorQuestion) (string, error) {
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
	if m.run == nil || m.quitting || m.quitAfterRun {
		msg.reply <- questionReply{cancelled: true}
		return nil
	}
	closed := m.closeDetail()
	flushed := m.openPrompt(&pendingApproval{kind: promptQuestion, id: msg.id, question: msg.q, answerTo: msg.reply})
	m.notify(notifyQuestion)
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
	return a.kind == promptQuestion && len(a.question.Choices) == 0
}

func (m *model) questionKey(stroke string) {
	choices := m.approval.question.Choices
	if stroke == "esc" {
		m.replyQuestion(questionReply{cancelled: true})
		return
	}
	if n, err := strconv.Atoi(stroke); err == nil && n >= 1 && n <= len(choices) {
		m.replyQuestion(questionReply{answer: choices[n-1]})
	}
}

func (m *model) answerWords(stroke string, k tea.KeyPressMsg) {
	a := m.approval
	switch stroke {
	case "esc":
		m.replyQuestion(questionReply{cancelled: true})
	case "enter":
		m.replyQuestion(questionReply{answer: a.typed})
	case "backspace":
		if a.typed != "" {
			_, size := utf8.DecodeLastRuneInString(a.typed)
			a.typed = a.typed[:len(a.typed)-size]
		}
	default:
		if text := k.Key().Text; text != "" && len(a.typed)+len(text) <= agentdomain.MaxDoorAnswerBytes {
			a.typed += text
		}
	}
}

func (m *model) questionBody() []bodyLine {
	th := m.th
	a := m.approval
	out := m.proseLines(span{"", th.plain}, m.sanitize(a.question.Question), th.plain)
	for i, c := range a.question.Choices {
		out = append(out, m.proseLines(span{fmt.Sprintf("%d  ", i+1), th.strong}, m.sanitize(c), th.plain)...)
	}
	if len(a.question.Choices) == 0 {
		out = append(out, m.exactLines(span{"> ", th.muted}, m.sanitize(a.typed)+"▏", th.plain)...)
	}
	return out
}

func (m *model) questionKeys(key func(k, what string) []span, join func(groups ...[]span) []span) []span {
	a := m.approval
	answer := key("Enter", "answer")
	if n := len(a.question.Choices); n == 1 {
		answer = key("1", "choose")
	} else if n > 1 {
		answer = key(fmt.Sprintf("1-%d", n), "choose")
	}
	return join(answer, key("Esc", "don't answer"), key("Ctrl+C", "stop"))
}
