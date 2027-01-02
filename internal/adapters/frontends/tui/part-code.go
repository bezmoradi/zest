package tui

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	commandQuote = "`"
	saidMark     = "\x0f"
	saidQuote    = commandQuote + saidMark
)

type outsideText struct {
	clean contracts.Sanitizer
}

func (o outsideText) sanitize(text string) string {
	return asSaid(o.clean.Sanitize(text))
}

func (o outsideText) reveal(text string) string {
	return asSaid(o.clean.Reveal(text))
}

func (o outsideText) revealLine(text string) string {
	return asSaid(o.clean.RevealLine(text))
}

func (o outsideText) holding(own []string, text string) string {
	shown := o.sanitize(text)
	for _, words := range own {
		if words = o.clean.Sanitize(words); strings.Contains(words, commandQuote) {
			shown = strings.ReplaceAll(shown, asSaid(words), words)
		}
	}
	return shown
}

func (o outsideText) errorText(err error) string {
	return o.holding(conversation.OwnWords(err), err.Error())
}

func asSaid(text string) string {
	return strings.ReplaceAll(text, commandQuote, saidQuote)
}

func withoutSaidMarks(drawn string) string {
	return strings.ReplaceAll(drawn, saidMark, "")
}

func (m *model) sanitize(text string) string {
	return m.outside().sanitize(text)
}

func (m *model) errorText(err error) string {
	return m.outside().errorText(err)
}

func (m *model) reveal(text string) string {
	return m.escapeSymbols(m.outside().reveal(text))
}

func (m *model) revealLine(text string) string {
	return m.escapeSymbols(m.outside().revealLine(text))
}

func (m *model) typable(text string) string {
	return m.cfg.Sanitizer.Reveal(text)
}

func (m *model) typableWords(text string) string {
	return m.cfg.Sanitizer.Sanitize(text)
}

func (m *model) outside() outsideText {
	return outsideText{m.cfg.Sanitizer}
}

var typedCommand = regexp.MustCompile(`^(?:(?:zest|git|docker|podman|kill|xcode-select|/[a-z][a-z-]*|--[a-z][a-z-]*(?:=\S*)?)(?: .*)?|exit|fg|!!?(?:[a-z].*)?)$`)

func (th theme) prose(text string, style lipgloss.Style) []span {
	var out []span
	add := func(piece string, style lipgloss.Style) {
		if piece != "" {
			out = append(out, span{piece, style})
		}
	}
	plain := 0
	for at := 0; at < len(text); {
		if !strings.HasPrefix(text[at:], commandQuote) {
			at++
			continue
		}
		typed, _, closed := strings.Cut(text[at+1:], commandQuote)
		if !closed {
			break
		}
		if !typedCommand.MatchString(typed) {
			at++
			continue
		}
		add(text[plain:at], style)
		plain = at + len(typed) + 2*len(commandQuote)
		if th.noColor || drawnPlain(th.code) {
			typed = commandQuote + typed + commandQuote
		}
		add(typed, th.code.Inherit(style))
		at = plain
	}
	add(text[plain:], style)
	if len(out) == 0 {
		return []span{{text, style}}
	}
	return out
}

func (th theme) shown(text string, style lipgloss.Style) string {
	return spans(th.prose(text, style)...)
}

func (th theme) proseText(text string) string {
	var b strings.Builder
	for _, p := range th.prose(text, th.plain) {
		b.WriteString(p.text)
	}
	return b.String()
}

func (th theme) proseWidth(text string) int {
	return cellWidth(th.proseText(text))
}

func (th theme) proseWithin(text string, width int) string {
	if th.proseWidth(text) <= width {
		return text
	}
	return fit(th.proseText(text), width)
}

func (th theme) proseRows(text string, width int, style lipgloss.Style) []string {
	if parts := th.prose(text, style); len(parts) > 1 {
		return stylesOnEachLine(wrapLines(spans(parts...), width))
	}
	return styledLines(text, width, style)
}
