package tui

import screen "github.com/bezmoradi/zest/internal/core/screen/domain"

const sideMargin = "  "

func titleLines(th theme, width int, title, detail string) []string {
	if title == "" && detail == "" {
		return nil
	}
	parts := []span{{title, th.strong}}
	if detail != "" {
		parts = append(parts, th.prose(besideTitle(title, detail), th.muted)...)
	}
	return inMargin(parts, width)
}

func extensionTitle(th theme, width, room int, extension, title, keys string) []string {
	lines := titleLines(th, width, fit(extensionMarked(extension), width-len(sideMargin)), keys)
	if title != "" {
		lines = append(lines, inMargin([]span{{title, th.plain}}, width)...)
	}
	if room = max(room, 1); room < len(lines) {
		lines = lines[:room]
		lines[room-1] = fit(lines[room-1]+" "+ellipsis, width)
	}
	return lines
}

func besideTitle(title, text string) string {
	if title == "" {
		return text
	}
	return separator + text
}

func (m *model) commitVersion(version string) {
	if m.layout.Hides(screen.HeaderProduct, false) && m.layout.Hides(screen.HeaderVersion, false) {
		return
	}
	m.commitLines(func() []string {
		var texts []span
		gap := ""
		if !m.layout.Hides(screen.HeaderProduct, false) {
			texts = append(texts, m.look.said(screen.Header, screen.Product, "Zest"))
			gap = " "
		}
		if !m.layout.Hides(screen.HeaderVersion, false) {
			texts = append(texts, m.look.said(screen.Header, screen.Version, gap+version))
		}
		row := m.look.pattern(screen.Header, screen.Product)
		return row.around(wrapSpans(texts, m.width-row.taken()), m.th.plain)
	})
}
