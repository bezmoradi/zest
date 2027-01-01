package acp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	optionAllowOnce   = "allow-once"
	optionAllowAlways = "allow-always"
	optionSession     = "allow-session"
	optionReject      = "reject-once"
	inputMark         = "│ "
	escapedWarning    = "Warning: this change holds characters shown above as escapes, such as hidden, control or look-alike characters; the diff your editor shows may show them as they are."
)

var _ permissionports.Prompter = (*sess)(nil)

func (s *sess) Ask(ctx context.Context, req permission.ApprovalRequest) (permission.Answer, error) {
	s.mu.Lock()
	tc, ok := s.tools[req.CallID]
	snapshot := toolCallUpdate{ToolCallID: req.CallID}
	if ok {
		snapshot = tc.snapshot
	}
	s.mu.Unlock()
	title := req.Action.AskTitle()
	if asker := req.Agent; asker != "" {
		title = "The " + s.a.cfg.Sanitizer.Reveal(asker) + " asks: " + title
		if !ok {
			snapshot = s.describe(req.CallID, req.Action)
		}
	}
	if req.Extension != "" {
		title = "The extension " + s.a.cfg.Sanitizer.Reveal(req.Extension) + " asks: " + title
		snapshot = s.describe(req.CallID, req.Action)
	}
	params := permissionParams{
		SessionID:   s.id,
		Title:       title,
		Description: s.askDescription(req),
		Subject:     permissionSubject{Type: "tool_call", ToolCall: snapshot},
		Options:     s.options(req),
	}
	s.endMessage()
	s.setState(stateBlocked)
	raw, err := s.a.conn.call(ctx, methodPermission, params)
	if ctx.Err() != nil {
		return permission.Answer{}, permission.ErrPromptCancelled
	}
	s.setState(stateRunning)
	if editorErr, answered := errors.AsType[*editorError](err); answered {
		s.notice("warning", fmt.Sprintf("the editor answered the permission request for %s with %v instead of a choice, so it counts as rejected", req.CallID, editorErr))
		return permission.Answer{Choice: permission.ChoiceDeny}, nil
	}
	if err != nil {
		s.notice("warning", fmt.Sprintf("the permission request for %s got no answer, so it counts as rejected: %v", req.CallID, err))
		return permission.Answer{Choice: permission.ChoiceDeny}, nil
	}
	return answer(raw, req), nil
}

func answer(raw []byte, req permission.ApprovalRequest) permission.Answer {
	var r permissionResult
	if err := json.Unmarshal(raw, &r); err != nil || r.Outcome == nil || r.Outcome.Outcome == nil || *r.Outcome.Outcome != "selected" || r.Outcome.OptionID == nil {
		return permission.Answer{Choice: permission.ChoiceDeny}
	}
	switch *r.Outcome.OptionID {
	case optionAllowOnce:
		return permission.Answer{Choice: permission.ChoiceAllowOnce}
	case optionAllowAlways:
		switch {
		case req.Action.Kind == permission.ActionCommand && req.Offer.AlwaysAllow:
			return permission.Answer{Choice: permission.ChoiceAlwaysAllow, Entry: permission.ExactEntry(req.Shell.Words...)}
		case req.Action.AllowsWholeTool() && req.Offer.AlwaysAllow:
			return permission.Answer{Choice: permission.ChoiceAlwaysAllow}
		}
	case optionSession:
		if req.Action.Kind == permission.ActionCommand && req.Offer.AllowSession {
			return permission.Answer{Choice: permission.ChoiceAllowSession}
		}
	}
	return permission.Answer{Choice: permission.ChoiceDeny}
}

func (s *sess) options(req permission.ApprovalRequest) []permissionOption {
	opts := []permissionOption{{OptionID: optionAllowOnce, Name: "Allow once", Kind: "allow_once"}}
	reveal := s.a.cfg.Sanitizer.Reveal
	switch {
	case req.Action.Kind == permission.ActionCommand && req.Offer.AlwaysAllow:
		command := reveal(strings.Join(req.Shell.Words, " "))
		opts = append(opts, permissionOption{
			OptionID: optionAllowAlways,
			Name:     fmt.Sprintf("Always allow %s (adds it to the allowlist in %s)", command, reveal(req.Offer.AllowlistPath)),
			Kind:     "allow_always",
		}, permissionOption{
			OptionID: optionSession,
			Name:     fmt.Sprintf("Allow %s for this session (kept in memory only)", command),
			Kind:     "allow_always",
		})
	case req.Action.Kind == permission.ActionMCP && req.Offer.AlwaysAllow:
		opts = append(opts, permissionOption{
			OptionID: optionAllowAlways,
			Name:     fmt.Sprintf("Always allow the MCP tool %s (adds it to %s in %s)", reveal(req.Action.Tool), permission.MCPAllowKey, reveal(req.Offer.AllowlistPath)),
			Kind:     "allow_always",
		})
	case req.Action.Kind == permission.ActionExtension && req.Offer.AlwaysAllow:
		opts = append(opts, permissionOption{
			OptionID: optionAllowAlways,
			Name:     fmt.Sprintf("Always allow the extension tool %s while its module is unchanged (adds it to %s in %s)", reveal(req.Action.Tool), permission.ExtensionAllowKey, reveal(req.Offer.AllowlistPath)),
			Kind:     "allow_always",
		})
	}
	return append(opts, permissionOption{OptionID: optionReject, Name: "Reject", Kind: "reject_once"})
}

