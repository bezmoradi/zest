package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	promptsCommandName = "/prompts"
	promptsAdd         = "add"
	promptsEdit        = "edit"
	promptsUsage       = "usage: `" + promptsCommandName + " [add <text>|edit <name>]`"
	promptsAddUsage    = "usage: `" + promptsCommandName + " add <text>`, such as `" + promptsCommandName + " add Fix the failing tests`"
	promptsEditUsage   = "usage: `" + promptsCommandName + " edit <name>`; `" + promptsCommandName + "` lists the names"

	promptAddLabel     = "Add a prompt"
	promptEditLabel    = "Edit a prompt"
	promptRemoveLabel  = "Remove a prompt"
	promptTypeKeys     = keysFilter + separator
	promptPickKeys     = keysMove + separator + keysToInput
	promptEditKeys     = keysMove + separator + keysEnterTo + "edit it in the input"
	promptRemoveKeys   = keysMove + separator + keysChoose
	promptCloseKeys    = separator + keysClose
	promptClearKeys    = separator + keysClear
	promptBackKeys     = separator + keysBack
	promptNameTitle    = "Name the prompt"
	promptNameKeys     = "letters, digits, spaces, - and _ · Ctrl+U to clear" + separator + keysSaveBack
	promptNameRule     = "a name is " + promptNameShape
	promptNoImages     = "a saved prompt holds text only: take the image out, or write its path as @path, which attaches it when you send the prompt"
	promptNotAsText    = "it holds characters the input can't show as they are, or Zest's API key; change the file itself"
	promptTooManyLines = "it has more lines than the input holds; change the file itself"
	promptChanged      = "its file changed since its text went into the input"
	promptChangedNow   = "its file changed while this question was open"
	promptNotFromHere  = "this text didn't start from what its file holds"
	promptStay         = "stay"
	promptGo           = "go"

	promptStartCells = 400
	promptFieldMax   = 200
	rowsBeforeFolder = 8
)

type promptStep int

const (
	promptPick promptStep = iota
	promptPickEdit
	promptPickRemove
	promptName
	promptReplaceAdd
	promptReplaceEdit
	promptRemove
)

type promptRow struct {
	name   string
	about  string
	search string
	saved  savedPrompt
	next   promptStep
}

type savedPrompts struct {
	step       promptStep
	rows       []promptRow
	filter     lineField
	note       string
	folderNote bool
	text       string
	chosen     savedPrompt
	changed    bool
	loaded     *loadedPrompt
}

type loadedPrompt struct {
	file string
	text string
}

func (m *model) promptFolder() promptFolder {
	return promptFolder{path: m.cfg.PromptFolder, plainWrite: m.cfg.PlainWrite}
}

func (m *model) promptsCommand(expanded string) {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(expanded), promptsCommandName))
	word := ""
	if fields := strings.Fields(rest); len(fields) > 0 {
		word = fields[0]
	}
	behind := strings.TrimPrefix(rest, word)
	switch word {
	case "":
		m.openPrompts(promptPick)
	case promptsAdd:
		m.addPrompt(strings.TrimSpace(behind))
	case promptsEdit:
		name, text, _ := strings.Cut(behind, "\n")
		m.editPrompt(strings.TrimSpace(name), text)
	default:
		m.commitError(promptsUsage)
	}
}

