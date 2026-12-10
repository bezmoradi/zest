package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

var endReasons = map[agentdomain.EndReason]string{
	agentdomain.EndFinished:            "finished",
	agentdomain.EndLimit:               "limit",
	agentdomain.EndOutputLimit:         "output_limit",
	agentdomain.EndRefused:             "refused",
	agentdomain.EndContextLimit:        "context_limit",
	agentdomain.EndResponseInterrupted: "response_interrupted",
	agentdomain.EndUnexpectedStop:      "unexpected_stop",
	agentdomain.EndError:               "error",
	agentdomain.EndCancelled:           "cancelled",
	agentdomain.EndCompactionFailed:    "compaction_failed",
}

func endReason(r agentdomain.EndReason) string {
	if name, ok := endReasons[r]; ok {
		return name
	}
	return fmt.Sprintf("unknown (%d)", r)
}

func (m *model) sanitize(text string) string {
	return m.cfg.Sanitizer.Sanitize(text)
}

func (m *model) reveal(text string) string {
	return m.cfg.Sanitizer.Reveal(text)
}

func (m *model) onEvent(ev agentdomain.Event) tea.Cmd {
	switch ev.Kind {
	case agentdomain.EventTextDelta:
		m.onDelta(ev)
	case agentdomain.EventAssistantText:
		m.dropLive()
		m.commitAssistant(m.sanitize(ev.Text), false)
	case agentdomain.EventActionRequested:
		if ev.Action.Kind == permission.ActionEdit {
			m.edits[ev.CallID] = ev.Action.Edit
			m.commitEdit(ev.Action.Edit)
			return nil
		}
		m.commitCommand(m.reveal(ev.Action.Command))
	case agentdomain.EventDecision:
		if !ev.Decision.Allowed {
			m.commitDenied(ev.Decision)
		}
	case agentdomain.EventActionResult:
		if change, ok := m.edits[ev.CallID]; ok {
			delete(m.edits, ev.CallID)
			m.commitEditResult(ev.Outcome, change)
			return nil
		}
		m.commitResult(ev.Outcome)
	case agentdomain.EventUsage:
		m.usage = m.usage.Add(ev.Usage)
	case agentdomain.EventNotice:
		m.commitNotice(m.sanitize(ev.Text))
	case agentdomain.EventRunEnd:
		m.commitInterrupted()
		m.commitEnd(ev.End)
	}
	return nil
}

func (m *model) onDelta(ev agentdomain.Event) {
	if ev.Discard {
		if m.run != nil && m.run.stopping {
			m.commitInterrupted()
			return
		}
		m.dropLive()
		return
	}
	if ev.Text == "" {
		return
	}
	if m.live == nil {
		m.live = &liveText{stream: m.cfg.Sanitizer.NewStream()}
	}
	m.live.text.WriteString(m.live.stream.Write([]byte(ev.Text)))
}

func (m *model) dropLive() {
	if m.live != nil {
		m.live.stream.Flush()
	}
	m.live = nil
}

func (m *model) commitInterrupted() {
	if m.live == nil {
		return
	}
	text := m.live.text.String() + m.live.stream.Flush()
	m.live = nil
	if strings.TrimSpace(text) == "" {
		return
	}
	m.commitAssistant(text, true)
}

func (m *model) commitHeader() {
	info := m.session.Info
	version := m.reveal(info.ZestVersion)
	model := m.reveal(info.Model)
	root := shortPath(m.reveal(info.Root), m.home)
	notices := append([]string(nil), m.cfg.Notices...)
	m.commit(func() string {
		th := m.th
		lines := []string{spans(span{"zest", th.accent}, span{" " + version, th.muted})}
		if ansi.StringWidth("model "+model+separator+"root "+root) <= m.width {
			lines = append(lines, spans(span{"model ", th.muted}, span{model, th.plain}, span{separator, th.rule}, span{"root ", th.muted}, span{root, th.plain}))
		} else {
			lines = append(lines, gutter(span{"model ", th.muted}, "      ", wrapLines(model, m.width-6), th.plain)...)
			lines = append(lines, gutter(span{"root  ", th.muted}, "      ", wrapLines(root, m.width-6), th.plain)...)
		}
		return strings.Join(lines, "\n")
	})
	for _, notice := range notices {
		m.commitNotice(notice)
	}
}

func (m *model) commitUser(text string) {
	clean := m.sanitize(text)
	m.commit(func() string {
		lines := wrapLines(clean, m.width-2)
		return "\n" + strings.Join(gutter(span{glyphUser + " ", m.th.user}, "  ", lines, m.th.strong), "\n")
	})
}

