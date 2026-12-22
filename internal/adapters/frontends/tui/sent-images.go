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

var (
	imageLabels       = regexp.MustCompile(`\[image \d+: .+?, [\d.]+ (?:B|KB|MB)\]`)
	imageLabelNumbers = regexp.MustCompile(`\[image (\d+): `)
)

type pastPrompt struct {
	text  string
	chips []pastedText
}

func (m *model) forgetSentImages() {
	m.resumedImages = nil
	m.lastImage = 0
	for i := range m.history {
		m.history[i].chips = nil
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
		chips := m.labelledImages(text, images)
		m.lastImage = max(m.lastImage, highestNumber(chips)) + len(images) - len(chips)
		if len(chips) > 0 {
			m.resumedImages = append(m.resumedImages, pastPrompt{text: text, chips: chips})
		}
	}
	m.giveImages(m.history)
}

func (m *model) giveImages(prompts []pastPrompt) {
	next := len(prompts)
	for _, resumed := range slices.Backward(m.resumedImages) {
		for i := next - 1; i >= 0; i-- {
			if strings.TrimSpace(prompts[i].text) == strings.TrimSpace(resumed.text) {
				prompts[i].chips = resumed.chips
				next = i
				break
			}
		}
	}
}

func (m *model) labelledImages(text string, images []conversation.Image) []pastedText {
	var chips []pastedText
	places := imageLabelNumbers.FindAllStringSubmatchIndex(text, -1)
	taken := map[int]bool{}
	for _, img := range images {
		var chip pastedText
		at := -1
		for _, place := range places {
			number, err := strconv.Atoi(text[place[2]:place[3]])
			if err != nil || taken[place[0]] {
				continue
			}
			label := m.imageLabel(number, img)
			if !strings.HasPrefix(text[place[0]:], label) {
				continue
			}
			repeated := slices.ContainsFunc(chips, func(p pastedText) bool { return p.label == label })
			if repeated && at >= 0 {
				continue
			}
			at = place[0]
			chip = pastedText{label: label, text: label, image: &img, number: number}
			if !repeated {
				break
			}
		}
		if at >= 0 {
			taken[at] = true
			chips = append(chips, chip)
		}
	}
	return chips
}

func (m *model) attachRecalled(prompt pastPrompt) tea.Cmd {
	m.pastes = slices.Clone(prompt.chips)
	for _, label := range imageLabels.FindAllString(prompt.text, -1) {
		if !m.attachedAs(label) {
			return m.setHint(label+hintImageGone, true)
		}
	}
	return nil
}

func (m *model) attachChips(chips []pastedText) {
	for _, chip := range chips {
		if !m.attachedAs(chip.label) {
			m.pastes = append(m.pastes, chip)
		}
	}
}

func (m *model) attachedAs(label string) bool {
	return slices.ContainsFunc(m.pastes, func(p pastedText) bool { return p.label == label })
}
