package tui

import (
	"strconv"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	ContextUsageAlways = "always"
	ContextUsageOff    = "off"
)

type Display struct {
	ContextUsage    string
	Suggestions     bool
	HighlightCode   bool
	PasteChipLines  int
	PasteChipChars  int
	ResumedMessages int
	CommandsKey     string
}

func (m *model) paint() theme {
	th := newTheme(m.theme, m.dark, m.convert)
	th.plainCode = !m.cfg.Display.HighlightCode
	return th
}

func (d Display) changedFrom(old Display) []string {
	var changed []string
	if d.ContextUsage != old.ContextUsage {
		changed = append(changed, "context usage "+d.ContextUsage)
	}
	if d.Suggestions != old.Suggestions {
		changed = append(changed, "suggestions "+onOff(d.Suggestions))
	}
	if d.HighlightCode != old.HighlightCode {
		changed = append(changed, "code highlighting "+onOff(d.HighlightCode))
	}
	if d.PasteChipLines != old.PasteChipLines || d.PasteChipChars != old.PasteChipChars {
		changed = append(changed, "paste chips over "+agentdomain.CountOf(d.PasteChipLines, "line", "lines")+" or "+agentdomain.CountOf(d.PasteChipChars, "character", "characters"))
	}
	if d.ResumedMessages != old.ResumedMessages {
		changed = append(changed, "resumed messages "+strconv.Itoa(d.ResumedMessages))
	}
	if d.CommandsKey != old.CommandsKey {
		shown := notSet
		if d.CommandsKey != "" {
			shown = shortcutShown(d.CommandsKey)
		}
		changed = append(changed, "command list key "+shown)
	}
	return changed
}
