package wazero

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type userRequest struct {
	Op       string    `json:"op"`
	Text     *string   `json:"text"`
	Question *string   `json:"question"`
	Choices  *[]string `json:"choices"`
}

var userFields = map[string][]string{
	domain.DoorUserShow: {"text"},
	domain.DoorUserAsk:  {"question", "choices"},
}

func decodeOp(data []byte, req any, op *string, opFields map[string][]string, choices string) *domain.DoorError {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(data, &fields); err != nil {
		return badRequest(err).err
	}
	if err := strict(data, req); err != nil {
		return badRequest(err).err
	}
	allowed, ok := opFields[*op]
	if !ok {
		return refused(domain.DoorBadRequest, "%s", choices).err
	}
	for name := range fields {
		if name != "op" && !slices.Contains(allowed, name) {
			return refused(domain.DoorBadRequest, "%s isn't a field of %s", name, *op).err
		}
	}
	return nil
}

func (d *doorCall) user(ctx context.Context, data []byte) doorAnswer {
	var req userRequest
	if problem := decodeOp(data, &req, &req.Op, userFields, "op must be show or ask"); problem != nil {
		return doorAnswer{err: problem}
	}
	if req.Op == domain.DoorUserShow {
		return d.userShow(ctx, req)
	}
	return d.userAsk(ctx, req)
}

func (d *doorCall) userShow(ctx context.Context, req userRequest) doorAnswer {
	text, problem := domain.DoorText("text", req.Text)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	if closed := d.request.Closed(permission.DoorUser); closed != nil {
		return d.refusal(ctx, domain.DoorUse{Door: permission.DoorUser}, closed)
	}
	if over := d.request.Operation(); over != nil {
		return doorAnswer{err: &over.Problem}
	}
	d.record(ctx, domain.DoorUse{Door: permission.DoorUser, User: domain.DoorUserUse{Op: domain.DoorUserShow, Text: text}})
	return doorAnswer{ok: map[string]any{}}
}

func (d *doorCall) userAsk(ctx context.Context, req userRequest) doorAnswer {
	question, problem := domain.DoorQuestion(d.ext.Name, req.Question, req.Choices)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	if over := d.request.Operation(); over != nil {
		return doorAnswer{err: &over.Problem}
	}
	use := domain.DoorUse{Door: permission.DoorUser, User: domain.DoorUserUse{Op: domain.DoorUserAsk, Text: question.Question}}
	started := time.Now()
	d.timer.Pause()
	res, err := d.keeper.Ask(ctx, d.scope, question)
	d.timer.Resume(0)
	use.Duration = time.Since(started)
	if err != nil {
		d.keepFatal(err)
		return refused(domain.DoorFailed, "the question couldn't be asked")
	}
	if res.Refused != nil {
		use.Error, use.Message = res.Refused.Code, res.Refused.Message
		d.record(ctx, use)
		return doorAnswer{err: res.Refused}
	}
	use.User.Answer = res.Answer
	d.record(ctx, use)
	return doorAnswer{ok: map[string]any{"answer": res.Answer}}
}
