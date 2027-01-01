package tui

import (
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	inUseWord      = "in use"
	freeWord       = "free"
	providerChange = "`/provider` to change"
)

func (m *model) modelChoices() []settingChoice {
	return m.modelsWith(m.session.Info.Model)
}

func namesModel(key string) bool {
	return isHelperModel(key) || strings.HasPrefix(key, providerPrefix) && strings.HasSuffix(key, ".model")
}

func isHelperModel(key string) bool {
	return key == exploreModelKey || key == builderModelKey
}

func (m *model) helperInUse(key string) string {
	own := m.session.ExploreModel
	if key == builderModelKey {
		own = m.session.BuilderModel
	}
	inUse, _ := agentdomain.HelperModel(own, m.session.Info.Model)
	return inUse
}

func (m *model) helperChoices(s setting, saved string) []settingChoice {
	choices := m.modelsWith(m.helperInUse(s.key))
	if saved != "" && pickOf(choices, saved) < 0 {
		choices = append(choices, m.modelChoice(ModelChoice{ID: saved, Name: m.configuredName(saved)}))
	}
	return choices
}

func (m *model) modelsWith(inUse string) []settingChoice {
	choices := make([]settingChoice, 0, len(m.cfg.Models)+1)
	for _, c := range m.cfg.Models {
		choices = append(choices, m.modelChoice(c))
	}
	at := pickOf(choices, inUse)
	if at < 0 {
		at = len(choices)
		choices = append(choices, m.modelChoice(ModelChoice{ID: inUse, Name: m.configuredName(inUse)}))
	}
	row := &choices[at].row
	row.Text = withMark(row.Text, inUseWord)
	return choices
}

func modelNamed(choices []settingChoice, typed string) string {
	if pickOf(choices, typed) >= 0 {
		return typed
	}
	var ids []string
	for _, c := range choices {
		if strings.EqualFold(c.row.Name, typed) {
			ids = append(ids, c.value)
		}
	}
	if len(ids) != 1 {
		return typed
	}
	return ids[0]
}

func (m *model) modelOfList() string {
	if m.panel.kind == settingKey {
		return m.helperInUse(m.panel.key)
	}
	return m.session.Info.Model
}

func (m *model) modelChoice(c ModelChoice) settingChoice {
	return modelRow(m.reveal, c)
}

func modelRow(reveal func(text string) string, c ModelChoice) settingChoice {
	choice := choiceOf(c.ID, reveal(c.Name), reveal(c.About)).free(c.Free)
	choice.search = strings.ToLower(choice.row.Name + "\n" + reveal(c.ID))
	if c.Free {
		choice.search += "\n" + freeWord
	}
	return choice
}

func (c settingChoice) free(is bool) settingChoice {
	if is {
		c.row.Text = withMark(c.row.Text, freeWord)
	}
	return c
}

func (m *model) otherModels() string {
	s, _ := settingOfKey(m.panel.key, m.cfg.Provider)
	return "`" + m.settingItem(s).name() + " <id>` takes any other model of " + m.providerLabel(m.cfg.Provider)
}

func (m *model) filters() bool {
	p := m.panel
	return p.find != nil && p.scope == nil && (!p.listsModels() || p.find.typed() || m.readingModels || !m.modelsFit())
}

func (m *model) modelsFit() bool {
	p := m.panel
	if len(p.find.every) > m.approvalRoom() {
		return false
	}
	shown := choiceList(m.th, m.width, p.find.every, 0)
	shown.notes = m.panelFoot()
	head := titleLines(m.th, m.width, p.title, keysPick+separator+p.leaveKeys())
	head = m.underProvider(head, shown)
	shown.lines(m.choicesRoom(len(head)))
	return shown.fitted
}

func (p *settingsPanel) addNote(text string) {
	if p.note != "" {
		text = p.note + separator + text
	}
	p.note = text
}

func (p *settingsPanel) listsModels() bool {
	return p.scope == nil && !p.text && p.choosesModel()
}

func (p *settingsPanel) choosesModel() bool {
	return p.kind == settingModel || p.kind == settingKey && isHelperModel(p.key)
}

func (m *model) underProvider(head []string, models *list) []string {
	heading := titleLines(m.th.aboveList(), m.width, m.providerInUse(), providerChange)
	room := m.choicesRoom(len(head)+len(heading)) - len(models.notes)
	switch {
	case room < min(fewestRows, len(models.rows)):
		return head
	case models.roomy(room - 1):
		head = append(head, "")
	}
	return append(head, heading...)
}
