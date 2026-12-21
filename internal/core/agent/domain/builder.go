package domain

import (
	"fmt"
	"slices"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	BuilderAgent  = "builder"
	BuildTool     = "build"
	BuildDiffTool = "build_diff"

	builderModePrompt = "\n\nThis session is in builder mode: you plan, talk with the user, read the code and review, and one builder makes every change. " +
		"You have no tool that runs a command, edits a file, or calls a command tool or MCP tool. " +
		"Hand each change, and each check such as a build or the tests, to the builder with build: write the handoff so it stands on its own, with the goal, the files that matter and the rules to follow, and split the work into numbered tasks, each with what shows it is done. " +
		"The builder keeps its own conversation for the whole session, so a follow-up build can build on what it already did; set fresh when a new builder should start without it. " +
		"Review its work with build_diff before you tell the user it is done, and send it back with build when something is wrong."

	builderSystemNote = "\n\nYou are the builder. Another model, which plans the work and talks with the user, sends you each task as a user message; it sees only your last message of each task, not your tool calls. " +
		"Make the changes the tasks ask for and run the checks they name. When you are done, call build_report once: give every task ID its status, done, not_done or blocked, with its evidence, such as the check you ran and its result, and list your decisions, the problems you found and any changes outside the tasks. Then end your turn with one short line. " +
		"Keep your own notes with the notes tool, as the notes tool says: gotchas you found, how the project's checks run, the files you changed and what comes next. Zest sends them to you again after each compaction."

	builderFreshNote = "<builder>\nAn earlier builder in this session ran out of context and was closed. You are a new builder: its conversation is gone, but its notes, if it kept any, are in the session-notes block above, and the files keep every change it made.\n</builder>"

	builderRestartNote = "<builder>\nThe main conversation asked for a new builder for this task, so the earlier builder in this session was closed. You are a new builder: its conversation is gone, but its notes, if it kept any, are in the session-notes block above, and the files keep every change it made.\n</builder>"
)

type ToolMode struct {
	ReadOnly bool
	Builder  bool
}

func (m ToolMode) Offers(spec conversation.ToolSpec) bool {
	switch {
	case m.ReadOnly:
		return spec.ReadOnly && spec.Role != conversation.RoleOrchestrating
	case m.Builder:
		return spec.Role == conversation.RolePlanning || spec.Role == conversation.RoleOrchestrating
	}
	return spec.Role != conversation.RoleOrchestrating
}

func OfferedTools(all []conversation.ToolSpec, mode ToolMode, live func(name string) (conversation.ToolSpec, bool)) []conversation.ToolSpec {
	return slices.DeleteFunc(slices.Clone(all), func(s conversation.ToolSpec) bool {
		spec, ok := live(s.Name)
		if !ok {
			spec = conversation.ToolSpec{Name: s.Name}
		}
		return !mode.Offers(spec)
	})
}

func SystemFor(system string, mode ToolMode) string {
	switch {
	case mode.ReadOnly:
		return system + readOnlyPrompt
	case mode.Builder:
		return system + builderModePrompt
	}
	return system
}

func BuilderSystemPrompt(system string) string {
	return system + builderSystemNote
}

func BuilderFreshTask(task string) string {
	return builderFreshNote + "\n\n" + task
}

func BuilderRestartTask(task string) string {
	return builderRestartNote + "\n\n" + task
}

func BuilderHandoff(task string, tasks []permission.BuildTask) string {
	var b strings.Builder
	b.WriteString(task)
	b.WriteString("\n\nTasks:")
	for _, t := range tasks {
		fmt.Fprintf(&b, "\n\n[%s] %s\nDone when: %s", t.ID, t.Task, t.DoneWhen)
	}
	return b.String()
}

func BuilderSwitched(on bool, tools []conversation.ToolSpec) string {
	text := "The user turned builder mode off before this prompt. Your tools are now " + ToolNames(tools) + ": you make changes and run checks yourself again, and calls that need approval ask for it as usual."
	if on {
		text = "The user turned builder mode on before this prompt. Your tools are now " + ToolNames(tools) + ": hand every change and every check to the builder with build, and review its work with build_diff."
	}
	return "<builder-mode>\n" + text + "\n</builder-mode>"
}

type BuildResult struct {
	Answer  string
	End     RunEnd
	Calls   int
	Steers  []string
	Fresh   bool
	Handoff HandoffReport
}

func (r BuildResult) Text() string {
	var b strings.Builder
	if r.Fresh {
		b.WriteString("[the earlier builder ran out of context, so a new builder took this task; it has the earlier builder's notes, not its conversation]\n\n")
	}
	b.WriteString(r.Handoff.Text())
	if answer := strings.TrimSpace(r.Answer); r.Handoff.Report == nil && answer != "" {
		b.WriteString("\n\nThe builder's last message:\n" + answer)
	}
	for _, s := range r.Steers {
		fmt.Fprintf(&b, "\n\n[the user said this to the builder while it worked: %s]", s)
	}
	b.WriteString("\n\n" + r.footer())
	return b.String()
}

func (r BuildResult) footer() string {
	calls := fmt.Sprintf("%d tool %s", r.Calls, plural(r.Calls, "call", "calls"))
	switch r.End.Reason {
	case EndFinished:
		return "[the builder finished after " + calls + "; build_diff shows what it changed in this prompt]"
	case EndContextLimit:
		return "[the builder stopped after " + calls + " because its context is full, so it was closed; the next build starts a new builder with its notes; build_diff shows what it changed]"
	}
	text := "[the builder stopped after " + calls + ": its run ended with " + r.End.Reason.String()
	if r.End.Message != "" {
		text += ": " + r.End.Message
	}
	return text + "; build_diff shows what it changed]"
}

func (r BuildResult) Failed() bool {
	return r.End.Reason != EndFinished
}

func (r BuildResult) Summary() string {
	if r.End.Reason == EndFinished {
		return fmt.Sprintf("the builder finished after %d tool %s", r.Calls, plural(r.Calls, "call", "calls"))
	}
	if why, ok := strings.CutPrefix(r.End.Message, "the run "); ok && r.End.Reason == EndLimit {
		return "the builder " + why
	}
	return "the builder stopped: " + r.End.Reason.String()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
