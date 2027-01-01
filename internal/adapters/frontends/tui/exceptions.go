package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	glyphUser      = "›"
	glyphCommand   = "►"
	glyphRead      = "◇"
	glyphEdit      = "✎"
	glyphMCP       = "❖"
	glyphWeb       = "⊙"
	glyphExplore   = "◎"
	glyphBuild     = "⊞"
	glyphBuildDiff = "±"
	glyphHook      = "⚑"
	glyphResult    = "↳"
	glyphError     = "✗"
	glyphNotice    = "!"
	glyphWrap      = "↬"
	glyphSelected  = "▸"
	approvalRule   = "┃"
	outputIndent   = "    "

	readOnlyText    = "read-only"
	autopilotOnText = "autopilot on"
	noLimitsText    = ", no limits"
)

type callMark struct {
	glyph string
}

var (
	readCall      = callMark{glyphRead}
	editCall      = callMark{glyphEdit}
	webFetched    = callMark{glyphWeb}
	buildCall     = callMark{glyphBuild}
	buildDiffCall = callMark{glyphBuildDiff}
	hookCall      = callMark{glyphHook}
	helperCall    = callMark{glyphExplore}
	mcpCall       = callMark{glyphMCP}

	refusedMark = messageMark{glyphError, asError}
	warningMark = messageMark{glyphNotice, asWarning}
)

func ownRowLook(th theme) rowLook {
	return rowLook{
		sign: sideMargin + glyphSelected + " ", mark: th.accentRegular, selected: th.accentRegular,
		name: th.plain, value: th.plain, note: th.muted, inUse: th.accentRegular, title: th.strong,
	}
}

func warningLines(th theme, width int, text string) []string {
	return messageLines(th, width, warningMark, []cell{{text, asWarning}})
}

func problemRows(th theme, text string, width int) []string {
	return messageLines(th, width, refusedMark, []cell{{text, asError}})
}

func deniedLines(th theme, width int, text string) []string {
	return barred(belowMark, messageLines(th, width-len(belowMark), refusedMark, []cell{{text, asError}}))
}

func ownOutcomeLines(th theme, width int, text string, how kind) []string {
	th = th.of(how)
	row := patternRow{indent: belowMark, lead: glyphResult, mark: th.muted}
	return row.around(th.proseRows(text, width-row.taken(), how.style(th, false)), th.plain)
}

func callLines(th theme, width int, sign callMark, text string, how kind) []string {
	style := how.style(th.fixed(), false)
	mark := style
	if how == asCommand {
		mark = style.Bold(true)
	}
	return gutter(span{sign.glyph + " ", mark}, belowMark, wrapLines(text, width-len(belowMark)), style)
}

func warns(lines [][]cell) bool {
	return slices.ContainsFunc(slices.Concat(lines...), func(c cell) bool {
		how := c.kind &^ (exact | fixedColors)
		return how == asWarning || how == asError
	})
}

func (m *model) commitOwnInfo(lines [][]cell) {
	m.commitLines(func() []string { return messageLines(m.th.fixed(), m.width, noMark, lines...) })
}

func (m *model) commitOwnDone(lines [][]cell) {
	m.commitLines(func() []string { return messageLines(m.th, m.width, doneMark, lines...) })
}

func (m *model) commitWarning(text string) {
	m.commitLines(func() []string { return warningLines(m.th, m.width, text) })
}

func (m *model) commitNotice(n agentdomain.Notice) {
	m.commitWarning(m.outside().holding(n.Own, n.Text))
}

func (m *model) commitError(text string) {
	m.commitRefused(cell{text, asError})
}

func (m *model) commitRefused(parts ...cell) {
	m.using = ""
	m.commitLines(func() []string { return messageLines(m.th, m.width, refusedMark, parts) })
}

func (m *model) waitsLines(text string) []string {
	return messageLines(m.th, m.width, noMark, []cell{{text, asWarning}})
}

func (m *model) commitCommand(command string) {
	m.commitExact(func(add addLine) { m.addCommand(add, command) })
}

type addLine = func(lead span, text string, style lipgloss.Style)

func (m *model) addCall(add addLine, mark callMark, text string) {
	add(span{mark.glyph + " ", m.th.command.Bold(true)}, text, m.th.command)
}

func (m *model) commitExactCall(mark callMark, text string) {
	m.commitExact(func(add addLine) { m.addCall(add, mark, text) })
}

func (m *model) commitExact(draw func(add addLine)) {
	m.commit(func() string {
		return strings.Join(m.inFixedColors(func() []string {
			var lines []string
			draw(func(lead span, text string, style lipgloss.Style) {
				for _, l := range m.exactLines(lead, text, style) {
					lines = append(lines, spans(append([]span{l.lead}, l.parts...)...))
				}
			})
			return lines
		}), "\n")
	})
}

func (m *model) commitDenied(d permission.Decision, blockShown bool) {
	text := "denied (" + m.sanitize(string(d.Source)) + ")"
	if d.Detail != "" && d.Source != permission.SourceHook && !blockShown {
		text += ": " + m.sanitize(d.Detail)
	}
	m.commitLines(func() []string { return deniedLines(m.th, m.width, text) })
}

func (m *model) hiddenLines(hidden int) []string {
	if hidden == 0 {
		return nil
	}
	return barred(outputIndent, wrapSpans([]span{{hiddenText(hidden), m.th.fixed().muted}}, m.width-len(outputIndent)))
}

func (m *model) commitCall(mark callMark, text string, how kind) {
	m.commitLines(func() []string { return callLines(m.th, m.width, mark, text, how) })
}

func (m *model) stoppingLines(dots, text string) []string {
	return barred(sideMargin, wrapSpans([]span{{strings.TrimPrefix(dots, sideMargin) + " ", m.th.warning}, {text, m.th.warning}}, m.width-len(sideMargin)))
}

func (m *model) waitingInPrompt(label string, q queuedPrompt, width int) string {
	first, _, _ := strings.Cut(m.prose(q.shown), "\n")
	return fit(spans(span{label, m.th.muted}, span{first, m.th.plain}), width)
}
