package wazero

import (
	"context"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type modelRequest struct {
	System    *string         `json:"system"`
	Messages  *[]modelMessage `json:"messages"`
	MaxTokens *int            `json:"max_tokens"`
}

type modelMessage struct {
	Role *string `json:"role"`
	Text *string `json:"text"`
}

func (d *doorCall) model(ctx context.Context, data []byte) doorAnswer {
	var req modelRequest
	if err := strict(data, &req); err != nil {
		return badRequest(err)
	}
	m, problem := modelCall(d.ext.Name, req)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	if d.modelCalls >= domain.MaxDoorModelCalls {
		return refused(domain.DoorLimit, "this request already made %d model calls", domain.MaxDoorModelCalls)
	}
	if a, over := d.operation(); over {
		return a
	}
	d.modelCalls++
	started := time.Now()
	res, err := d.keeper.Model(ctx, d.scope, m)
	use := domain.DoorUse{Door: permission.DoorModel, Duration: time.Since(started), Model: domain.DoorModelUse{InputTokens: res.InputTokens, OutputTokens: res.OutputTokens, CostMicroUSD: res.CostMicroUSD}}
	if err != nil {
		d.keepFatal(err)
		return refused(domain.DoorFailed, "the model call couldn't be recorded")
	}
	refusal := res.Refused
	switch {
	case d.timer.TimedOut():
		refusal = &domain.DoorError{Code: domain.DoorTimedOut, Message: "the request's time ran out"}
	case ctx.Err() != nil:
		refusal = &domain.DoorError{Code: domain.DoorCancelled, Message: "the request was cancelled"}
	}
	if refusal != nil {
		use.Error, use.Message = refusal.Code, refusal.Message
		d.record(ctx, use)
		return doorAnswer{err: refusal}
	}
	d.record(ctx, use)
	return doorAnswer{ok: map[string]any{"text": res.Text, "stop": res.Stop, "input_tokens": res.InputTokens, "output_tokens": res.OutputTokens}}
}

func modelCall(entry string, req modelRequest) (domain.DoorModel, *domain.DoorError) {
	bad := func(format string, args ...any) (domain.DoorModel, *domain.DoorError) {
		return domain.DoorModel{}, refused(domain.DoorBadRequest, format, args...).err
	}
	if req.Messages == nil || len(*req.Messages) == 0 {
		return bad("messages needs at least one message")
	}
	if req.MaxTokens == nil || *req.MaxTokens < 1 || *req.MaxTokens > domain.MaxDoorModelTokens {
		return bad("max_tokens must be 1 to %d", domain.MaxDoorModelTokens)
	}
	m := domain.DoorModel{Entry: entry, MaxTokens: *req.MaxTokens}
	size := 0
	if req.System != nil {
		m.System = *req.System
		size += len(m.System)
	}
	for i, msg := range *req.Messages {
		want := domain.DoorModelUser
		if i%2 == 1 {
			want = domain.DoorModelAssistant
		}
		if msg.Role == nil || msg.Text == nil {
			return bad("message %d needs role and text", i+1)
		}
		if *msg.Role != want {
			return bad("message %d has role %q; messages alternate user and assistant, starting with user", i+1, *msg.Role)
		}
		size += len(*msg.Text)
		m.Messages = append(m.Messages, domain.DoorModelMessage{Role: *msg.Role, Text: *msg.Text})
	}
	if size > domain.MaxDoorModelBytes {
		return domain.DoorModel{}, refused(domain.DoorTooLarge, "the system and messages are %d bytes, over %d", size, domain.MaxDoorModelBytes).err
	}
	return m, nil
}
