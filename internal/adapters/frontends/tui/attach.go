package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Attacher interface {
	Dropped(text string) ([]conversation.Prepared, error)
	Clipboard(ctx context.Context) (conversation.Prepared, error)
	Named(paths []string) ([]conversation.Prepared, error)
	StillNamed(prompt string, images []conversation.Image) ([]string, []int)
	Check(images []conversation.Image) error
}

type clipboardMsg struct {
	prepared conversation.Prepared
	err      error
}

type attached struct {
	images []conversation.Image
	chips  []pastedText
	byPath []pastedText
	listed []string
	last   int
}

func (m *model) imageLabel(n int, img conversation.Image) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || strings.ContainsRune(tabHead+tabRest+pastedMark, r) {
			return ' '
		}
		return r
	}, m.sanitize(img.Name))
	return conversation.ImageLabel(n, name, len(img.Data))
}

func (m *model) imageChip(n int, img conversation.Image) pastedText {
	label := m.imageLabel(n, img)
	return pastedText{label: label, text: label, image: &img, number: n}
}

func (m *model) readClipboard() tea.Cmd {
	attach, ctx := m.cfg.Attach, m.parent
	return func() tea.Msg {
		p, err := attach.Clipboard(ctx)
		return clipboardMsg{prepared: p, err: err}
	}
}

func (m *model) onClipboard(msg clipboardMsg) tea.Cmd {
	if m.quitting {
		return nil
	}
	if msg.err != nil {
		m.commitWarning(m.sanitize(msg.err.Error()))
		return nil
	}
	texted := m.textAtPrompt()
	m.insertImages([]conversation.Prepared{msg.prepared})
	m.markApprovalSeen()
	return texted
}

func (m *model) dropOrPaste(content string) tea.Cmd {
	_, one := agentdomain.DroppedPath(content)
	if _, several := agentdomain.DroppedPaths(content); !one && !several {
		m.pasteText(content)
		return nil
	}
	attach := m.cfg.Attach
	return m.offLoop(pictureJob{text: content, stop: func() tea.Cmd { return nil }, work: func() func() tea.Cmd {
		found, err := attach.Dropped(content)
		return func() tea.Cmd {
			switch {
			case err != nil:
				m.commitWarning(m.sanitize(err.Error()) + "; it was pasted as text")
			case len(found) > 0:
				m.insertImages(found)
				return nil
			}
			m.pasteText(content)
			return nil
		}
	}})
}

func (m *model) pasteText(content string) {
	if !m.paste(content) {
		m.insertTyped(content)
	}
}

func (m *model) insertTyped(text string) {
	m.input.DeleteSelection()
	fits := m.fits(text)
	if (m.burst.on || !fits) && m.growSpill(text) {
		return
	}
	if !fits {
		m.prunePastes()
		m.spill = m.insertChip(text, m.chipTaken)
		return
	}
	m.input.InsertString(inputForm.Replace(text))
}

func (m *model) insertImages(found []conversation.Prepared) {
	m.input.DeleteSelection()
	m.prunePastes()
	labels := make([]string, 0, len(found))
	for _, p := range found {
		chip := m.imageChip(m.nextImageNumber(m.input.Value()), p.Image)
		m.pastes = append(m.pastes, chip)
		labels = append(labels, chip.label)
		if note, ok := m.scaledNote(p); ok {
			m.commitInfo([]span{{note, m.th.muted}})
		}
	}
	m.input.InsertString(strings.Join(labels, " "))
}

func (m *model) nextImageNumber(text string) int {
	last := max(m.lastImage, highestNumber(m.pastes), highestLabel(text))
	for _, d := range slices.Concat(m.drafts, m.cleared) {
		last = max(last, highestNumber(d.chips), highestLabel(d.text))
	}
	for _, q := range m.queued {
		last = max(last, q.att.last)
	}
	return last + 1
}

func highestNumber(chips []pastedText) int {
	highest := 0
	for _, c := range chips {
		highest = max(highest, c.number)
	}
	return highest
}

func highestLabel(text string) int {
	highest := 0
	for _, label := range imageLabels.FindAllStringSubmatch(text, -1) {
		if number, err := strconv.Atoi(label[1]); err == nil {
			highest = max(highest, number)
		}
	}
	return highest
}

func (m *model) scaledNote(p conversation.Prepared) (string, bool) {
	if !p.Scaled {
		return "", false
	}
	return m.sanitize("attached image " + p.Describe()), true
}

func (m *model) collect(text string, named pictures) (attached, bool) {
	var a attached
	for _, p := range m.brokenChips() {
		m.commitWarning(p.leftOut())
	}
	m.prunePastes()
	for _, p := range m.pastes {
		if p.image != nil && strings.Contains(text, p.label) && !hasLabel(a.chips, p.label) {
			a.chips = append(a.chips, p)
		}
	}
	slices.SortFunc(a.chips, func(x, y pastedText) int { return strings.Index(text, x.label) - strings.Index(text, y.label) })
	next := m.nextImageNumber(text)
	for _, c := range a.chips {
		labelled := *c.image
		labelled.Number, labelled.Path = c.number, ""
		a.images = append(a.images, labelled)
	}
	if named.err != nil {
		m.commitError(m.sanitize(named.err.Error()))
		return attached{}, false
	}
	for i, p := range named.found {
		p.Image.Path = m.cfg.HideKeys(p.Image.Path)
		a.images = append(a.images, p.Image)
		chip := m.imageChip(next+i, p.Image)
		a.byPath = append(a.byPath, chip)
		a.listed = append(a.listed, chip.label)
		if note, ok := m.scaledNote(p); ok {
			a.listed = append(a.listed, note)
		}
	}
	a.last = max(highestNumber(a.chips), highestLabel(text))
	if len(named.found) > 0 {
		a.last = next + len(named.found) - 1
	}
	if err := m.cfg.Attach.Check(a.images); err != nil {
		m.commitError(m.sanitize(err.Error()))
		return attached{}, false
	}
	return a, true
}

func (m *model) commitAttached(listed []string) {
	if len(listed) == 0 {
		return
	}
	lines := make([][]span, 0, len(listed))
	for _, label := range listed {
		lines = append(lines, []span{{label, m.th.muted}})
	}
	m.commitInfo(lines...)
}
