package terminal

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

type LineQuestion struct {
	Text      string
	Prompt    string
	Retry     string
	MostBytes int
	Accept    func(answer string) (string, bool)
}

func (p *Prompter) AskLine(ctx context.Context, q LineQuestion) (_ string, err error) {
	tty, err := os.OpenFile(ttyPath, os.O_RDWR, 0)
	if err != nil {
		return "", fmt.Errorf("%w: %w", domain.ErrNoChannel, err)
	}
	defer func() {
		if cerr := tty.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the terminal: %w", cerr))
		}
	}()
	l := newTTYLine(ctx, tty, p.sanitizer.Width)
	if err := l.write(l.wrap(q.Text)); err != nil {
		return "", err
	}
	for {
		answer, err := l.line(q.Prompt, q.MostBytes)
		if err != nil {
			return "", err
		}
		if answer != invalidAnswer {
			if accepted, ok := q.Accept(answer); ok {
				return accepted, nil
			}
		}
		if err := l.write(l.wrap(q.Retry)); err != nil {
			return "", err
		}
	}
}

func (p *Prompter) Sanitize(text string) string {
	return p.sanitizer.Sanitize(text)
}

func (l ttyLine) line(prompt string, most int) (string, error) {
	if err := discardInput(l.fd); err != nil {
		return "", fmt.Errorf("discard input typed before the question: %w", err)
	}
	if err := l.write(l.wrap(prompt)); err != nil {
		return "", err
	}
	text, err := readLine(l.ctx, l.fd, most)
	switch {
	case l.ctx.Err() != nil:
		return "", errors.Join(fmt.Errorf("%w: %w", domain.ErrPromptCancelled, l.ctx.Err()), l.write("\n"))
	case errors.Is(err, errAnswerTooLong):
		return invalidAnswer, nil
	case err != nil:
		return "", fmt.Errorf("%w: reading the answer: %w", domain.ErrPromptCancelled, err)
	}
	return text, nil
}
