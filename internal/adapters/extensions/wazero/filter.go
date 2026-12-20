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

type filterAnswer struct {
	Action  *string             `json:"action"`
	Command *commandReplacement `json:"command,omitzero"`
	Read    *textReplacement    `json:"read,omitzero"`
}

func (s *Session) Filter(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, in domain.FilterInput) (domain.FilterReply, error) {
	payload := map[string]any{
		"tool":             in.Tool,
		"call_id":          in.CallID,
		"source":           in.Raw.Source,
		"max_output_bytes": in.Raw.MaxOutputBytes,
		"root":             in.Root,
	}
	switch {
	case in.Raw.Command != nil:
		c := in.Raw.Command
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
		payload[domain.SourceCommand] = object(cmd)
	case in.Raw.Read != nil:
		r := in.Raw.Read
		read := map[string]any{"path": r.Path, "first_line": r.FirstLine, "last_line": r.LastLine, "text": stream(r.Text)}
		if r.TotalLines > 0 {
			read["total_lines"] = r.TotalLines
		}
		payload[domain.SourceRead] = object(read)
	}
	raw, err := s.run(ctx, scope, doors, e, domain.KindOutputFilter, payload, in.Raw.MaxOutputBytes)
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
		if answer.Command != nil || answer.Read != nil {
			return domain.FilterReply{}, badOutput("output_filter keeps but holds a replacement")
		}
		return reply, nil
	case "replace":
	default:
		return domain.FilterReply{}, badOutput("output_filter's action %q is neither keep nor replace", *answer.Action)
	}
	reply.Replace = true
	switch in.Raw.Source {
	case domain.SourceCommand:
		if answer.Command == nil || answer.Read != nil || answer.Command.Stdout == nil || answer.Command.Stderr == nil {
			return domain.FilterReply{}, badOutput("output_filter replaces without \"command\": {\"stdout\", \"stderr\"}")
		}
		reply.Stdout, reply.Stderr = *answer.Command.Stdout, *answer.Command.Stderr
	case domain.SourceRead:
		if answer.Read == nil || answer.Command != nil || answer.Read.Text == nil {
			return domain.FilterReply{}, badOutput("output_filter replaces without \"read\": {\"text\"}")
		}
		reply.Text = *answer.Read.Text
	}
	if n := reply.Bytes(); n > in.Raw.MaxOutputBytes {
		return domain.FilterReply{}, &domain.RunError{Reason: domain.ReasonTooLong, Detail: "its replacement is " + domain.ByteCount(n) + ", over the tool's " + domain.ByteCount(in.Raw.MaxOutputBytes)}
	}
	return reply, nil
}
