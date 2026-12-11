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
	next := m.afterRun(false)
	return tea.Batch(cmd, next, m.notifyRunEnd(end))
}

func (m *model) commitSkillStarted(name string) {
	m.commitInfo([]span{{glyphResult + " ", m.th.muted}, {"loaded skill ", m.th.muted}, {m.reveal(name), m.th.plain}})
}

func (m *model) slashItems() []slashCommand {
	items := slices.Clip(listedCommands)
	for _, e := range m.session.Skills.Entries {
		if !e.Command {
			continue
		}
		name := m.reveal(e.Name)
		items = append(items, slashCommand{
			key:   "/" + name + " [<arguments>]",
			about: "skill: " + m.sanitize(e.Description),
			fill:  "/" + name,
		})
	}
	return items
}

func (m *model) skillProblems() [][]span {
	var rows [][]span
	for _, e := range m.session.Skills.Entries {
		if e.Command {
			continue
		}
		name := m.reveal(e.Name)
		var why string
		switch {
		case BuiltIn(e.Name) && e.CommandOnly:
			why = "/" + name + " is Zest's own command, so the skill " + name + " can't be started with it, and as a command only, nothing can start it"
		case BuiltIn(e.Name):
			why = "/" + name + " is Zest's own command, so the skill " + name + " can't be started with it; Claude can still load the skill"
		default:
			why = "the skill " + name + " can't be started as a command: its name isn't lowercase letters, digits and single hyphens"
		}
		rows = append(rows, []span{{why, m.th.muted}})
	}
	return rows
}
