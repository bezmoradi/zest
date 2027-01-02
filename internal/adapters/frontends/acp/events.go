package acp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strconv"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	statusPending    = "pending"
	statusInProgress = "in_progress"
	statusCompleted  = "completed"
	statusFailed     = "failed"
	statusCancelled  = "cancelled"
	microUSD         = 1e6
	brokenMark       = "\n\n(interrupted)"
)

var _ agentports.EventSink = (*sess)(nil)

type toolCall struct {
	snapshot toolCallUpdate
	final    bool
}

func (s *sess) Emit(ev agentdomain.Event) error {
	if ev.ParentCallID != "" && (ev.Kind == agentdomain.EventAssistantText || ev.Kind == agentdomain.EventUserMessage) {
		return nil
	}
	switch ev.Kind {
	case agentdomain.EventUserMessage:
		s.inserted()
		if ev.Skill != "" {
			s.notice("info", "started the skill "+ev.Skill)
		}
	case agentdomain.EventTextDelta:
		s.delta(ev)
	case agentdomain.EventAssistantText:
		s.assistantText(ev.Text)
	case agentdomain.EventActionRequested, agentdomain.EventActionRefused:
		s.toolRequested(ev.CallID, ev.ParentCallID, ev.Action)
	case agentdomain.EventDecision:
		s.toolDecided(ev.CallID, ev.ParentCallID, ev.Decision)
	case agentdomain.EventActionResult:
		s.toolResult(ev.CallID, ev.ParentCallID, ev.Outcome)
	case agentdomain.EventUsage:
		s.usage(ev.Usage, ev.UsageAside || ev.ParentCallID != "")
	case agentdomain.EventNotice:
		s.notice("info", ev.Text)
	case agentdomain.EventWaiting:
		s.notice("info", agentdomain.WaitNotice(ev.Wait.Cause, ev.Wait.For))
	case agentdomain.EventHelpersWaiting:
		s.notice("info", agentdomain.HelpersWaitingNotice(ev.HelpersLeft))
	case agentdomain.EventHookRun:
		s.hookRun(ev.Hook)
	case agentdomain.EventExtensionRun:
		s.extensionRun(ev.Extension)
	case agentdomain.EventDoorLine:
		level := "info"
		if ev.Door.Refused {
			level = "warning"
		}
		s.notice(level, "⚑ "+ev.Door.Text)
	case agentdomain.EventPanel:
		s.reviewProgress(ev.Panel)
	case agentdomain.EventWeb:
		s.endMessage()
		s.send(s.webUpdate(ev))
	case agentdomain.EventOutputLimitContinue:
		s.notice("warning", ev.Continue.Notice())
	case agentdomain.EventSessionStarted, agentdomain.EventRunEnd:
		return nil
	}
	return nil
}

func (s *sess) delta(ev agentdomain.Event) {
	if ev.Broken {
		s.keepBroken()
		return
	}
	s.mu.Lock()
	if ev.Discard {
		id, streamed := s.message, s.streamed
		s.message, s.stream, s.streamed = "", nil, false
		s.mu.Unlock()
		if streamed {
			s.send(messageUpdate{SessionUpdate: "agent_message", MessageID: id, Content: []any{}})
		}
		return
	}
	if s.message == "" {
		s.message = "agent-" + strconv.Itoa(s.responses+1)
		s.stream = s.a.cfg.Sanitizer.NewProseStream()
	}
	clean := s.stream.Write([]byte(ev.Text))
	id := s.message
	if clean != "" {
		s.streamed = true
	}
	s.mu.Unlock()
	if clean != "" {
		s.send(chunkUpdate{SessionUpdate: "agent_message_chunk", MessageID: id, Content: textBlock{Type: "text", Text: clean}})
	}
}

func (s *sess) keepBroken() {
	s.mu.Lock()
	id, stream, streamed := s.message, s.stream, s.streamed
	s.message, s.stream, s.streamed = "", nil, false
	s.mu.Unlock()
	if streamed {
		s.send(chunkUpdate{SessionUpdate: "agent_message_chunk", MessageID: id, Content: textBlock{Type: "text", Text: stream.Flush() + brokenMark}})
	}
}

