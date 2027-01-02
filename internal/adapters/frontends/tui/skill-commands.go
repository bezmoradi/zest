package tui

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	skillAboutWidth = 80
	skillAboutFloor = 20
)

var (
	sentenceEnd = regexp.MustCompile(`[.!?]\s+\p{Lu}`)
	whenToUse   = regexp.MustCompile(`,? (?:when|whenever)\b`)
	clauseEnd   = regexp.MustCompile(`[,;:] | \(`)
	wordEnd     = regexp.MustCompile(` `)
)

type skillFailedMsg struct {
	name string
	err  error
}

var builtInNames = func() map[string]bool {
	names := map[string]bool{}
	for _, c := range slashCommands {
		name, _, _ := strings.Cut(strings.TrimPrefix(c.key, "/"), " ")
		names[name] = true
	}
	for _, s := range settingsTable {
		if s.reserved {
			names[s.typed()] = true
		}
	}
	return names
}()

func BuiltIn(name string) bool {
	return builtInNames[name]
}

func OwnName(name string) bool {
	return BuiltIn(name) || SettingName(name) || slices.Contains([]string{GuideName, exitWord, quitWord}, name)
}

func (m *model) skillCommand(line string) bool {
	_, _, ok := m.session.Skills.Command(line)
	return ok
}

func (m *model) runPrompt(line string, images []conversation.Image) func(context.Context) tea.Msg {
	runner := m.session.Runner
	name, arguments, ok := m.session.Skills.Command(line)
	if !ok {
		return func(ctx context.Context) tea.Msg {
			return runDoneMsg{end: runner.Run(ctx, agentdomain.Prompt{Text: line, ByUser: []string{line}, Images: images})}
		}
	}
	commands := m.session.SkillCommands
	return func(ctx context.Context) tea.Msg {
		text, err := commands.Expand(ctx, name, arguments)
		if err != nil {
			return skillFailedMsg{name: name, err: err}
		}
		return runDoneMsg{end: runner.Run(ctx, agentdomain.Prompt{Text: text, Typed: line, ByUser: []string{line}, Skill: name, Images: images})}
	}
}

func (m *model) onSkillFailed(msg skillFailedMsg) tea.Cmd {
	end := agentdomain.RunEnd{Reason: agentdomain.EndError}
	if errors.Is(msg.err, context.Canceled) {
		end.Reason = agentdomain.EndCancelled
	}
	cmd := m.onRunDone(end)
	m.commitError("couldn't start the skill " + m.reveal(msg.name) + ": " + m.errorText(msg.err))
	next := m.goOn(false, end.Reason != agentdomain.EndCancelled)
	m.notifyRunEnd(end)
	return tea.Batch(cmd, next)
}

func (m *model) commitSkillStarted(name string) {
	m.commitOutcome("loaded skill "+m.reveal(name)+m.session.Skills.Whose(name), asDone|fixedColors)
}

func (m *model) nameGuide() {
	if !m.guideAvailable() {
		return
	}
	unused, err := m.cfg.GuideUnused()
	if err != nil {
		m.commitWarning("couldn't check whether you have started the guide: " + m.errorText(err))
		return
	}
	if unused {
		m.commitTip("Not sure how to do something in Zest? Type `/" + GuideName + "` and your question")
	}
}

func (m *model) slashItems() []slashCommand {
	items := slices.Clip(listedCommands)
	for _, s := range settingsTable {
		if m.hasSetting(s) {
			items = append(items, m.settingItem(s))
		}
	}
	return slices.Concat(items, m.skillItems(), m.otherCommandItems())
}

func skillAbout(text string, room int) string {
	room = min(room, skillAboutWidth)
	if end := sentenceEnd.FindStringIndex(text); end != nil {
		text = text[:end[0]+1]
	}
	if at := whenToUse.FindStringIndex(text); at != nil && cellWidth(text[:at[0]]) >= skillAboutFloor {
		text = text[:at[0]]
	}
	text = strings.TrimSuffix(text, ".")
	if cellWidth(text) <= room {
		return text
	}
	if clause := lastWithin(text, clauseEnd, room); cellWidth(clause) >= skillAboutFloor {
		return clause
	}
	if words := lastWithin(text, wordEnd, room-1); words != "" {
		return words + ellipsis
	}
	return cellTruncate(text, room, ellipsis)
}

func lastWithin(text string, ends *regexp.Regexp, room int) string {
	out := ""
	for _, at := range ends.FindAllStringIndex(text, -1) {
		if cellWidth(text[:at[0]]) > room {
			break
		}
		out = text[:at[0]]
	}
	return out
}

func (m *model) skillItems() []slashCommand {
	var items []slashCommand
	for _, e := range m.session.Skills.Entries {
		if !e.Command {
			continue
		}
		name := m.typable(e.Name)
		items = append(items, slashCommand{
			key:   "/" + name + " [<arguments>]",
			about: m.sanitize(e.Description),
			fill:  "/" + name,
			skill: true,
		})
	}
	return items
}