func (m *model) openPrompts(step promptStep) bool {
	prompts, err := m.promptFolder().list()
	if err != nil {
		m.commitError(m.errorText(err))
		return false
	}
	if m.panel == nil || m.panel.saved == nil {
		m.panel = &settingsPanel{direct: true, editing: true, saved: &savedPrompts{}}
	}
	p := m.panel
	s := p.saved
	s.step, s.rows, s.filter = step, nil, lineField{words: true, limit: filterMax}
	p.pick, p.top, p.text, p.problem = 0, 0, false, ""
	for _, saved := range prompts {
		s.rows = append(s.rows, m.promptRow(saved))
	}
	folder := shortPath(m.reveal(m.cfg.PromptFolder), m.home)
	s.note, s.folderNote = "saved as "+promptFileSuffix+" files in "+folder, true
	if len(prompts) == 0 {
		s.folderNote = false
		s.note = "no saved prompts yet: `" + promptsCommandName + " add <text>` saves one, and so does a " + promptFileSuffix + " file in " + folder
	}
	if step != promptPick {
		return true
	}
	s.rows = append(s.rows, promptRow{name: promptAddLabel, next: promptName})
	if len(prompts) > 0 {
		s.rows = append(s.rows, promptRow{name: promptEditLabel, next: promptPickEdit}, promptRow{name: promptRemoveLabel, next: promptPickRemove})
	}
	return true
}

func (m *model) promptRow(saved savedPrompt) promptRow {
	about := m.promptStart(saved.text)
	search := strings.ToLower(strings.Join(strings.Fields(m.prose(saved.text)), " "))
	if saved.problem != "" {
		about = m.unusablePrompt(saved)
		search = ""
	}
	return promptRow{name: m.revealLine(saved.name), about: about, search: search, saved: saved}
}

func (m *model) promptStart(text string) string {
	return cellTruncate(strings.Join(strings.Fields(m.prose(text)), " "), promptStartCells, ellipsis)
}

func (m *model) unusablePrompt(saved savedPrompt) string {
	return "can't be used: " + m.sanitize(saved.problem)
}

func (s *savedPrompts) shown() []promptRow {
	typed := wordsTyped(s.filter.text())
	if len(typed) == 0 {
		return s.rows
	}
	var named, holding []promptRow
	for _, r := range s.rows {
		switch {
		case holdsWords(strings.ToLower(r.name), typed):
			named = append(named, r)
		case holdsWords(strings.ToLower(r.name)+"\n"+r.search, typed):
			holding = append(holding, r)
		}
	}
	return append(named, holding...)
}

func (s *savedPrompts) picking() bool {
	return s.step == promptPick || s.step == promptPickEdit || s.step == promptPickRemove
}

func (m *model) promptsKey(k tea.KeyPressMsg) {
	p := m.panel
	s := p.saved
	stroke := strokeOf(k)
	switch {
	case stroke == "esc" || stroke == "ctrl+c":
		m.promptsBack()
	case s.step == promptName && stroke == "enter":
		m.nameTyped(strings.TrimSpace(p.field.text()))
	case s.step == promptName:
		p.field.key(k)
		p.problem = ""
	case s.picking():
		m.promptListKey(stroke, k)
	case stroke == "enter":
		m.promptAnswered(p.choices[p.pick].value == promptGo)
	default:
		p.pick, _ = moved(stroke, p.pick, len(p.choices))
	}
}

func (m *model) promptListKey(stroke string, k tea.KeyPressMsg) {
	p := m.panel
	s := p.saved
	rows := s.shown()
	if pick, ok := moved(stroke, p.pick, len(rows)); ok {
		p.pick, p.problem = pick, ""
		return
	}
	switch stroke {
	case "enter":
		if len(rows) > 0 {
			m.promptPicked(rows[p.pick])
		}
	default:
		before := s.filter.text()
		s.filter.key(k)
		if s.filter.text() != before {
			m.promptsFiltered()
		}
	}
}

func (m *model) promptsFiltered() {
	m.panel.pick, m.panel.top, m.panel.problem = 0, 0, ""
}

func (m *model) promptsPasted(text string) {
	p := m.panel
	switch {
	case p.saved.picking():
		p.saved.filter.insert(text)
		m.promptsFiltered()
	case p.saved.step == promptName:
		p.field.insert(text)
		p.problem = ""
	}
}