func (s *sess) assistantText(text string) {
	s.mu.Lock()
	streamed := s.streamed
	s.mu.Unlock()
	if streamed {
		s.endMessage()
		return
	}
	s.mu.Lock()
	s.message, s.stream = "", nil
	id := "agent-" + strconv.Itoa(s.responses)
	s.mu.Unlock()
	s.send(messageUpdate{SessionUpdate: "agent_message", MessageID: id, Content: []any{textBlock{Type: "text", Text: s.a.cfg.Sanitizer.Prose(text)}}})
}

func (s *sess) endMessage() {
	s.mu.Lock()
	id, stream := s.message, s.stream
	s.message, s.stream, s.streamed = "", nil, false
	s.mu.Unlock()
	if stream == nil {
		return
	}
	if rest := stream.Flush(); rest != "" {
		s.send(chunkUpdate{SessionUpdate: "agent_message_chunk", MessageID: id, Content: textBlock{Type: "text", Text: rest}})
	}
}

func (s *sess) toolRequested(callID, parent string, action permission.Action) {
	s.endMessage()
	update := s.describe(callID, action)
	update.Status, update.Meta = statusPending, parentMeta(parent)
	s.mu.Lock()
	s.tools[callID] = &toolCall{snapshot: update}
	s.mu.Unlock()
	update.SessionUpdate = "tool_call_update"
	s.send(update)
}

func (s *sess) describe(callID string, action permission.Action) toolCallUpdate {
	reveal, line := s.a.cfg.Sanitizer.Reveal, s.a.cfg.Sanitizer.RevealLine
	u := toolCallUpdate{ToolCallID: callID, Name: reveal(action.Tool)}
	switch action.Kind {
	case permission.ActionCommand:
		u.Kind, u.Title = "execute", commandTitle(reveal(action.Command))
		raw := map[string]any{"command": reveal(action.Command)}
		if action.Background {
			u.Title = "In the background: " + u.Title
			raw["background"] = true
		}
		if action.Input.Given() {
			raw["stdin"] = reveal(action.Input.Hidden)
		}
		u.RawInput = raw
	case permission.ActionShell:
		u.Kind, u.Title = "execute", action.Tool+" "+reveal(action.Shell.ID)
		u.RawInput = map[string]string{"id": reveal(action.Shell.ID)}
	case permission.ActionEdit:
		e := s.withoutKeys(action.Edit)
		u.Kind, u.Title = "edit", "Edit "+reveal(e.Path)
		if e.Create {
			u.Title = "Write " + reveal(e.Path)
		}
		u.Locations = []location{{Path: e.Path}}
		u.RawInput = map[string]any{"path": reveal(e.Path), "old_text": e.OldText, "new_text": e.NewText}
		u.Content = []any{editDiff(e)}
	case permission.ActionSkill:
		u.Kind, u.Title = "read", "Read "+line(action.Skill.File)+" of skill "+line(action.Skill.Name)
		u.RawInput = map[string]string{"name": reveal(action.Skill.Name), "file": reveal(action.Skill.File)}
	case permission.ActionRead:
		r := action.Read
		u.Kind, u.Title = "read", "Read "+reveal(r.Shown)+", "+r.Range()
		u.Locations = []location{{Path: r.Path, Line: positive(r.Offset)}}
		u.RawInput = readInput{Path: reveal(r.Path), Offset: positive(r.Offset), Limit: positive(r.Limit)}
	case permission.ActionToolbox:
		t := action.Toolbox
		u.Kind, u.Title = "search", firstLine(reveal(t.Describe()))
		u.RawInput = map[string]any{"operation": t.Operation, "query": reveal(t.Query), "server": reveal(t.Group), "tool": reveal(t.Tool), "page": t.Page}
	case permission.ActionQuestion:
		u.Kind, u.Title = "other", "Ask you: "+firstLine(reveal(action.Question))
		choices := make([]string, 0, len(action.Choices.List()))
		for _, c := range action.Choices.List() {
			choices = append(choices, reveal(c.Line()))
		}
		u.RawInput = map[string]any{"question": reveal(action.Question), "choices": choices}
	case permission.ActionNotes:
		u.Kind, u.Title = "think", "Update the session notes"
		u.RawInput = map[string]string{"text": reveal(action.Notes)}
	case permission.ActionExplore:
		u.Kind, u.Title = "read", "Explore, "+action.HelperLabel()
		if action.HelperOp != permission.HelperClose {
			u.Title += ": " + firstLine(reveal(action.Question))
		}
		input := map[string]string{"question": reveal(action.Question)}
		if action.Helper != "" {
			input["helper"] = action.Helper
		}
		u.RawInput = input
	case permission.ActionSearch:
		r := action.Read
		u.Kind, u.Title = "search", "Search "+reveal(action.Search.Describe(r.Shown))
		u.Locations = []location{{Path: r.Path}}
		u.RawInput = searchInput{Pattern: reveal(action.Search.Pattern), Name: reveal(action.Search.Name), Path: reveal(r.Path)}
	case permission.ActionMCP:
		m := action.MCP
		u.Kind, u.Title = "other", "Call "+reveal(m.Tool)+" on MCP server "+reveal(m.Server)
		u.RawInput = mcpArguments(m.Arguments)
	case permission.ActionExtension:
		x := action.Extension
		u.Kind, u.Title = "other", "Call "+reveal(x.Tool)+" of the extension "+reveal(x.Entry)
		u.RawInput = mcpArguments(x.Input)
	case permission.ActionBuild:
		u.Kind, u.Title = "other", "Build: "+firstLine(reveal(action.Task))
		u.RawInput = buildInput(action, reveal)
	case permission.ActionBuildReport:
		u.Kind, u.Title = "other", "Report on the build"
		u.RawInput = map[string]any{}
	case permission.ActionBuildMessage:
		u.Kind, u.Title = "other", "Correct the builder: "+firstLine(reveal(action.Task))
		u.RawInput = map[string]string{"text": reveal(action.Task)}
	case permission.ActionBuildDiff:
		u.Kind, u.Title = "read", strings.TrimSpace("Show the builder's changes "+reveal(action.DiffPath))
		u.RawInput = map[string]string{"path": reveal(action.DiffPath)}
	default:
		u.Kind, u.Title = "other", firstLine(reveal(action.Tool))
	}
	return u
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}

