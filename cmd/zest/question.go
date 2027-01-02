package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/prompters/terminal"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type lineQuestioner struct {
	prompter *terminal.Prompter
}

var _ agentports.Questioner = lineQuestioner{}

func (q lineQuestioner) AskQuestion(ctx context.Context, question agentdomain.UserQuestion) (string, error) {
	clean := q.prompter.Sanitize
	var b strings.Builder
	fmt.Fprintf(&b, "\nQuestion from %s: %s\n%s\n", clean(question.From()), clean(question.Question), clean(question.AllowsNothing()))
	for i, c := range question.Choices {
		fmt.Fprintf(&b, "  %d  %s\n", i+1, clean(c.Text))
	}
	line := terminal.LineQuestion{
		Text: b.String(), Prompt: "Your answer, then Enter: ", MostBytes: agentdomain.MaxAnswerBytes,
		Retry:  fmt.Sprintf("Please keep the answer under %d bytes.\n", agentdomain.MaxAnswerBytes),
		Accept: func(answer string) (string, bool) { return strings.TrimSuffix(answer, "\r"), true },
	}
	if n := len(question.Choices); n > 0 {
		line.Prompt, line.Retry = fmt.Sprintf("Answer with a number from 1 to %d, then Enter: ", n), fmt.Sprintf("Please answer with a number from 1 to %d.\n", n)
		line.Accept = func(answer string) (string, bool) {
			k, err := strconv.Atoi(strings.TrimSpace(answer))
			if err != nil || k < 1 || k > n {
				return "", false
			}
			return question.Choices[k-1].Text, true
		}
	}
	promptOpen.Store(true)
	defer promptOpen.Store(false)
	answer, err := q.prompter.AskLine(ctx, line)
	switch {
	case errors.Is(err, permission.ErrInBackground):
		return "", fmt.Errorf("%w: %w", agentdomain.ErrNoUser, permission.ErrInBackground)
	case errors.Is(err, permission.ErrNoChannel):
		return "", fmt.Errorf("%w: there's no terminal", agentdomain.ErrNoUser)
	case errors.Is(err, permission.ErrPromptCancelled):
		return "", fmt.Errorf("%w: %w", agentdomain.ErrQuestionCancelled, err)
	}
	return answer, err
}
