package tui

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const hintImageGone = " isn't attached: paste it, drop it or name the file with @ to send it again"

var imageLabels = regexp.MustCompile(`\[image (\d+): [^\[\]]+\]`)

func (m *model) keepSentImages(prompt string, chips []pastedText) {
	if len(chips) > 0 {
		m.sentImages[strings.TrimSpace(prompt)] = chips
	}
}

func (m *model) keepResumedImages(s Session) {
	for i, msg := range s.History {
		if msg.Role != conversation.RoleUser {
			continue
		}
		text, ok := s.Typed[i]
		if !ok {
			text = typedText(msg.Text())
		}
		images := msg.Images()
		var chips []pastedText
		for n, label := range imageLabels.FindAllStringSubmatch(text, len(images)) {
			number, err := strconv.Atoi(label[1])
			if err != nil {
				continue
			}
			chips = append(chips, pastedText{label: label[0], text: label[0], image: &images[n], number: number})
		}
		m.keepSentImages(text, chips)
	}
}

func (m *model) attachRecalled(prompt string) tea.Cmd {
	for _, chip := range m.sentImages[strings.TrimSpace(prompt)] {
		if !m.attachedAs(chip.label) {
			m.pastes = append(m.pastes, chip)
		}
	}
	for _, label := range imageLabels.FindAllString(prompt, -1) {
		if !m.attachedAs(label) {
			return m.setHint(label+hintImageGone, true)
		}
	}
	return nil
}

func (m *model) attachedAs(label string) bool {
	return slices.ContainsFunc(m.pastes, func(p pastedText) bool { return p.label == label })
}