func (m *model) commitAssistant(text string, interrupted bool) {
	text = strings.Trim(text, "\n")
	if strings.TrimSpace(text) == "" && !interrupted {
		return
	}
	m.commit(func() string {
		lines := gutter(span{glyphAssistant + " ", m.th.assistant}, "  ", wrapLines(text, m.width-2), m.th.plain)
		if interrupted {
			lines = append(lines, spans(span{"  ", m.th.plain}, span{"(interrupted)", m.th.warning}))
		}
		return "\n" + strings.Join(lines, "\n")
	})
}

func (m *model) commitCommand(command string) {
	m.commit(func() string {
		var lines []string
		for line := range strings.SplitSeq(expandTabs(command), "\n") {
			lines = append(lines, wrapLines(line, m.width-2)...)
		}
		return strings.Join(gutter(span{glyphCommand + " ", m.th.command.Bold(true)}, "  ", lines, m.th.command), "\n")
	})
}

func (m *model) commitDenied(d permission.Decision) {
	text := "denied (" + m.sanitize(string(d.Source)) + ")"
	if d.Detail != "" {
		text += ": " + m.sanitize(d.Detail)
	}
	m.commit(func() string {
		lines := wrapLines(text, m.width-4)
		return strings.Join(gutter(span{"  " + glyphError + " ", m.th.danger.Bold(true)}, "    ", lines, m.th.danger), "\n")
	})
}

func (m *model) commitResult(o agentdomain.Outcome) {
	firstLine := func(s string) string {
		line, _, _ := strings.Cut(m.sanitize(s), "\n")
		return line
	}
	if o.Status == agentdomain.StatusNotRun {
		o.NotRun = agentdomain.NotRunReason(m.sanitize(string(o.NotRun)))
	}
	text, kind := summary(o, firstLine)
	output := commandOutput(o)
	for i, line := range output {
		output[i] = expandTabs(m.sanitize(line))
	}
	m.commit(func() string {
		th := m.th
		style := th.success
		switch kind {
		case "bad":
			style = th.danger
		case "warn":
			style = th.warning
		}
		lines := []string{spans(span{"  " + glyphResult + " ", th.muted}, span{fit(text, m.width-4), style})}
		shown := output
		if len(shown) > shownOutputLines {
			shown = shown[:shownOutputLines]
		}
		for _, line := range shown {
			lines = append(lines, spans(span{"    ", th.plain}, span{fit(line, m.width-4), th.faint}))
		}
		if rest := len(output) - len(shown); rest > 0 {
			lines = append(lines, spans(span{"    ", th.plain}, span{ellipsis + " " + plural(rest, "more line", "more lines"), th.muted}))
		}
		return strings.Join(lines, "\n")
	})
}

func (m *model) commitNotice(text string) {
	m.commit(func() string {
		lines := wrapLines(text, m.width-2)
		return strings.Join(gutter(span{glyphNotice + " ", m.th.warning.Bold(true)}, "  ", lines, m.th.plain), "\n")
	})
}

func (m *model) commitEnd(end agentdomain.RunEnd) {
	message := m.sanitize(end.Message)
	switch end.Reason {
	case agentdomain.EndFinished:
		return
	case agentdomain.EndCancelled:
		m.commit(func() string {
			return spans(span{glyphNotice + " ", m.th.warning.Bold(true)}, span{"stopped", m.th.warning})
		})
	case agentdomain.EndLimit:
		text := "stopped at a limit (" + m.sanitize(string(end.Limit)) + ")"
		if message != "" {
			text += ": " + message
		}
		m.commit(func() string {
			lines := wrapLines(text, m.width-2)
			return strings.Join(gutter(span{glyphNotice + " ", m.th.warning.Bold(true)}, "  ", lines, m.th.warning), "\n")
		})
	default:
		text := "error (" + endReason(end.Reason) + ")"
		if message != "" {
			text += ": " + message
		}
		m.commit(func() string {
			lines := wrapLines(text, m.width-2)
			return strings.Join(gutter(span{glyphError + " ", m.th.danger.Bold(true)}, "  ", lines, m.th.danger), "\n")
		})
	}
}

func (m *model) commitInfo(lines ...[]span) {
	m.commit(func() string {
		out := make([]string, 0, len(lines))
		for _, parts := range lines {
			row := spans(append([]span{{"  ", m.th.plain}}, parts...)...)
			out = append(out, ansi.Truncate(row, max(m.width, 1), ellipsis))
		}
		return strings.Join(out, "\n")
	})
}
