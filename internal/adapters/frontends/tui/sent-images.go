package tui

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const hintImageGone = " isn't attached: paste it, drop it or name the file with @ to send it again"

var (
	imageLabels       = regexp.MustCompile(`\[image (\d{1,9}): .+?, [\d.]+ (?:B|KB|MB)\]`)
	imageLabelNumbers = regexp.MustCompile(`\[image (\d+): `)
)

type pastPrompt struct {
	text      string
	chips     []pastedText
	unlabeled []pastedText
	places    []session.PromptPlace
}

func (p *pastPrompt) addPlaces(places []session.PromptPlace) {
	for _, place := range places {
		if !slices.Contains(p.places, place) {
			p.places = append(p.places, place)
		}
	}
}

func (m *model) promptSaved(seq int64) {
	unsaved := session.PromptPlace{Session: m.session.Info.ID}
	for i := range slices.Backward(m.history) {
		if at := slices.Index(m.history[i].places, unsaved); at >= 0 {
			m.history[i].places[at].Seq = seq
			return
		}
	}
}

func (m *model) forgetSentImages() {
	m.resumedImages = nil
	m.lastImage = 0
	for i := range m.history {
		m.history[i].chips, m.history[i].unlabeled = nil, nil
	}
}

func (m *model) keepResumedImages(s Session) {
	for i, msg := range s.History {
		if _, ok := s.FromZest[i]; ok || msg.Role != conversation.RoleUser {
			continue
		}
		text, ok := s.Typed[i]
		if !ok {
			text = typedText(msg.Text())
		}
		chips, others := m.labelledImages(text, msg.Images())
		m.lastImage = max(m.lastImage, highestNumber(chips), highestLabel(text))
		if len(chips)+len(others) == 0 {
			continue
		}
		unlabeled := m.numberImages(others, m.lastImage+1)
		m.lastImage += len(unlabeled)
		place := session.PromptPlace{Session: s.Info.ID, Seq: s.PromptSeqs[i]}
		m.resumedImages = append(m.resumedImages, pastPrompt{text: text, chips: chips, unlabeled: unlabeled, places: []session.PromptPlace{place}})
	}
	m.giveImages(m.history)
}

func (m *model) numberImages(images []conversation.Image, from int) []pastedText {
	chips := make([]pastedText, 0, len(images))
	for i, img := range images {
		chips = append(chips, m.imageChip(from+i, img))
	}
	return chips
}

func (m *model) shareWithFork(from string, fork Session) {
	for i, p := range m.history {
		for _, place := range p.places {
			if seq, ok := fork.CopiedSeqs[place.Seq]; ok && place.Session == from {
				m.history[i].addPlaces([]session.PromptPlace{{Session: fork.Info.ID, Seq: seq}})
			}
		}
	}
}

func (m *model) giveImages(prompts []pastPrompt) {
	next := len(prompts)
	for _, resumed := range slices.Backward(m.resumedImages) {
		for i := next - 1; i >= 0; i-- {
			if slices.Contains(prompts[i].places, resumed.places[0]) {
				prompts[i].chips, prompts[i].unlabeled = resumed.chips, resumed.unlabeled
				next = i
				break
			}
		}
	}
}

func (m *model) labelledImages(text string, images []conversation.Image) ([]pastedText, []conversation.Image) {
	var chips []pastedText
	var others []conversation.Image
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
			chip = m.imageChip(number, img)
			if !repeated {
				break
			}
		}
		if at < 0 {
			others = append(others, img)
			continue
		}
		taken[at] = true
		chips = append(chips, chip)
	}
	return chips, others
}

func (m *model) withUnlabeled(text string, unlabeled []pastedText) string {
	if len(unlabeled) == 0 {
		return text
	}
	images := make([]conversation.Image, 0, len(unlabeled))
	for _, chip := range unlabeled {
		images = append(images, *chip.image)
	}
	for _, i := range m.cfg.Attach.NotNamed(text, images) {
		chip := unlabeled[i]
		m.pastes = append(m.pastes, chip)
		if text = strings.TrimRight(text, inputBlanks); text != "" {
			text += " "
		}
		text += chip.label
	}
	return text
}

func (m *model) missingImage(text string) tea.Cmd {
	for _, label := range imageLabels.FindAllString(text, -1) {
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
	return hasLabel(m.pastes, label)
}

func hasLabel(chips []pastedText, label string) bool {
	return slices.ContainsFunc(chips, func(p pastedText) bool { return p.label == label })
}