func commandTitle(command string) string {
	lines := strings.Count(strings.TrimSpace(command), "\n") + 1
	if lines == 1 {
		return firstLine(command)
	}
	return firstLine(command) + " (" + strconv.Itoa(lines) + " lines)"
}

func mcpArguments(raw string) any {
	var v jsontext.Value
	if err := json.Unmarshal([]byte(raw), &v); err == nil && v.Kind() == '{' {
		return v
	}
	return raw
}

func (s *sess) withoutKeys(e permission.EditChange) permission.EditChange {
	for _, text := range []*string{&e.OldText, &e.NewText, &e.Diff} {
		*text = agentdomain.HideKeysInProse(*text, s.a.cfg.HiddenKeys())
	}
	return e
}

func editDiff(e permission.EditChange) diffContent {
	op := "modify"
	if e.Create {
		op = "add"
	}
	d := diffContent{Type: "diff", Changes: []diffChange{{Operation: op, Path: e.Path}}}
	if text, ok := gitPatch(e); ok {
		d.Patch = &diffPatch{Format: "git_patch", Text: text}
	}
	return d
}

func gitPatch(e permission.EditChange) (string, bool) {
	if e.Diff == "" || !plainPath(e.Path) {
		return "", false
	}
	header := "--- " + e.Path + "\n+++ " + e.Path + "\n"
	hunks, ok := strings.CutPrefix(e.Diff, header)
	if !ok {
		return "", false
	}
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git %s %s\n", e.Path, e.Path)
	if e.Create {
		fmt.Fprintf(&b, "new file mode 100644\n--- /dev/null\n+++ %s\n", e.Path)
	} else {
		b.WriteString(header)
	}
	b.WriteString(hunks)
	return b.String(), true
}

func plainPath(path string) bool {
	for i := 0; i < len(path); i++ {
		if c := path[i]; c < 0x21 || c > 0x7e || c == '"' || c == '\\' {
			return false
		}
	}
	return path != ""
}

func (s *sess) toolDecided(callID, parent string, d permission.Decision) {
	if !d.Allowed {
		return
	}
	s.mu.Lock()
	tc, ok := s.tools[callID]
	if ok {
		tc.snapshot.Status = statusInProgress
	}
	s.mu.Unlock()
	s.send(toolCallUpdate{SessionUpdate: "tool_call_update", ToolCallID: callID, Status: statusInProgress, Meta: parentMeta(parent)})
}

