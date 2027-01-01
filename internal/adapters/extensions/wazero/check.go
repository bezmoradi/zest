package wazero

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
)

type checkAnswer struct {
	Action  *string `json:"action"`
	Message *string `json:"message,omitzero"`
	Reason  *string `json:"reason,omitzero"`
}

func (s *Session) Check(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, in domain.CheckInput) (domain.CheckReply, error) {
	payload := map[string]any{"call_id": in.CallID, "root": in.Root}
	switch {
	case in.Command != nil:
		c := in.Command
		payload["tool"] = in.Tool
		payload["line"] = c.Line
		payload["background"] = c.Background
		payload["autopilot"] = c.Autopilot
		if c.Args != nil {
			payload["args"] = c.Args
		}
	case in.Edit != nil:
		e := in.Edit
		payload["path"] = e.Path
		payload["location"] = e.Location
		payload["create"] = e.Create
		payload["old_text"] = e.OldText
		payload["new_text"] = e.NewText
		if e.Diff != nil {
			payload["diff"] = stream(*e.Diff)
		}
		if e.After != nil {
			payload["after"] = stream(*e.After)
		}
	}
	raw, err := s.run(ctx, scope, doors, e, in.Kind, payload, answerLimit(maxCheckText))
	if err != nil {
		return domain.CheckReply{}, err
	}
	var answer checkAnswer
	if err := strict(raw, &answer); err != nil {
		return domain.CheckReply{}, badOutput("%s", wireProblem(err))
	}
	if answer.Action == nil {
		return domain.CheckReply{}, badOutput("%s has no action", in.Kind)
	}
	reply := domain.CheckReply{Action: *answer.Action}
	switch reply.Action {
	case domain.CheckPass:
		if answer.Message != nil || answer.Reason != nil {
			return domain.CheckReply{}, badOutput("%s passes but holds a message or reason", in.Kind)
		}
	case domain.CheckWarn:
		if answer.Message == nil || answer.Reason != nil {
			return domain.CheckReply{}, badOutput("%s warns without exactly a message", in.Kind)
		}
		reply.Message = *answer.Message
		err = oneLine(reply.Message, "message")
	case domain.CheckBlock:
		if answer.Reason == nil || answer.Message != nil {
			return domain.CheckReply{}, badOutput("%s blocks without exactly a reason", in.Kind)
		}
		reply.Message = *answer.Reason
		err = oneLine(reply.Message, "reason")
	default:
		return domain.CheckReply{}, badOutput("%s's action %q is none of pass, warn and block", in.Kind, reply.Action)
	}
	if err != nil {
		return domain.CheckReply{}, err
	}
	return reply, nil
}
