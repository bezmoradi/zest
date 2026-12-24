package tui

const (
	suggestContinue = "continue"
	suggestKey      = " · Tab to use it"
)

func (m *model) suggestion() string {
	switch {
	case m.run != nil, !m.cfg.Display.Suggestions:
		return ""
	case m.resume != "":
		return m.resume
	}
	return ""
}

func (m *model) refreshPlaceholder() {
	if s := m.suggestion(); s != "" {
		m.input.Placeholder = s + suggestKey
		return
	}
	m.input.Placeholder = placeholder
}

func (m *model) takeSuggestion() bool {
	s := m.suggestion()
	if s == "" || m.input.Value() != "" {
		return false
	}
	m.setInput(s)
	return true
}