func (m *model) promptsBack() {
	s := m.panel.saved
	switch s.step {
	case promptPick, promptPickEdit, promptPickRemove:
		switch {
		case s.filter.text() != "":
			s.filter.set("")
			m.promptsFiltered()
		case s.step == promptPick:
			m.panel = nil
		default:
			m.relistPrompts(promptPick)
		}
	case promptName:
		m.panel = nil
		m.addToInput(s.text)
	case promptReplaceAdd:
		m.askPromptName(m.panel.field.text())
	case promptReplaceEdit:
		m.panel = nil
		m.commandToInput(editLine(s.chosen.name, s.text), s.loaded)
	case promptRemove:
		m.relistPrompts(promptPickRemove)
	}
}

func (m *model) relistPrompts(step promptStep) {
	if !m.openPrompts(step) {
		m.panel = nil
	}
}

func editLine(name, text string) string {
	return promptsCommandName + " " + promptsEdit + " " + name + "\n" + text
}

func (m *model) commandToInput(line string, loaded *loadedPrompt) {
	m.freeInput()
	m.setInput(line)
	m.loaded, m.menuClosed = loaded, m.input.Value()
}

func (m *model) addToInput(text string) {
	m.commandToInput(promptsCommandName+" "+promptsAdd+" ", nil)
	m.pasteText(text)
}

func (m *model) promptPicked(row promptRow) {
	p := m.panel
	s := p.saved
	switch {
	case row.next == promptName:
		m.panel = nil
		m.addToInput("")
	case row.next != promptPick:
		m.relistPrompts(row.next)
	case s.step == promptPickRemove && row.saved.folder:
		p.problem = row.name + " is a folder; delete it by hand"
	case s.step == promptPickRemove:
		s.step, s.chosen = promptRemove, row.saved
		m.askAboutPrompt("Remove "+row.name+"?", cancelLabel, removeLabel, "this deletes "+shortPath(m.revealLine(row.saved.file), m.home))
	case row.saved.problem != "":
		p.problem = row.name + " " + row.about
	case s.step == promptPickEdit:
		if problem := m.promptToEdit(row.saved); problem != "" {
			p.problem = problem
		}
	default:
		m.panel = nil
		m.insertPrompt(row.saved.text)
	}
}

func (m *model) insertPrompt(text string) {
	m.input.MoveToEnd()
	text = m.prose(text)
	if m.hasText() {
		m.insertTyped(betweenTexts)
	} else {
		m.insertTyped(strings.TrimSuffix(m.asMessage(text), text))
	}
	m.pasteText(text)
	m.menuClosed = m.input.Value()
}

func (m *model) promptToEdit(saved savedPrompt) string {
	shown := m.revealLine(saved.name)
	if saved.problem != "" {
		return shown + " " + m.unusablePrompt(saved)
	}
	if m.prose(saved.text) != saved.text {
		return shown + " can't be edited here: " + promptNotAsText
	}
	line := editLine(saved.name, saved.text)
	if _, rest := cutLines(line, inputMaxLines); rest != "" {
		return shown + " can't be edited here: " + promptTooManyLines
	}
	m.panel = nil
	m.commandToInput(line, &loadedPrompt{file: saved.file, text: saved.text})
	return ""
}

func (m *model) askAboutPrompt(title, stay, leave, note string) {
	p := m.panel
	p.title, p.note, p.problem, p.text, p.saved.changed = title, note, "", false, false
	p.choices = []settingChoice{choiceOf(promptStay, stay), choiceOf(promptGo, leave)}
	p.pick, p.top = 0, 0
}

func (m *model) addPrompt(text string) {
	if text == "" {
		m.commitError(promptsAddUsage)
		return
	}
	if problem := promptUnsavable(text); problem != "" {
		m.commitError(problem)
		m.addToInput(text)
		return
	}
	prompts, err := m.promptFolder().list()
	if err != nil {
		m.commitError(m.errorText(err))
		m.addToInput(text)
		return
	}
	m.panel = &settingsPanel{direct: true, editing: true, saved: &savedPrompts{text: text}}
	m.askPromptName(suggestedPromptName(text, prompts))
}

