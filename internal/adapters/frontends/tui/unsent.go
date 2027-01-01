package tui

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	hintUnsentBack  = "what you hadn't sent is back in the input"
	privateNotBack  = "a private `!!` command you were typing as Zest ended isn't back, nor what you typed after it: Zest doesn't save those"
	hintUnsentWaits = "what you hadn't sent waits: Down on the empty input brings it back"
)

func unsentBack(waiting int) string {
	return hintUnsentBack + moreWaiting(waiting)
}

func moreWaiting(waiting int) string {
	switch waiting {
	case 0:
		return ""
	case 1:
		return "; 1 more waits: Down on the empty input"
	}
	return fmt.Sprintf("; %d more wait: Down on the empty input", waiting)
}

type leftDrafts struct {
	session Session
	saved   []session.Draft
	changed bool
}

func (m *model) keepUnsent() error {
	if m.session.KeepDrafts == nil {
		return nil
	}
	drafts := m.unsent()
	if len(drafts) == 0 && !m.savesDrafts() {
		return nil
	}
	if err := m.saveDrafts(drafts); err != nil {
		return fmt.Errorf("what you hadn't sent is lost: %w", err)
	}
	if left := m.leftBehind; left != nil && left.changed {
		return fmt.Errorf("what you hadn't sent is lost: this session has no prompt yet, so its text isn't saved, and another Zest has changed what waits in session %s", left.session.Info.ID)
	}
	return nil
}

func (m *model) savesDrafts() bool {
	return m.draftsSaved || m.leftBehind != nil
}

func (m *model) saveDrafts(drafts []draft) error {
	kept := m.keptDrafts(drafts)
	saved, err := m.session.KeepDrafts(kept)
	if err != nil {
		return err
	}
	m.draftsSaved = saved || m.draftsSaved && len(kept) == 0
	if m.leftBehind == nil {
		return nil
	}
	if saved {
		kept = nil
	}
	if _, err := m.leftBehind.replace(kept); err != nil {
		return err
	}
	if len(kept) == 0 {
		m.leftBehind = nil
	}
	return nil
}

func (l *leftDrafts) replace(drafts []session.Draft) (bool, error) {
	now, err := l.session.Drafts()
	l.changed = err == nil && !reflect.DeepEqual(now, l.saved)
	if err != nil || l.changed {
		return false, err
	}
	if _, err := l.session.KeepDrafts(drafts); err != nil {
		return false, err
	}
	l.saved, err = l.session.Drafts()
	return err == nil, err
}

func (m *model) unsent() []draft {
	stood := m.input.Value()
	m.flushTyped()
	waiting := make([]heldMsg, 0, len(m.waiting.keys))
	for _, k := range m.waiting.keys {
		waiting = append(waiting, heldMsg{msg: k.key, at: k.at})
	}
	m.waiting.keys = nil
	m.typeBehind(waiting)
	m.settlePictures()
	m.typeBehind(m.late)
	m.late = nil
	m.leaveOutLate(stood)
	m.unsteered()
	m.leaveCommand()
	if len(m.queued) > 0 {
		found := make([]stillNamed, 0, len(m.queued))
		for _, q := range m.queued {
			found = append(found, stillNamed{paths: agentdomain.PromptImagePaths(q.shown)})
		}
		m.giveQueueBack(found)
	}
	m.putDraftAway()
	if last := len(m.drafts) - 1; last >= 0 {
		m.drafts[last].cut = m.drafts[last].cut || m.lateCut
	}
	return m.drafts
}

func (m *model) settlePictures() {
	if m.pictures == 0 {
		return
	}
	pasted := false
	for _, job := range m.takePictureJobs() {
		job.stop()
		if pasted = job.text != ""; pasted {
			m.pasteText(job.text)
		}
	}
	behind := slices.DeleteFunc(m.held, func(h heldMsg) bool { return !typedByUser(h.msg) })
	m.held = nil
	if !pasted && len(behind) > 0 && m.input.Value() != "" {
		m.insertTyped("\n")
	}
	m.typeBehind(behind)
}

