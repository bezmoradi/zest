package domain

import (
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

func (r ApprovalRequest) HookQuestion() string {
	return strings.Join(r.HookAsks, detailSeparator)
}

func (r ApprovalRequest) Flags() []string {
	return slices.Concat(r.HookAsks, r.Warnings)
}

func (d Decision) AfterHooksAsked(question string) Decision {
	switch d.Source {
	case SourceUser:
		if !d.Prompted {
			return d
		}
	case SourceNoChannel, SourceCancelled:
	default:
		return d
	}
	if question == "" {
		return d
	}
	d.HookQuestion, d.Reason = question, AsksAlso(d.Reason, question)
	if d.Source == SourceNoChannel {
		d.Detail, d.Asked = AsksAlso(d.Detail, question), asks.Kind{}
	}
	return d
}

func (a Action) OnlyHooksAsk() bool {
	switch a.Kind {
	case ActionCommand, ActionEdit, ActionMCP, ActionExtension, ActionRead, ActionSearch:
		return false
	}
	return true
}

func (a Action) AskedCall() (call, text string) {
	switch a.Kind {
	case ActionSkill:
		return strings.TrimSpace("skill " + a.Skill.Name + " " + a.Skill.File), ""
	case ActionShell:
		return a.Shell.asked(a.Tool), ""
	case ActionToolbox:
		return a.Toolbox.asked(), ""
	case ActionNotes:
		return a.Tool, a.Notes
	case ActionExplore:
		return a.HelperLabel(), a.Question
	case ActionQuestion:
		return a.Tool, a.questionText()
	case ActionBuild:
		return a.Tool, a.buildText()
	case ActionBuildMessage:
		return a.Tool, a.Task
	case ActionBuildDiff:
		return strings.TrimSpace(a.Tool + " " + a.DiffPath), ""
	}
	return a.Tool, ""
}

func (a Action) questionText() string {
	lines := []string{a.Question}
	for _, c := range a.Choices.List() {
		lines = append(lines, "- "+c.Line())
	}
	return strings.Join(lines, "\n")
}

func (c QuestionChoice) Line() string {
	if c.Detail == "" {
		return c.Text
	}
	return c.Text + ": " + c.Detail
}

func (a Action) buildText() string {
	lines := []string{a.Task}
	for _, t := range a.Handoff.List() {
		lines = append(lines, "["+t.ID+"] "+t.Task, "done when: "+t.DoneWhen)
	}
	return strings.Join(lines, "\n")
}
