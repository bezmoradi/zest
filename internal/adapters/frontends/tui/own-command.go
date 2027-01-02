package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	ownCommandLabel = "running your command"
	hintNotRun      = "the run didn't finish, so the queued command didn't run"
	endedBySignal   = "ended by signal "
)

type ownCommandDoneMsg struct {
	command agentdomain.OwnCommand
	shown   string
	out     agentdomain.Outcome
	err     error
}

func (m *model) ownCommand() (agentdomain.OwnCommand, bool) {
	return agentdomain.ParseOwnCommand(m.typedText())
}

func (m *model) typesOwnCommand() bool {
	_, ok := m.ownCommand()
	return ok
}

func (m *model) ownCommandLines() []string {
	own, ok := m.ownCommand()
	if !ok || m.approval != nil {
		return nil
	}
	return m.waitsLines(own.Label())
}

func (q queuedPrompt) isOwn() bool {
	return q.own.Command != ""
}

func (m *model) asTyped(q queuedPrompt) string {
	if q.isOwn() {
		return q.shown
	}
	return m.asMessage(q.shown)
}

func (m *model) queueOwnCommand(shown string, own agentdomain.OwnCommand) {
	m.queued = append(m.queued, queuedPrompt{shown: shown, own: own, pastes: m.pastedInto(shown)})
	m.emptyInput()
	m.clearHint()
}

func (m *model) runOwnCommand(shown string, own agentdomain.OwnCommand) tea.Cmd {
	runner, resume := m.session.OwnCommands, m.resume
	hidden := agentdomain.OwnCommand{Command: m.cfg.HideKeys(own.Command), Private: own.Private}.Typed()
	m.remember(hidden)
	m.commitUser(shown)
	work := m.startWork(ownCommandLabel, func(ctx context.Context) tea.Msg {
		out, err := runner.RunOwnCommand(ctx, own)
		return ownCommandDoneMsg{command: own, shown: hidden, out: out, err: err}
	})
	m.resume = resume
	return work
}

func (m *model) onOwnCommandDone(msg ownCommandDoneMsg) tea.Cmd {
	end := agentdomain.RunEnd{Reason: agentdomain.EndFinished}
	switch {
	case msg.err != nil:
		end.Reason = agentdomain.EndError
	case msg.out.Status == agentdomain.StatusCancelled:
		end.Reason = agentdomain.EndCancelled
	}
	cmd := m.onRunDone(end)
	if msg.out.Content != "" {
		m.noteOutput(glyphCommand+" "+msg.command.Command, msg.out.Content)
		m.commitOwnOutput(m.ownOutcome(msg.out, 0))
	}
	if msg.err != nil {
		m.commitError(m.errorText(msg.err))
	} else {
		m.commitNote(msg.command.After(), asDetail)
	}
	next := m.goOn(end.Reason == agentdomain.EndFinished, end.Reason != agentdomain.EndCancelled)
	m.notifyRunEnd(end)
	return tea.Batch(cmd, next)
}

func (m *model) ownOutcome(o agentdomain.Outcome, most int) (text string, how kind, shown ownOutput) {
	text, how = summary(o, func(s string) string { return m.sanitize(s) })
	notes, output := splitOwnOutput(o)
	for i, note := range notes {
		notes[i] = m.sanitize(note)
	}
	if o.Status == agentdomain.StatusCompleted {
		text += separator + lineCount(printedLines(o, len(output)))
	}
	for i, line := range output {
		output[i] = expandTabs(m.sanitize(line))
	}
	return text, how, ownOutput{notes: notes, lines: output, most: most, hidden: o.Hidden}
}

func splitOwnOutput(o agentdomain.Outcome) (lead, output []string) {
	for line := range strings.SplitSeq(o.OwnContent(), "\n") {
		if agentdomain.IsStreamHeader(line, "stdout") {
			return lead, commandOutput(o)
		}
		if !isStatusLine(line) {
			lead = append(lead, line)
		}
	}
	return nil, nil
}

var pastStatuses = map[session.ResultStatus]agentdomain.OutcomeStatus{
	session.ResultCompleted: agentdomain.StatusCompleted,
	session.ResultCancelled: agentdomain.StatusCancelled,
	session.ResultFailed:    agentdomain.StatusFailed,
}

func pastOutcome(r session.Result) agentdomain.Outcome {
	line, _, _ := strings.Cut(r.Content, "\n")
	_, signal, _ := strings.Cut(line, endedBySignal)
	return agentdomain.Outcome{
		Status: pastStatuses[r.Status], ExitCode: r.ExitCode, HasExitCode: r.HasExitCode, Signal: signal, Truncated: r.Truncated, Content: r.Content, IsError: r.IsError,
	}
}

func (m *model) pastOwnLines(ran session.OwnCommand, waits bool) func() []string {
	typed := m.prose(agentdomain.OwnCommand{Command: ran.Command}.Typed())
	text, how, output := m.ownOutcome(pastOutcome(ran.Result), m.cfg.Display.ResumedLines)
	return func() []string {
		lines := m.pastPromptLines(typed)
		lines = append(lines, m.ownOutputLines(text, how, output)...)
		if waits {
			lines = append(lines, m.look.noteLines(m.width, agentdomain.SharedCommandWaits)...)
		}
		return lines
	}
}

func ownDraft(d draft) bool {
	_, own := agentdomain.ParseOwnCommand(d.text)
	return own
}

func (m *model) ownDraftsBack(drafts []draft) []draft {
	if m.typesOwnCommand() {
		drafts = slices.Concat(drafts, m.inputDrafts())
		m.emptyInput()
	}
	var own []draft
	for _, q := range m.queued {
		if q.isOwn() {
			own = append(own, draft{text: q.shown, chips: q.pastes})
		}
	}
	for _, d := range drafts {
		if ownDraft(d) {
			own = append(own, d)
		}
	}
	slices.Reverse(own)
	return own
}

func returnedHint(back string, waiting int) string {
	return fmt.Sprintf(hintReturned, back) + moreWaiting(waiting)
}

func (m *model) keepOnlyPrivate() {
	m.drafts = slices.DeleteFunc(m.drafts, func(d draft) bool { return !agentdomain.PrivateCommand(d.text) })
}