func (m *model) typeBehind(typed []heldMsg) {
	m.input.Focus()
	var text strings.Builder
	write := func() {
		behind := unixLineEndings(text.String())
		text.Reset()
		if m.input.Value() == "" {
			behind = strings.TrimLeft(behind, "\n")
		}
		if behind != "" {
			m.insertTyped(behind)
		}
	}
	for i, h := range typed {
		switch msg := h.msg.(type) {
		case tea.PasteMsg:
			write()
			m.pasteText(pastedForm(msg.Content))
		case tea.KeyPressMsg:
			if typedText, ok := m.unsentText(typed, i); ok {
				text.WriteString(typedText)
				continue
			}
			write()
			if key, edits := m.editorKey(msg); edits && !m.deletes(strokeOf(key)) {
				m.updateInput(key)
			}
		}
	}
	write()
}

func (m *model) unsentText(typed []heldMsg, i int) (string, bool) {
	k, ok := typed[i].msg.(tea.KeyPressMsg)
	if !ok {
		return "", false
	}
	switch m.actionOf(k) {
	case screen.QueuePrompt, screen.NewLine:
		return "\n", true
	}
	switch strokeOf(k) {
	case "tab":
		if i > 0 && typed[i].at.Sub(typed[i-1].at) < burstGap || i+1 < len(typed) && typed[i+1].at.Sub(typed[i].at) < burstGap {
			return "\t", true
		}
		return "", true
	}
	return burstText(k)
}

func (m *model) waitingTexts() []draft {
	var texts []draft
	for _, q := range slices.Concat(m.steering, m.queued) {
		texts = append(texts, draft{
			text: m.asTyped(q), chips: slices.Concat(q.pastes, q.att.chips), named: q.att.byPath, paths: agentdomain.PromptImagePaths(q.shown),
		})
	}
	return slices.Concat(texts, m.drafts, m.asideDrafts(), m.inputDrafts())
}

func (m *model) promptSent() {
	m.cleared = nil
	m.saveWaiting()
}

func (m *model) saveWaiting() {
	if !m.savesDrafts() {
		return
	}
	if err := m.saveDrafts(m.waitingTexts()); err != nil {
		m.commitWarning("couldn't update what you hadn't sent, so it comes back when this session opens again: " + m.errorText(err))
	}
}

func (m *model) leaveUnsent(old Session, purpose openPurpose) {
	if old.KeepDrafts == nil || len(m.drafts) == 0 && !m.savesDrafts() {
		return
	}
	if purpose == openFork {
		m.takeUnsentToFork(old)
		return
	}
	kept := m.keptDrafts(m.drafts)
	saved, err := old.KeepDrafts(kept)
	m.draftsSaved = false
	if left := m.leftBehind; err == nil && left != nil && (saved || left.session.Info.ID == m.session.Info.ID) {
		if saved {
			kept = nil
		}
		var replaced bool
		if replaced, err = left.replace(kept); err == nil {
			m.leftBehind = nil
		}
		if replaced && !saved {
			m.keepOnlyPrivate()
		}
	}
	switch {
	case err != nil:
		m.commitWarning("couldn't keep what you hadn't sent in session " + m.reveal(old.Info.ID) + ", so it comes along: " + m.errorText(err))
	case saved:
		m.keepOnlyPrivate()
		m.commitInfo([]cell{{"what you hadn't sent waits in session ", asDetail}, {m.reveal(old.Info.ID), asValue}})
	}
}

func (m *model) takeUnsentToFork(old Session) {
	if !m.draftsSaved {
		return
	}
	saved, err := old.Drafts()
	if err == nil {
		m.leftBehind = &leftDrafts{session: old, saved: saved}
		err = m.saveDrafts(m.waitingTexts())
	}
	if err != nil {
		m.commitWarning("couldn't move what you hadn't sent out of session " + m.reveal(old.Info.ID) + ", so it comes back there too: " + m.errorText(err))
	}
}

func (m *model) stillNamed(images []pastedText, paths []string) []pastedText {
	var named []pastedText
	for _, i := range images {
		if slices.ContainsFunc(paths, func(path string) bool { return m.cfg.HideKeys(path) == i.image.Path }) {
			named = append(named, i)
		}
	}
	return named
}

func (m *model) keptDrafts(drafts []draft) []session.Draft {
	kept := make([]session.Draft, 0, len(drafts))
	for _, d := range drafts {
		kept = append(kept, m.keptDraft(d))
	}
	return kept
}