func (s *sess) askDescription(req permission.ApprovalRequest) string {
	reveal := s.a.cfg.Sanitizer.Reveal
	var b strings.Builder
	a := req.Action
	switch a.Kind {
	case permission.ActionCommand:
		b.WriteString(fenced(reveal(a.Command)))
		if a.Input.Given() {
			b.WriteString("\nIts input:\n" + fenced(quoted(reveal(a.Input.Head))))
			if left := a.Input.NotShown(); left != "" {
				b.WriteString("\n" + left + "\n" + fenced(quoted(reveal(a.Input.Tail))))
			}
		}
		for _, hint := range req.Shell.Hints {
			b.WriteString("\n- " + string(hint))
		}
		if req.Shell.PathTrap != "" {
			b.WriteString("\n- " + reveal(req.Shell.PathTrap))
		}
	case permission.ActionEdit:
		b.WriteString(fenced(reveal(a.Edit.Path)))
		switch a.Edit.Location {
		case permission.LocationOutside:
			b.WriteString("\nThis file is outside the project.")
		case permission.LocationProtected:
			b.WriteString("\nThis is a protected path.")
		}
		if a.Edit.Target != "" {
			b.WriteString("\nIt is a symbolic link to:\n" + fenced(reveal(a.Edit.Target)))
		}
		b.WriteString(s.editChange(a.Edit))
	case permission.ActionRead:
		r := a.Read
		b.WriteString(fenced(reveal(r.Shown)))
		fmt.Fprintf(&b, "\n%s, %s.", r.Range(), r.Where())
		if r.Linked {
			b.WriteString("\nIt is a link to:\n" + fenced(reveal(r.Real)))
		}
	case permission.ActionSearch:
		r := a.Read
		b.WriteString(fenced(reveal(r.Shown)))
		fmt.Fprintf(&b, "\n%s, %s.", reveal(a.Search.Describe("")), r.Where())
		if r.Linked {
			b.WriteString("\nIt is a link to:\n" + fenced(reveal(r.Real)))
		}
	case permission.ActionExtension:
		fmt.Fprintf(&b, "Extension tool %s, input:\n%s", inlineCode(reveal(a.Tool)), fenced(reveal(a.Extension.Input)))
		if doors := a.Extension.DoorsInQuestion(); doors != "" {
			b.WriteString("\nIts open doors: " + inlineCode(reveal(doors)))
		}
	case permission.ActionMCP:
		fmt.Fprintf(&b, "Server %s, tool %s, arguments:\n%s", inlineCode(reveal(a.MCP.Server)), inlineCode(reveal(a.MCP.Tool)), fenced(reveal(a.MCP.Arguments)))
	}
	if a.OnlyHooksAsk() {
		call, text := a.AskedCall()
		b.WriteString(inlineCode(reveal(call)))
		if text != "" {
			b.WriteString("\n" + fenced(reveal(text)))
		}
	}
	for _, line := range req.Flags() {
		b.WriteString("\n⚑ " + reveal(line))
	}
	if req.OutcomeUnknownRepeat {
		b.WriteString("\nThis repeats an action whose outcome is unknown.")
	}
	if req.Notice != "" {
		b.WriteString("\n" + reveal(req.Notice))
	}
	if req.Extension != "" {
		b.WriteString("\nasked by the extension " + s.a.cfg.Sanitizer.RevealLine(req.Extension))
	}
	if req.Reason != "" {
		b.WriteString("\n" + reveal(req.Reason))
	}
	return b.String()
}

func (s *sess) editChange(e permission.EditChange) string {
	reveal := s.a.cfg.Sanitizer.Reveal
	if e.Change != "" {
		return "\nThe change: " + inlineCode(reveal(e.Change))
	}
	parts := []string{e.Diff}
	var b strings.Builder
	if e.Diff != "" && e.Location != permission.LocationOutside {
		b.WriteString("\nThe change:\n" + fenced(strings.Join(permission.ShortenLongLines(strings.Split(reveal(e.Diff), "\n")), "\n")))
	} else {
		parts = []string{e.OldText, e.NewText}
		b.WriteString("\nOld text:\n" + fenced(reveal(e.OldText)) + "\nNew text:\n" + fenced(reveal(e.NewText)))
	}
	for _, part := range parts {
		if reveal(part) != part {
			b.WriteString("\n" + escapedWarning)
			break
		}
	}
	return b.String()
}

func quoted(text string) string {
	return inputMark + strings.ReplaceAll(text, "\n", "\n"+inputMark)
}

func fenced(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "\n" + text + "\n" + fence
}

func inlineCode(text string) string {
	fence := "`"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + " " + text + " " + fence
}

func (s *sess) Report(_ context.Context, effect permission.Effect) error {
	path := effect.Path
	reason := ""
	if effect.Err != nil {
		reason = effect.Err.Error()
	}
	text := effect.Describe(path, reason)
	if text == "" {
		return nil
	}
	if back := effect.TakenBackWith(); back != "" {
		text += "; " + back
	}
	severity := "info"
	if effect.Kind == permission.EffectAllowlistFailed {
		severity = "warning"
	}
	s.notice(severity, text)
	if effect.Warning != "" {
		s.notice("warning", effect.Warning)
	}
	return nil
}
