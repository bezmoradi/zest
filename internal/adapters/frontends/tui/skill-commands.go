package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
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

func (m *model) skillCommand(line string) bool {
	_, _, ok := m.session.Skills.Command(line)
	return ok
}

func (m *model) runPrompt(line string, images []conversation.Image) func(context.Context) tea.Msg {
	runner := m.session.Runner
	name, arguments, ok := m.session.Skills.Command(line)
	if !ok {
		return func(ctx context.Context) tea.Msg {
			return runDoneMsg{end: runner.Run(ctx, agentdomain.Prompt{Text: line, Images: images})}
		}
	}
	commands := m.session.SkillCommands
	return func(ctx context.Context) tea.Msg {
		text, err := commands.Expand(ctx, name, arguments)
		if err != nil {
			return skillFailedMsg{name: name, err: err}
		}
		return runDoneMsg{end: runner.Run(ctx, agentdomain.Prompt{Text: text, Typed: line, Skill: name, Images: images})}
	}
}

func (m *model) onSkillFailed(msg skillFailedMsg) tea.Cmd {
	cmd := m.onRunDone()
	m.commitError("couldn't start the skill " + m.reveal(msg.name) + ": " + m.sanitize(msg.err.Error()))
	end := agentdomain.RunEnd{Reason: agentdomain.EndError}
	if errors.Is(msg.err, context.Canceled) {
		end.Reason = agentdomain.EndCancelled
	}
	next := m.goOn(false, end.Reason != agentdomain.EndCancelled)
	m.notifyRunEnd(end)
	return tea.Batch(cmd, next)
}

func (m *model) commitSkillStarted(name string) {
	m.commitInfo([]span{{glyphResult + " ", m.th.muted}, {"loaded skill ", m.th.muted}, {m.reveal(name), m.th.plain}, {m.session.Skills.Whose(name), m.th.muted}})
}

func (m *model) slashItems() []slashCommand {
	items := slices.Clip(listedCommands)
	for _, s := range settingsTable {
		items = append(items, m.settingItem(s))
	}
	return append(items, m.skillItems()...)
}

func (m *model) skillItems() []slashCommand {
	var items []slashCommand
	for _, e := range m.session.Skills.Entries {
		if !e.Command {
			continue
		}
		name := m.reveal(e.Name)
		items = append(items, slashCommand{
			key:   "/" + name + " [<arguments>]",
			about: m.sanitize(e.Description),
			fill:  "/" + name,
			skill: true,
		})
	}
	return items
}

func (m *model) skillProblems() []string {
	var problems []string
	for _, e := range m.session.Skills.Entries {
		if !e.Command && BuiltIn(e.Name) {
			problems = append(problems, agentdomain.SkillClash(m.reveal(e.Name), e.CommandOnly))
		}
	}
	return problems
}
