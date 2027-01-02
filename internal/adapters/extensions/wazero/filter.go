package wazero

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
)

type commandReplacement struct {
	Stdout *string `json:"stdout"`
	Stderr *string `json:"stderr"`
}

type textReplacement struct {
	Text *string `json:"text"`
}

type outputReplacement struct {
	Output *string `json:"output"`
}

type answerReplacement struct {
	Answer *string `json:"answer"`
}

type filterAnswer struct {
	Action     *string             `json:"action"`
	Command    *commandReplacement `json:"command,omitzero"`
	Background *outputReplacement  `json:"background,omitzero"`
	Read       *textReplacement    `json:"read,omitzero"`
	Search     *textReplacement    `json:"search,omitzero"`
	Skill      *textReplacement    `json:"skill,omitzero"`
	MCP        *textReplacement    `json:"mcp,omitzero"`
	Explore    *answerReplacement  `json:"explore,omitzero"`
}

func (a filterAnswer) present() []string {
	var out []string
	for _, p := range []struct {
		source string
		set    bool
	}{
		{domain.SourceCommand, a.Command != nil},
		{domain.SourceBackground, a.Background != nil},
		{domain.SourceRead, a.Read != nil},
		{domain.SourceSearch, a.Search != nil},
		{domain.SourceSkill, a.Skill != nil},
		{domain.SourceMCP, a.MCP != nil},
		{domain.SourceExplore, a.Explore != nil},
	} {
		if p.set {
			out = append(out, p.source)
		}
	}
	return out
}

func (a filterAnswer) text(source string) (string, bool) {
	var text *string
	switch source {
	case domain.SourceBackground:
		if a.Background != nil {
			text = a.Background.Output
		}
	case domain.SourceRead:
		text = textOf(a.Read)
	case domain.SourceSearch:
		text = textOf(a.Search)
	case domain.SourceSkill:
		text = textOf(a.Skill)
	case domain.SourceMCP:
		text = textOf(a.MCP)
	case domain.SourceExplore:
		if a.Explore != nil {
			text = a.Explore.Answer
		}
	}
	if text == nil {
		return "", false
	}
	return *text, true
}

func textOf(r *textReplacement) *string {
	if r == nil {
		return nil
	}
	return r.Text
}

var replacementShapes = map[string]string{
	domain.SourceCommand:    `"command": {"stdout", "stderr"}`,
	domain.SourceBackground: `"background": {"output"}`,
	domain.SourceRead:       `"read": {"text"}`,
	domain.SourceSearch:     `"search": {"text"}`,
	domain.SourceSkill:      `"skill": {"text"}`,
	domain.SourceMCP:        `"mcp": {"text"}`,
	domain.SourceExplore:    `"explore": {"answer"}`,
}

