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
	m, problem := req.ask().Model()
	if problem != nil {
		return doorAnswer{err: problem}
	}
	if refusal := d.request.ModelCall(); refusal != nil {
		return d.refusal(ctx, domain.DoorUse{Door: permission.DoorModel}, refusal)
	}
	started := time.Now()
	res, err := d.keeper.Model(ctx, d.scope, m)
	use := domain.DoorUse{Door: permission.DoorModel, Duration: time.Since(started), Model: domain.DoorModelUse{InputTokens: res.InputTokens, OutputTokens: res.OutputTokens, CostMicroUSD: res.CostMicroUSD, CostUnknown: res.CostUnknown}}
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

func (r modelRequest) ask() domain.DoorModelAsk {
	ask := domain.DoorModelAsk{System: r.System, MaxTokens: r.MaxTokens}
	if r.Messages != nil {
		for _, m := range *r.Messages {
			ask.Messages = append(ask.Messages, domain.DoorModelAskMessage(m))
		}
	}
	return ask
}