func outcomeStatus(o agentdomain.Outcome) string {
	switch o.Status {
	case agentdomain.StatusCompleted:
		return statusCompleted
	case agentdomain.StatusCancelled, agentdomain.StatusNotRun:
		return statusCancelled
	}
	return statusFailed
}

func (s *sess) toolResult(callID, parent string, o agentdomain.Outcome) {
	update := toolCallUpdate{SessionUpdate: "tool_call_update", ToolCallID: callID, Status: outcomeStatus(o), Meta: parentMeta(parent)}
	text := toolContent{Type: "content", Content: textBlock{Type: "text", Text: s.a.cfg.Sanitizer.Sanitize(o.Content)}}
	s.mu.Lock()
	tc, ok := s.tools[callID]
	if ok {
		tc.final = true
		update.Content = append(onlyDiffs(tc.snapshot.Content), text)
	} else {
		s.tools[callID] = &toolCall{final: true}
		update.Title, update.Content = "Tool call "+s.a.cfg.Sanitizer.Reveal(callID), []any{text}
	}
	s.mu.Unlock()
	out := commandOutput{Truncated: o.Truncated}
	if o.HasExitCode {
		code := o.ExitCode
		out.ExitCode = &code
	}
	update.RawOutput = out
	s.send(update)
}

func onlyDiffs(content []any) []any {
	var out []any
	for _, c := range content {
		if d, ok := c.(diffContent); ok {
			out = append(out, d)
		}
	}
	return out
}

func (s *sess) finalizeTools(cancelled bool) {
	status := statusFailed
	if cancelled {
		status = statusCancelled
	}
	s.mu.Lock()
	var open []string
	for id, tc := range s.tools {
		if !tc.final {
			tc.final = true
			open = append(open, id)
		}
	}
	s.tools = map[string]*toolCall{}
	s.mu.Unlock()
	for _, id := range open {
		s.send(toolCallUpdate{SessionUpdate: "tool_call_update", ToolCallID: id, Status: status})
	}
}

func (s *sess) usage(u conversation.Usage, aside bool) {
	s.mu.Lock()
	s.responses++
	s.spent = s.spent.Add(u)
	update := costUpdate(s.spent)
	s.mu.Unlock()
	if used, known := u.ContextAfter(true); known && !aside {
		update.Used = &used
	}
	s.send(update)
}

func (s *sess) hookRun(h agentdomain.HookRun) {
	if h.Status == agentdomain.HookPassed {
		return
	}
	if h.Status == agentdomain.HookAsked {
		s.notice("info", h.Question())
		return
	}
	text := fmt.Sprintf("the %s hook %s did not pass", h.Hook.Event, strings.Join(h.Hook.Command, " "))
	if h.HasExitCode {
		text += fmt.Sprintf(" (exit code %d)", h.ExitCode)
	}
	if line := firstLine(h.Output); line != "" {
		text += ": " + line
	}
	s.notice("warning", text)
}

func (s *sess) extensionRun(run agentdomain.ExtensionRun) {
	if !run.Drawn() {
		return
	}
	level := "info"
	if run.Status != agentdomain.RunReplaced {
		level = "warning"
	}
	s.notice(level, "⚑ "+run.Line())
}

type readInput struct {
	Path   string `json:"path"`
	Offset *int   `json:"offset,omitzero"`
	Limit  *int   `json:"limit,omitzero"`
}

type searchInput struct {
	Pattern string `json:"pattern,omitzero"`
	Name    string `json:"name,omitzero"`
	Path    string `json:"path"`
}

func positive(n int) *int {
	if n < 1 {
		return nil
	}
	return &n
}

func buildInput(action permission.Action, reveal func(string) string) map[string]any {
	tasks := make([]map[string]string, 0, len(action.Handoff.List()))
	for _, t := range action.Handoff.List() {
		tasks = append(tasks, map[string]string{"id": reveal(t.ID), "task": reveal(t.Task), "done_when": reveal(t.DoneWhen)})
	}
	return map[string]any{"task": reveal(action.Task), "tasks": tasks, "fresh": action.Fresh}
}