func filterPayload(raw domain.RawResult) (string, map[string]any) {
	switch {
	case raw.Command != nil:
		c := raw.Command
		cmd := map[string]any{"line": c.Line, "status": "completed", "stdout": stream(c.Stdout), "stderr": stream(c.Stderr)}
		if c.TimedOut {
			cmd["status"] = "timed_out"
		}
		if c.HasExitCode {
			cmd["exit_code"] = c.ExitCode
		}
		if c.Signal != "" {
			cmd["signal"] = c.Signal
		}
		return domain.SourceCommand, cmd
	case raw.Background != nil:
		b := raw.Background
		bg := map[string]any{"shell_id": b.ShellID, "line": b.Line, "state": "running", "output": stream(b.Output), "left_out_bytes": b.LeftOutBytes}
		if !b.Running {
			bg["state"] = "ended"
		}
		if b.HasExitCode {
			bg["exit_code"] = b.ExitCode
		}
		if b.Signal != "" {
			bg["signal"] = b.Signal
		}
		return domain.SourceBackground, bg
	case raw.Read != nil:
		r := raw.Read
		read := map[string]any{"path": r.Path, "first_line": r.FirstLine, "last_line": r.LastLine, "text": stream(r.Text)}
		if r.TotalLines > 0 {
			read["total_lines"] = r.TotalLines
		}
		return domain.SourceRead, read
	case raw.Search != nil:
		sr := raw.Search
		matches := make([]any, len(sr.Matches))
		for i, m := range sr.Matches {
			matches[i] = object(map[string]any{"path": m.Path, "line": m.Line, "text": m.Text})
		}
		files := sr.Files
		if files == nil {
			files = []string{}
		}
		return domain.SourceSearch, map[string]any{"path": sr.Path, "pattern": sr.Pattern, "name": sr.Name, "matches": matches, "files": files, "complete": sr.Complete}
	case raw.Skill != nil:
		return domain.SourceSkill, map[string]any{"skill": raw.Skill.Skill, "file": raw.Skill.File, "text": stream(raw.Skill.Text)}
	case raw.MCP != nil:
		m := raw.MCP
		blocks := make([]any, len(m.Blocks))
		for i, b := range m.Blocks {
			blocks[i] = object(map[string]any{"kind": b.Kind, "text": b.Text})
		}
		return domain.SourceMCP, map[string]any{"server": m.Server, "name": m.Name, "arguments": m.Arguments, "is_error": m.IsError, "blocks": blocks, "text": stream(m.Text)}
	case raw.Explore != nil:
		return domain.SourceExplore, map[string]any{"helper": raw.Explore.Helper, "question": raw.Explore.Question, "answer": stream(raw.Explore.Answer)}
	}
	return "", nil
}

func (s *Session) Filter(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, in domain.FilterInput) (domain.FilterReply, error) {
	payload := map[string]any{
		"tool":             in.Tool,
		"call_id":          in.CallID,
		"source":           in.Raw.Source,
		"max_output_bytes": in.Raw.MaxOutputBytes,
		"root":             in.Root,
	}
	if key, fields := filterPayload(in.Raw); fields != nil {
		payload[key] = object(fields)
	}
	raw, err := s.run(ctx, scope, doors, e, domain.KindOutputFilter, payload, answerLimit(in.Raw.MaxOutputBytes))
	if err != nil {
		return domain.FilterReply{}, err
	}
	var answer filterAnswer
	if err := strict(raw, &answer); err != nil {
		return domain.FilterReply{}, badOutput("%s", wireProblem(err))
	}
	if answer.Action == nil {
		return domain.FilterReply{}, badOutput("output_filter has no action")
	}
	var reply domain.FilterReply
	switch *answer.Action {
	case "keep":
		if len(answer.present()) > 0 {
			return domain.FilterReply{}, badOutput("output_filter keeps but holds a replacement")
		}
		return reply, nil
	case "replace":
	default:
		return domain.FilterReply{}, badOutput("output_filter's action %q is neither keep nor replace", *answer.Action)
	}
	reply.Replace = true
	present := answer.present()
	shape := badOutput("output_filter replaces without %s", replacementShapes[in.Raw.Source])
	if len(present) != 1 || present[0] != in.Raw.Source {
		return domain.FilterReply{}, shape
	}
	if in.Raw.Source == domain.SourceCommand {
		if answer.Command.Stdout == nil || answer.Command.Stderr == nil {
			return domain.FilterReply{}, shape
		}
		reply.Stdout, reply.Stderr = *answer.Command.Stdout, *answer.Command.Stderr
	} else {
		text, ok := answer.text(in.Raw.Source)
		if !ok {
			return domain.FilterReply{}, shape
		}
		reply.Text = text
	}
	if n := reply.Bytes(); n > in.Raw.MaxOutputBytes {
		return domain.FilterReply{}, &domain.RunError{Reason: domain.ReasonTooLong, Detail: "its replacement is " + domain.ByteCount(n) + ", over the tool's " + domain.ByteCount(in.Raw.MaxOutputBytes)}
	}
	return reply, nil
}
