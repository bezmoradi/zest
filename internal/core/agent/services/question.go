package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (rn *run) askUser(ctx context.Context, callID string, action permission.Action) (domain.Outcome, error) {
	q := domain.UserQuestion{CallID: callID, Question: action.Question, Choices: action.Choices.List()}
	if !domain.MayAskUser(rn.cfg.ParentCallID) {
		return domain.NobodyAnswers(), nil
	}
	res, err := rn.putToUser(ctx, q)
	switch {
	case err != nil:
		return domain.Outcome{}, fmt.Errorf("asking the model's question: %w", err)
	case ctx.Err() != nil:
		return domain.QuestionStopped(), nil
	case res.Refused == nil:
		return q.Answered(domain.HideKeysInProse(res.Answer, rn.cfg.HiddenKeys())), nil
	case res.Refused.Code == domain.DoorCancelled:
		return domain.QuestionNotAnswered(), nil
	case res.Refused.Code == domain.DoorNoUser:
		return domain.NobodyAnswers(), nil
	}
	return domain.Outcome{Status: domain.StatusFailed, Content: res.Refused.Message, IsError: true}, nil
}

func (rn *run) putToUser(ctx context.Context, q domain.UserQuestion) (domain.DoorAnswer, error) {
	refused := func(code, message string) (domain.DoorAnswer, error) {
		return domain.DoorAnswer{Refused: &domain.DoorError{Code: code, Message: message}}, nil
	}
	if rn.deps.Asker == nil {
		return refused(domain.DoorNoUser, "nobody can answer here")
	}
	if turns := rn.deps.Turns; turns != nil {
		if _, err := turns.Take(ctx); err != nil {
			return refused(domain.DoorCancelled, "the question was cancelled")
		}
		defer turns.Give()
	}
	answer, err := rn.deps.Asker.AskQuestion(ctx, q)
	switch {
	case errors.Is(err, domain.ErrNoUser):
		return refused(domain.DoorNoUser, err.Error())
	case errors.Is(err, domain.ErrQuestionCancelled) || ctx.Err() != nil:
		return refused(domain.DoorCancelled, "the question was cancelled")
	case err != nil:
		return domain.DoorAnswer{}, err
	case len(answer) > domain.MaxAnswerBytes:
		return refused(domain.DoorTooLarge, fmt.Sprintf("the answer is %d bytes, over %d", len(answer), domain.MaxAnswerBytes))
	}
	return domain.DoorAnswer{Answer: answer}, nil
}

type builderAsker struct {
	inner ports.Questioner
	asks  func(on bool)
}

func (a builderAsker) AskQuestion(ctx context.Context, q domain.UserQuestion) (string, error) {
	if a.inner == nil {
		return "", domain.ErrNoUser
	}
	q.Agent = domain.BuilderAgent
	a.asks(true)
	defer a.asks(false)
	return a.inner.AskQuestion(ctx, q)
}
