package tui

import "slices"

const (
	suggestContinue = "continue"
	suggestKey      = " · Tab to use it"
)

var (
	idlePlaceholders  = placeholders("Describe a task", " or hit / for commands")
	taskPlaceholders  = placeholders("Message the current task", " or `/queue` the next one")
	queuePlaceholders = []string{keysEnterTo + "queue for later"}
)

func placeholders(short, more string) []string {
	return []string{short + more, short}
}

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
	m.placeholder = ""
	if s := m.suggestion(); s != "" {
		m.input.Placeholder = s + suggestKey
		return
	}
	texts := idlePlaceholders
	switch {
	case m.picking:
	case m.steerable():
		texts = taskPlaceholders
	case m.run != nil:
		texts = queuePlaceholders
	}
	m.input.Placeholder = ""
	fits := func(text string) bool { return m.th.proseWidth(glyphUser+" "+text) < m.width }
	if i := slices.IndexFunc(texts, fits); i >= 0 {
		m.placeholder = texts[i]
		m.input.Placeholder = m.th.proseText(m.placeholder)
	}
}

func (m *model) takeSuggestion() bool {
	s := m.suggestion()
	if s == "" || m.input.Value() != "" {
		return false
	}
	m.setInput(s)
	return true
}
