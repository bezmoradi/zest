package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	hintUnsentBack  = "what you hadn't sent is back in the input"
	hintUnsentWaits = "what you hadn't sent waits: Down on the empty input brings it back"
)

func (m *model) keepUnsent() error {
	if m.session.KeepDrafts == nil {
		return nil
	}
	drafts := m.unsent()
	if len(drafts) == 0 {
		return nil
	}
	if err := m.session.KeepDrafts(drafts); err != nil {
		return fmt.Errorf("keep the text you hadn't sent: %w", err)
	}
	return nil
}

func (m *model) unsent() []session.Draft {
	m.flushTyped()
	m.unsteered()
	if len(m.queued) > 0 {
		found := make([]stillNamed, 0, len(m.queued))
		for _, q := range m.queued {
			found = append(found, stillNamed{paths: agentdomain.PromptImagePaths(q.shown)})
		}
		m.giveQueueBack(found)
	}
	m.putDraftAway()
	var kept []session.Draft
	for _, d := range m.drafts {
		if !d.cleared {
			kept = append(kept, m.keptDraft(d))
		}
	}
	return kept
}

func (m *model) keptDraft(d draft) session.Draft {
	kept := session.Draft{Text: m.cfg.HideKeys(d.text)}
	for _, path := range d.paths {
		kept.Paths = append(kept.Paths, m.cfg.HideKeys(path))
	}
	for _, c := range d.chips {
		if !strings.Contains(d.text, c.label) {
			continue
		}
		label := m.cfg.HideKeys(c.label)
		if c.image == nil {
			kept.Pastes = append(kept.Pastes, session.DraftPaste{Label: label, Text: m.cfg.HideKeys(c.text)})
			continue
		}
		img := *c.image
		img.Name, img.Number = m.cfg.HideKeys(img.Name), c.number
		kept.Images = append(kept.Images, session.DraftImage{Label: label, Image: img})
	}
	return kept
}

func (m *model) bringBackUnsent(o *openingSession) tea.Cmd {
	if !m.session.Resumed || o.purpose == openFork || o.then == "ctrl+d" || m.session.Drafts == nil {
		return nil
	}
	kept, err := m.session.Drafts()
	if err != nil {
		m.commitWarning("couldn't bring back what you hadn't sent: " + m.sanitize(err.Error()))
		return nil
	}
	if len(kept) == 0 {
		return nil
	}
	drafts := make([]draft, 0, len(kept)+len(m.drafts))
	for _, k := range kept {
		drafts = append(drafts, openedDraft(k))
	}
	hint := hintUnsentWaits
	if m.input.Value() == "" && len(m.typed) == 0 && len(m.drafts) == 0 {
		m.drafts = drafts
		m.backToDraft()
		o.then, m.pasted = "", m.arrived
		hint = hintUnsentBack
	} else {
		m.drafts = append(drafts, m.drafts...)
	}
	if err := m.session.KeepDrafts(nil); err != nil {
		m.commitWarning(m.sanitize(err.Error()))
	}
	return m.setHint(hint, false)
}

func openedDraft(k session.Draft) draft {
	d := draft{text: k.Text, paths: k.Paths}
	for _, p := range k.Pastes {
		d.chips = append(d.chips, pastedText{label: p.Label, text: p.Text})
	}
	for _, i := range k.Images {
		img := i.Image
		d.chips = append(d.chips, pastedText{label: i.Label, text: i.Label, image: &img, number: img.Number})
	}
	return d
}