func promptUnsavable(text string) string {
	if imageLabels.MatchString(text) {
		return promptNoImages
	}
	if problem := promptTextProblem(text + promptFileEnd); problem != "" {
		return "this text can't be saved: " + problem
	}
	return ""
}

func (m *model) askPromptName(name string) {
	p := m.panel
	p.saved.step = promptName
	p.title, p.note, p.problem, p.text = promptNameTitle, "", "", true
	p.field = lineField{limit: promptFieldMax}
	p.field.set(name)
}

func (m *model) nameTyped(name string) {
	p := m.panel
	s := p.saved
	if !validPromptName(name) {
		p.problem = promptNameRule
		return
	}
	folder := m.promptFolder()
	prompts, err := folder.list()
	if err != nil {
		p.problem = m.errorText(err)
		return
	}
	taken, ok := promptNamed(prompts, name)
	switch {
	case ok && taken.folder:
		p.problem = m.revealLine(taken.name) + promptFileSuffix + " is a folder; choose another name"
	case ok:
		s.step, s.chosen = promptReplaceAdd, taken
		m.askAboutPrompt("Replace "+m.revealLine(taken.name)+"?", "choose another name", "replace it", "")
	default:
		if err := folder.create(name, s.text); err != nil {
			p.problem = m.errorText(err)
			return
		}
		m.panel = nil
		m.promptDone("saved", name)
	}
}

func (m *model) promptDone(what, name string) {
	m.commitDone([]cell{{what + " prompt ", asDetail}, {m.revealLine(name), asValue | exact}})
}

func (m *model) promptAnswered(yes bool) {
	p := m.panel
	s := p.saved
	if !yes {
		m.promptsBack()
		return
	}
	folder := m.promptFolder()
	now, changed, err := folder.changed(s.chosen)
	if err != nil {
		p.problem = m.errorText(err)
		return
	}
	if changed {
		s.chosen = now
		m.askAboutPrompt(p.title, p.choices[0].row.Name, p.choices[1].row.Name, promptChangedNow)
		s.changed = true
		return
	}
	if s.step == promptRemove {
		if err := folder.remove(s.chosen.file); err != nil {
			p.problem = m.errorText(err)
			return
		}
		m.promptDone("removed", s.chosen.name)
		m.relistPrompts(promptPick)
		return
	}
	if err := folder.replace(s.chosen.file, s.text); err != nil {
		p.problem = m.errorText(err)
		return
	}
	m.panel = nil
	m.promptDone("replaced", s.chosen.name)
}

func (m *model) editPrompt(name, text string) {
	if name == "" {
		m.commitError(promptsEditUsage)
		return
	}
	loaded := m.loaded
	problem := m.editNamed(name, text)
	if problem == "" {
		return
	}
	m.commitError(problem)
	if strings.TrimSpace(text) != "" {
		m.commandToInput(editLine(name, text), loaded)
	}
}

func (m *model) editNamed(name, text string) string {
	folder := m.promptFolder()
	prompts, err := folder.list()
	if err != nil {
		return m.errorText(err)
	}
	saved, ok := promptNamed(prompts, name)
	if !ok {
		return m.unknownPrompt(name, prompts)
	}
	if strings.TrimSpace(text) == "" {
		return m.promptToEdit(saved)
	}
	if problem := promptUnsavable(text); problem != "" {
		return problem
	}
	if saved.folder {
		return m.revealLine(saved.name) + " " + m.unusablePrompt(saved)
	}
	known := m.loaded != nil && m.loaded.file == saved.file
	if saved.problem != "" || !known || m.loaded.text != saved.text {
		note := promptChanged
		if !known {
			note = promptNotFromHere
		}
		m.panel = &settingsPanel{direct: true, editing: true, saved: &savedPrompts{step: promptReplaceEdit, text: text, chosen: saved, loaded: m.loaded}}
		m.askAboutPrompt("Replace "+m.revealLine(saved.name)+"?", "go back to your text", "replace it", note)
		return ""
	}
	if err := folder.replace(saved.file, text); err != nil {
		return m.errorText(err)
	}
	m.promptDone("saved", saved.name)
	return ""
}