func (m *model) keptDraft(d draft) session.Draft {
	kept := session.Draft{Text: m.cfg.HideKeys(d.text), Cut: d.cut}
	for _, path := range d.paths {
		kept.Paths = append(kept.Paths, m.cfg.HideKeys(path))
	}
	for _, c := range d.named {
		kept.Named = append(kept.Named, m.keptImage(c))
	}
	for _, c := range d.chips {
		label := m.cfg.HideKeys(c.label)
		switch {
		case !strings.Contains(kept.Text, label):
		case c.image == nil:
			kept.Pastes = append(kept.Pastes, session.DraftPaste{Label: label, Text: m.cfg.HideKeys(c.text)})
		default:
			kept.Images = append(kept.Images, m.keptImage(c))
		}
	}
	return kept
}

func (m *model) keptImage(c pastedText) session.DraftImage {
	img := *c.image
	img.Name, img.Number = m.cfg.HideKeys(img.Name), c.number
	return session.DraftImage{Label: m.cfg.HideKeys(c.label), Image: img}
}

func (m *model) bringBackUnsent(o *openingSession) tea.Cmd {
	if !m.session.Resumed || o.purpose == openFork || m.session.Drafts == nil {
		return nil
	}
	kept, err := m.session.Drafts()
	if err != nil {
		m.commitWarning("couldn't bring back what you hadn't sent: " + m.errorText(err))
		return nil
	}
	if len(kept) == 0 {
		return nil
	}
	drafts := make([]draft, 0, len(kept)+len(m.drafts))
	lookups := make([]pictureLookup, 0, len(kept))
	for _, k := range kept {
		d := openedDraft(k)
		drafts = append(drafts, d)
		lookups = append(lookups, pictureLookup{text: d.text, unlabeled: d.named})
	}
	if o.then == thenLeave {
		m.draftsSaved = true
		m.drafts = append(drafts, m.drafts...)
		return nil
	}
	return m.lookUpPictures(lookups, func(found []stillNamed) tea.Cmd {
		m.draftsSaved = true
		for i := range drafts {
			drafts[i].settle(found[i])
		}
		return m.showUnsent(o, drafts)
	})
}

func (m *model) showUnsent(o *openingSession, drafts []draft) tea.Cmd {
	m.warnHiddenDrafts(drafts)
	m.sayLateCut(drafts)
	if m.input.Value() != "" || len(m.typed) > 0 || len(m.drafts) > 0 {
		m.drafts = append(drafts, m.drafts...)
		return m.setHint(hintUnsentWaits, false)
	}
	m.drafts = drafts
	m.backToDraft()
	o.then = thenNothing
	m.pasted = m.arrived
	return m.setHint(unsentBack(len(m.drafts)), false)
}

func (m *model) leaveOutLate(stood string) {
	if left, cut := agentdomain.WithoutLatePrivate(stood, m.input.Value()); cut {
		m.setInput(left)
		m.lateCut = true
	}
}

func (m *model) sayLateCut(drafts []draft) {
	cut := false
	for i := range drafts {
		cut = cut || drafts[i].cut
		drafts[i].cut = false
	}
	if cut {
		m.commitWarning(privateNotBack)
	}
}

func (d *draft) settle(found stillNamed) {
	if len(d.named) == 0 {
		return
	}
	gone := chipsAt(d.named, found.gone)
	d.paths = slices.DeleteFunc(d.paths, func(path string) bool {
		return !slices.Contains(found.paths, path) && slices.ContainsFunc(d.named, func(c pastedText) bool { return c.image.Path == path })
	})
	d.text = withLabels(d.text, gone)
	d.chips = append(d.chips, gone...)
}

func openedDraft(k session.Draft) draft {
	d := draft{text: k.Text, paths: k.Paths, named: openedImages(k.Named), cut: k.Cut}
	for _, p := range k.Pastes {
		d.chips = append(d.chips, pastedText{label: p.Label, text: p.Text})
	}
	d.chips = append(d.chips, openedImages(k.Images)...)
	return d
}

func openedImages(images []session.DraftImage) []pastedText {
	chips := make([]pastedText, 0, len(images))
	for _, i := range images {
		img := i.Image
		chips = append(chips, pastedText{label: i.Label, text: i.Label, image: &img, number: img.Number})
	}
	return chips
}
