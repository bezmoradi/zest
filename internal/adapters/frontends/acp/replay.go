package acp

import (
	"encoding/base64"
	"encoding/json/v2"
	"path/filepath"
	"strconv"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var recordedKinds = map[string]permission.ActionKind{
	session.ActionCommand:      permission.ActionCommand,
	session.ActionEdit:         permission.ActionEdit,
	session.ActionSkill:        permission.ActionSkill,
	session.ActionMCP:          permission.ActionMCP,
	session.ActionRead:         permission.ActionRead,
	session.ActionSearch:       permission.ActionSearch,
	session.ActionExplore:      permission.ActionExplore,
	session.ActionShell:        permission.ActionShell,
	session.ActionNotes:        permission.ActionNotes,
	session.ActionToolbox:      permission.ActionToolbox,
	session.ActionBuild:        permission.ActionBuild,
	session.ActionBuildDiff:    permission.ActionBuildDiff,
	session.ActionBuildMessage: permission.ActionBuildMessage,
	session.ActionBuildReport:  permission.ActionBuildReport,
	session.ActionExtension:    permission.ActionExtension,
	session.ActionQuestion:     permission.ActionQuestion,
}

var recordedLocations = map[string]permission.Location{
	"inside":    permission.LocationInside,
	"outside":   permission.LocationOutside,
	"protected": permission.LocationProtected,
}

func recordedAction(a session.Action) permission.Action {
	return permission.Action{
		Kind:       recordedKinds[a.Kind],
		Tool:       a.Tool,
		Command:    a.Command,
		Background: a.Background,
		Shell:      permission.ShellOp{Operation: a.Operation, ID: a.ShellID},
		Edit:       permission.EditChange{Path: a.Path, Create: a.Create, OldText: a.OldText, NewText: a.NewText},
		Skill:      permission.SkillRead{Name: a.Skill, File: a.File},
		MCP:        permission.MCPCall{Server: a.Server, Tool: a.Name, Arguments: a.Args},
		Extension:  permission.ExtensionCall{Entry: a.Server, Tool: a.Name, Input: a.Args},
		Read:       permission.FileRead{Path: a.Path, Shown: a.Path, Location: recordedLocations[a.Location], Offset: a.Offset, Limit: a.Limit},
		Search:     permission.SearchQuery{Pattern: a.Pattern, Name: a.Name},
		Question:   a.Question,
		Choices:    recordedChoices(a.Choices),
		Helper:     a.Helper,
		HelperOp:   recordedHelperOps[a.Operation],
		Toolbox:    permission.ToolboxLookup{Operation: a.Operation, Query: a.Pattern, Group: a.Server, Tool: a.Name, Page: a.Offset},
		Task:       a.Question,
		Handoff:    recordedHandoff(a.Tasks),
		Fresh:      a.Fresh,
		DiffPath:   a.Path,
	}
}

func recordedChoices(choices []session.QuestionChoice) *permission.QuestionChoices {
	out := make(permission.QuestionChoices, 0, len(choices))
	for _, c := range choices {
		out = append(out, permission.QuestionChoice{Text: c.Text, Detail: c.Detail})
	}
	return &out
}

func recordedHandoff(tasks []session.HandoffTask) *permission.Handoff {
	h := &permission.Handoff{}
	for _, t := range tasks {
		h.Tasks = append(h.Tasks, permission.BuildTask{ID: t.ID, Task: t.Task, DoneWhen: t.DoneWhen})
	}
	return h
}

var recordedHelperOps = map[string]permission.HelperOp{
	session.HelperFollowUp: permission.HelperFollowUp,
	session.HelperClose:    permission.HelperClose,
}

func resultStatus(r session.Result) string {
	switch r.Status {
	case session.ResultCompleted:
		return statusCompleted
	case session.ResultCancelled, session.ResultNotRun:
		return statusCancelled
	}
	return statusFailed
}

func userPrompt(e session.Entry) bool {
	return e.Type == session.RecordUserMessage && (len(e.Images) > 0 || strings.TrimSpace(e.Prompt(instructions.StripBlocks)) != "")
}

func countsAsReply(e session.Entry) bool {
	return e.Type == session.RecordAssistantMessage || e.Type == session.RecordCompaction || e.Type == session.RecordUsage
}

func (s *sess) replay(entries []session.Entry) {
	prose := s.a.cfg.Sanitizer.Prose
	users, responses, reviews, commands := 0, 0, 0, 0
	calls := map[string]conversation.ToolCall{}
	requested := map[string]toolCallUpdate{}
	for _, e := range entries {
		if countsAsReply(e) {
			responses++
		}
		if e.ParentCallID != "" {
			continue
		}
		switch e.Type {
		case session.RecordUserMessage:
			if !userPrompt(e) {
				continue
			}
			users++
			content := make([]any, 0, len(e.Images)+1)
			if text := e.Prompt(instructions.StripBlocks); strings.TrimSpace(text) != "" {
				content = append(content, textBlock{Type: "text", Text: prose(text)})
			}
			for _, img := range e.Images {
				content = append(content, imageBlock{Type: "image", MimeType: img.MediaType, Data: base64.StdEncoding.EncodeToString(img.Data)})
			}
			s.sendNow(messageUpdate{SessionUpdate: "user_message", MessageID: "user-" + strconv.Itoa(users), Content: content})
		case session.RecordAssistantMessage:
			for _, call := range e.Assistant.Web {
				s.sendNow(s.webUpdate(agentdomain.Event{Web: agentdomain.HideKeysInWebCall(call, s.a.cfg.HiddenKeys())}))
			}
			for _, call := range e.Assistant.Message.ToolCalls() {
				calls[call.ID] = call
			}
			if text := e.Assistant.Message.Text(); e.Assistant.Kept && text != "" {
				s.sendNow(messageUpdate{SessionUpdate: "agent_message", MessageID: "agent-" + strconv.Itoa(responses), Content: []any{textBlock{Type: "text", Text: prose(text)}}})
			}
		case session.RecordToolRequested:
			u := s.describe(e.CallID, recordedAction(e.Action))
			requested[e.CallID] = u
			u.SessionUpdate, u.Status = "tool_call_update", statusPending
			s.sendNow(u)
		case session.RecordReview, session.RecordAgent:
			reviews++
			if e.Text != "" {
				s.sendNow(messageUpdate{SessionUpdate: "agent_message", MessageID: panelMessageID(e.Type == session.RecordAgent, reviews), Content: []any{textBlock{Type: "text", Text: prose(e.Text)}}})
			}
		case session.RecordUserCommand:
			commands++
			ran := s.a.cfg.Sanitizer.Sanitize(agentdomain.OwnCommand{Command: e.OwnCommand.Command}.Typed())
			output := s.a.cfg.Sanitizer.Sanitize(strings.TrimRight(e.OwnCommand.Result.Content, "\n"))
			s.sendNow(messageUpdate{SessionUpdate: "agent_message", MessageID: "user-command-" + strconv.Itoa(commands), Content: []any{textBlock{Type: "text", Text: "You ran:\n\n" + fenced(ran+"\n\n"+output)}}})
		case session.RecordCompaction:
			status := "completed"
			if e.Assistant.Discard != "" {
				status = "failed"
			}
			s.sendNow(compactionUpdate{SessionUpdate: "compaction_update", CompactionID: "compaction-" + strconv.Itoa(responses), Status: status})
		default:
			if e.ResultRecord() {
				s.replayResult(e, requested, calls)
			}
		}
	}
	s.sendNow(plainUpdate{SessionUpdate: "replay_complete"})
}

func (s *sess) replayResult(e session.Entry, requested map[string]toolCallUpdate, calls map[string]conversation.ToolCall) {
	result := e.Result
	if e.Type == session.RecordRecovery {
		result = e.Recovery.Result
	}
	text := toolContent{Type: "content", Content: textBlock{Type: "text", Text: s.a.cfg.Sanitizer.Sanitize(result.Content)}}
	u, ok := requested[e.CallID]
	if !ok {
		u = s.describe(e.CallID, s.neverRequested(calls[e.CallID]))
	}
	u.Content = append(onlyDiffs(u.Content), text)
	u.SessionUpdate, u.Status = "tool_call_update", resultStatus(result)
	s.sendNow(u)
}

type recordedInput struct {
	Path    string `json:"path"`
	Command string `json:"command"`
	OldText string `json:"old_text"`
	NewText string `json:"new_text"`
	Pattern string `json:"pattern"`
	Name    string `json:"name"`
}

func (in recordedInput) names(kind permission.ActionKind) bool {
	switch kind {
	case permission.ActionCommand:
		return in.Command != ""
	case permission.ActionSearch:
		return in.Pattern != "" || in.Name != ""
	}
	return in.Path != ""
}

var recordedTools = map[string]permission.ActionKind{
	"bash":   permission.ActionCommand,
	"edit":   permission.ActionEdit,
	"read":   permission.ActionRead,
	"search": permission.ActionSearch,
}

func (s *sess) neverRequested(call conversation.ToolCall) permission.Action {
	unnamed := permission.Action{Tool: call.Name}
	kind, known := recordedTools[call.Name]
	var in recordedInput
	if !known || json.Unmarshal(call.Input, &in) != nil || !in.names(kind) {
		return unnamed
	}
	path := in.Path
	if (path != "" || kind == permission.ActionSearch) && !filepath.IsAbs(path) {
		path = filepath.Join(s.root, path)
	}
	return permission.Action{
		Kind:    kind,
		Tool:    call.Name,
		Command: in.Command,
		Edit:    permission.EditChange{Path: path, OldText: in.OldText, NewText: in.NewText},
		Read:    permission.FileRead{Path: path, Shown: in.Path},
		Search:  permission.SearchQuery{Pattern: in.Pattern, Name: in.Name},
	}
}
