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

	BuildMessageTool = "build_message"

	MaxHandoffRunes     = 16000
	MaxBuildTasks       = 32
	MaxBuildTaskIDRunes = 32

	builderModeRules = "you plan, talk with the user, read the code and review, and one builder makes every change. " +
		"Zest refuses every call of yours that runs a command, edits a file, or calls a command tool or MCP tool, also when your tool list shows the tool. " +
		"Hand each change, and each check such as a build or the tests, to the builder with build: write the handoff so it stands on its own, with the goal, the files that matter and the rules to follow, and split the work into numbered tasks, each with what shows it is done. " +
		"The builder keeps its own conversation for the whole session, so a follow-up build can build on what it already did; set fresh when a new builder should start without it. " +
		"Review its work with build_diff before you tell the user it is done, and send it back with build when something is wrong."

	builderSystemNote = "\n\nYou are the builder. Another model, which plans the work and talks with the user, sends you each task as a user message; it sees only your last message of each task, not your tool calls. " +
		"Make the changes the tasks ask for and run the checks they name. When you are done, call build_report once: give every task ID its status, done, not_done or blocked, with its evidence, such as the check you ran and its result, and list your decisions, the problems you found and any changes outside the tasks. Then end your turn with one short line. " +
		"Keep your own notes with the notes tool, as the notes tool says: gotchas you found, how the project's checks run, the files you changed and what comes next. Zest sends them to you again after each compaction."

	BuilderFreshNote = "<" + conversation.TagBuilder + ">\nAn earlier builder in this session ran out of context and was closed. You are a new builder: its conversation is gone, but its notes, if it kept any, are in the session-notes block above, and the files keep every change it made.\n</" + conversation.TagBuilder + ">"

	BuilderCrashNote = "<" + conversation.TagBuilder + ">\nAn earlier builder in this session stopped with an error of Zest's own and was closed, maybe in the middle of its work. You are a new builder: its conversation is gone, but its notes, if it kept any, are in the session-notes block above, and the files keep every change it made, finished or not.\n</" + conversation.TagBuilder + ">"

	BuilderRestartNote = "<" + conversation.TagBuilder + ">\nThe main conversation asked for a new builder for this task, so the earlier builder in this session was closed. You are a new builder: its conversation is gone, but its notes, if it kept any, are in the session-notes block above, and the files keep every change it made.\n</" + conversation.TagBuilder + ">"
)

type ToolMode struct {
	ReadOnly bool
	Builder  bool
}

func (m ToolMode) Allows(spec conversation.ToolSpec) bool {
	switch {
	case m.ReadOnly:
		return spec.ReadOnly && spec.Role != conversation.RoleOrchestrating
	case m.Builder:
		return spec.Role == conversation.RolePlanning || spec.Role == conversation.RoleOrchestrating
	}
	return spec.Role != conversation.RoleOrchestrating
}

func AllowedTools(all []conversation.ToolSpec, mode ToolMode, live func(name string) (conversation.ToolSpec, bool)) []conversation.ToolSpec {
	return slices.DeleteFunc(slices.Clone(all), func(s conversation.ToolSpec) bool {
		spec, ok := live(s.Name)
		if !ok {
			spec = conversation.ToolSpec{Name: s.Name}
		}
		return !mode.Allows(spec)
	})
}

func (m ToolMode) InForce() ToolMode {
	if m.ReadOnly {
		return ToolMode{ReadOnly: true}
	}
	return m
}

func BuilderSystemPrompt(system string) string {
	return strings.Replace(system, modesParagraph, "", 1) + builderSystemNote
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

func BuilderFromStart(tools string) string {
	return "This session is in builder mode. Your tools are " + tools + ": " + builderModeRules
}

func BuilderSwitched(on bool, tools string) string {
	if on {
		return "The user turned builder mode on before this prompt. Your tools are now " + tools + ": " + builderModeRules
	}
	return "The user turned builder mode off before this prompt. Your tools are now " + tools + ": you make changes and run checks yourself again, and " + approvalRules
}

type BuildResult struct {
	Answer  string
	End     RunEnd
	Calls   int
	Fresh   bool
	Handoff HandoffReport
	NoDiff  bool

	Started     bool
	Corrections []Correction
}

func (r BuildResult) Text() string {
	if r.Started {
		return startedText
	}
	var b strings.Builder
	if r.Fresh {
		b.WriteString("[the earlier builder ran out of context, so a new builder took this task; it has the earlier builder's notes, not its conversation]\n\n")
	}
	b.WriteString(r.Handoff.Text())
	if answer := strings.TrimSpace(r.Answer); r.Handoff.Report == nil && answer != "" {
		b.WriteString("\n\nThe builder's last message:\n" + answer)
	}
	for _, c := range r.Corrections {
		b.WriteString("\n\n" + c.line())
	}
	b.WriteString("\n\n" + r.footer())
	for _, fact := range r.Handoff.Facts() {
		b.WriteString("\n[" + fact + "]")
	}
	return b.String()
}

func (r BuildResult) footer() string {
	calls := fmt.Sprintf("%d tool %s", r.Calls, Plural(r.Calls, "call", "calls"))
	diff := "; build_diff shows what it changed"
	if r.NoDiff {
		diff = ""
	}
	switch r.End.Reason {
	case EndFinished:
		if diff != "" {
			diff += " in this prompt"
		}
		return "[the builder finished after " + calls + diff + "]"
	case EndContextLimit:
		return "[the builder stopped after " + calls + " because its context is full, so it was closed; the next build starts a new builder with its notes" + diff + "]"
	}
	return "[the builder stopped after " + calls + ": " + r.End.Cause() + diff + "]"
}

func (r BuildResult) Failed() bool {
	return !r.Started && r.End.Reason != EndFinished
}

func (r BuildResult) Summary() string {
	if r.Started {
		return "started"
	}
	if r.End.Reason == EndFinished {
		return fmt.Sprintf("the builder finished after %d tool %s", r.Calls, Plural(r.Calls, "call", "calls"))
	}
	if why, ok := strings.CutPrefix(r.End.Message, "the run "); ok && r.End.Reason == EndLimit {
		return "the builder " + why
	}
	stopped := "the builder stopped: "
	switch r.End.Reason {
	case EndContextLimit:
		return stopped + "its context is full; the next build starts a new builder with its notes"
	case EndResponseInterrupted, EndOutputLimit, EndRefused, EndUnexpectedStop:
		return stopped + r.End.Cause() + "; the main model goes on from what it did"
	}
	return stopped + r.End.Cause()
}
