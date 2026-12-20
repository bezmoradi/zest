package acp

import (
	"encoding/base64"
	"strconv"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var recordedKinds = map[string]permission.ActionKind{
	session.ActionCommand:     permission.ActionCommand,
	session.ActionEdit:        permission.ActionEdit,
	session.ActionSkill:       permission.ActionSkill,
	session.ActionMCP:         permission.ActionMCP,
	session.ActionRead:        permission.ActionRead,
	session.ActionSearch:      permission.ActionSearch,
	session.ActionExplore:     permission.ActionExplore,
	session.ActionShell:       permission.ActionShell,
	session.ActionNotes:       permission.ActionNotes,
	session.ActionToolbox:     permission.ActionToolbox,
	session.ActionBuild:       permission.ActionBuild,
	session.ActionBuildDiff:   permission.ActionBuildDiff,
	session.ActionBuildReport: permission.ActionBuildReport,
	session.ActionExtension:   permission.ActionExtension,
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
		Helper:     a.Helper,
		HelperOp:   recordedHelperOps[a.Operation],
		Toolbox:    permission.ToolboxLookup{Operation: a.Operation, Query: a.Pattern, Group: a.Server, Tool: a.Name, Page: a.Offset},
		Task:       a.Question,
		Handoff:    recordedHandoff(a.Tasks),
		Fresh:      a.Fresh,
		DiffPath:   a.Path,
	}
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
	return e.Type == session.RecordUserMessage && (len(e.Images) > 0 || strings.TrimSpace(session.StripContextBlocks(instructions.StripBlocks(e.Prompt()))) != "")
}

func (s *sess) replay(entries []session.Entry) {
	sanitize := s.a.cfg.Sanitizer.Sanitize
	users, responses, reviews := 0, 0, 0
	names := map[string]string{}
	requested := map[string]toolCallUpdate{}
	for _, e := range entries {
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
			for _, img := range e.Images {
				content = append(content, imageBlock{Type: "image", MimeType: img.MediaType, Data: base64.StdEncoding.EncodeToString(img.Data)})
			}
			content = append(content, textBlock{Type: "text", Text: sanitize(session.StripContextBlocks(instructions.StripBlocks(e.Prompt())))})
			s.sendNow(messageUpdate{SessionUpdate: "user_message", MessageID: "user-" + strconv.Itoa(users), Content: content})
		case session.RecordAssistantMessage:
			responses++
			for _, call := range e.Assistant.Web {
				s.sendNow(s.webUpdate(agentdomain.Event{Web: call}))
			}
			for _, call := range e.Assistant.Message.ToolCalls() {
				names[call.ID] = call.Name
			}
			if text := e.Assistant.Message.Text(); e.Assistant.Kept && text != "" {
				s.sendNow(messageUpdate{SessionUpdate: "agent_message", MessageID: "agent-" + strconv.Itoa(responses), Content: []any{textBlock{Type: "text", Text: sanitize(text)}}})
			}
		case session.RecordToolRequested:
			u := s.describe(e.CallID, recordedAction(e.Action))
			requested[e.CallID] = u
			u.SessionUpdate, u.Status = "tool_call_update", statusPending
			s.sendNow(u)
		case session.RecordReview:
			reviews++
			if e.Text != "" {
				s.sendNow(messageUpdate{SessionUpdate: "agent_message", MessageID: reviewMessageID(reviews), Content: []any{textBlock{Type: "text", Text: sanitize(e.Text)}}})
			}
		case session.RecordCompaction:
			responses++
			status := "completed"
			if e.Assistant.Discard != "" {
				status = "failed"
			}
			s.sendNow(compactionUpdate{SessionUpdate: "compaction_update", CompactionID: "compaction-" + strconv.Itoa(responses), Status: status})
		default:
			if e.ResultRecord() {
				s.replayResult(e, requested, names)
			}
		}
	}
	s.sendNow(plainUpdate{SessionUpdate: "replay_complete"})
}

func (s *sess) replayResult(e session.Entry, requested map[string]toolCallUpdate, names map[string]string) {
	result := e.Result
	if e.Type == session.RecordRecovery {
		result = e.Recovery.Result
	}
	text := toolContent{Type: "content", Content: textBlock{Type: "text", Text: s.a.cfg.Sanitizer.Sanitize(result.Content)}}
	u := toolCallUpdate{ToolCallID: e.CallID}
	if earlier, ok := requested[e.CallID]; ok {
		u = earlier
		u.Content = append(onlyDiffs(earlier.Content), text)
	} else {
		u.Title, u.Name, u.Content = "Call "+s.a.cfg.Sanitizer.Reveal(names[e.CallID]), s.a.cfg.Sanitizer.Reveal(names[e.CallID]), []any{text}
	}
	u.SessionUpdate, u.Status = "tool_call_update", resultStatus(result)
	s.sendNow(u)
}
