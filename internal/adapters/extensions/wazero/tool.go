package wazero

import (
	"context"
	"encoding/json/jsontext"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
)

type toolAnswer struct {
	Text    *string `json:"text"`
	IsError *bool   `json:"is_error"`
}

func (s *Session) CallTool(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, tool, input string) (string, bool, error) {
	payload := map[string]any{
		"name":             tool,
		"call_id":          scope.CallID,
		"input":            jsontext.Value(input),
		"max_output_bytes": domain.FilterOutputCap,
		"root":             scope.Root,
	}
	raw, err := s.run(ctx, scope, doors, e, domain.KindTool, payload, domain.FilterOutputCap)
	if err != nil {
		return "", false, err
	}
	var answer toolAnswer
	if err := strict(raw, &answer); err != nil {
		return "", false, badOutput("%s", wireProblem(err))
	}
	if answer.Text == nil || answer.IsError == nil {
		return "", false, badOutput("tool needs text and is_error")
	}
	if n := len(*answer.Text); n > domain.FilterOutputCap {
		return "", false, &domain.RunError{Reason: domain.ReasonTooLong, Detail: "its result is " + domain.ByteCount(n) + ", over " + domain.ByteCount(domain.FilterOutputCap)}
	}
	return *answer.Text, *answer.IsError, nil
}