func (m *model) unknownPrompt(name string, prompts []savedPrompt) string {
	names := make([]string, 0, len(prompts))
	for _, p := range prompts {
		if validPromptName(p.name) {
			names = append(names, p.name)
		}
	}
	refused := "no saved prompt is named " + m.revealLine(name)
	if near, ok := conversation.Closest(name, names); ok {
		return refused + "; did you mean " + m.revealLine(near) + "?"
	}
	return refused + "; `" + promptsCommandName + "` lists them"
}

func (m *model) promptsLines() []string {
	s := m.panel.saved
	switch {
	case s.picking():
		return m.promptListLines()
	case s.step == promptName:
		return m.promptNameLines()
	}
	return m.promptQuestionLines()
}

func (m *model) withPromptProblem(lines []string) []string {
	if m.panel.problem == "" {
		return lines
	}
	return append(lines, problemRows(m.th, m.panel.problem, m.width)...)
}

func (m *model) promptListLines() []string {
	th, p := m.th, m.panel
	s := p.saved
	title, keys, leave := "", promptPickKeys, promptCloseKeys
	switch s.step {
	case promptPickEdit:
		title, keys, leave = promptEditLabel, promptEditKeys, promptBackKeys
	case promptPickRemove:
		title, keys, leave = promptRemoveLabel, promptRemoveKeys, promptBackKeys
	}
	rows := s.shown()
	switch {
	case len(rows) > 0:
	case s.filter.text() != "":
		return m.noMatchLines(title, &s.filter, "prompt", "", 0)
	default:
		lines := titleLines(th.aboveList(), m.width, title, keysBack)
		return append(lines, m.visibleChoices(&list{th: th.inList(), width: m.width, notes: noteLines(th, m.width, s.note)}, len(lines))...)
	}
	lines := titleLines(th.aboveList(), m.width, title, promptTypeKeys+keys+leave)
	if s.filter.text() != "" {
		lines = filterTitle(th.aboveList(), m.width, title, &s.filter, keys+promptClearKeys)
	}
	shown := &list{th: th.inList(), width: m.width, pick: p.pick, cut: true}
	for _, r := range rows {
		row := screen.Record{Name: r.name}
		if r.about != "" {
			row.Text = details(r.about)
		}
		shown.rows = append(shown.rows, row)
	}
	shown.notes = noteLines(th, m.width, s.note)
	if s.folderNote && m.approvalRoom()-len(lines)-len(shown.notes) < min(len(rows), rowsBeforeFolder) {
		shown.notes = nil
	}
	return m.withPromptProblem(append(lines, m.visibleChoices(shown, len(lines))...))
}

func (m *model) promptNameLines() []string {
	th, p := m.th, m.panel
	lines := titleLines(th, m.width, p.title, promptNameKeys)
	lines = append(lines, fit(spans(span{sideMargin, th.plain}, span{m.promptStart(p.saved.text), th.muted}), m.width))
	lines = append(lines, p.field.line(th, m.width))
	return m.withPromptProblem(lines)
}

func (m *model) promptQuestionLines() []string {
	th, p := m.th, m.panel
	chosen := p.saved.chosen
	lines := titleLines(th.aboveList(), m.width, p.title, keysPickBack)
	if p.note != "" {
		lines = append(lines, noteLines(th, m.width, p.note)...)
	}
	if p.saved.step != promptRemove || p.saved.changed {
		holds := "it now holds: " + m.promptStart(chosen.text)
		if chosen.problem != "" {
			holds = "it " + m.unusablePrompt(chosen)
		}
		lines = append(lines, fit(spans(span{sideMargin, th.plain}, span{holds, th.muted}), m.width))
	}
	lines = append(lines, choiceList(th, m.width, p.choices, p.pick).whole()...)
	return m.withPromptProblem(lines)
}
