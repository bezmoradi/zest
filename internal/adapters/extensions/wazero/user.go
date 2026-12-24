package wazero

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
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

func userText(name string, text *string) (string, *domain.DoorError) {
	switch {
	case text == nil:
		return "", refused(domain.DoorBadRequest, "%s is required", name).err
	case len(*text) > domain.MaxDoorShowBytes:
		return "", refused(domain.DoorTooLarge, "%s is %d bytes, over %d", name, len(*text), domain.MaxDoorShowBytes).err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(*text), "\n")
	if line = strings.TrimSpace(line); line == "" {
		return "", refused(domain.DoorBadRequest, "%s must have some text on its first line", name).err
	}
	return line, nil
}

func (d *doorCall) userShow(ctx context.Context, req userRequest) doorAnswer {
	text, problem := userText("text", req.Text)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	if a, over := d.operation(); over {
		return a
	}
	d.record(ctx, domain.DoorUse{Door: permission.DoorUser, User: domain.DoorUserUse{Op: domain.DoorUserShow, Text: text}})
	return doorAnswer{ok: map[string]any{}}
}

func (d *doorCall) userAsk(ctx context.Context, req userRequest) doorAnswer {
	question, problem := userText("question", req.Question)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	var choices []string
	if req.Choices != nil {
		if len(*req.Choices) == 0 || len(*req.Choices) > domain.MaxDoorChoices {
			return refused(domain.DoorBadRequest, "choices must have 1 to %d entries, or be left out for a free-text answer", domain.MaxDoorChoices)
		}
		for i := range *req.Choices {
			choice, problem := userText("each choice", &(*req.Choices)[i])
			if problem != nil {
				return doorAnswer{err: problem}
			}
			choices = append(choices, choice)
		}
	}
	if a, over := d.operation(); over {
		return a
	}
	use := domain.DoorUse{Door: permission.DoorUser, User: domain.DoorUserUse{Op: domain.DoorUserAsk, Text: question}}
	started := time.Now()
	d.timer.Pause()
	res, err := d.keeper.Ask(ctx, d.scope, domain.DoorQuestion{Entry: d.ext.Name, Question: question, Choices: choices})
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
