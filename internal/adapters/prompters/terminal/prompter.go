package terminal

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/bezmoradi/zest/internal/core/contracts"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const ttyPath = "/dev/tty"

type Config struct {
	Sanitizer contracts.Sanitizer
	Open      func() (io.ReadWriteCloser, error)
}

type Prompter struct {
	sanitizer contracts.Sanitizer
	open      func() (io.ReadWriteCloser, error)
}

var _ ports.Prompter = (*Prompter)(nil)

func New(cfg Config) *Prompter {
	open := cfg.Open
	if open == nil {
		open = openTTY
	}
	return &Prompter{sanitizer: cfg.Sanitizer, open: open}
}

func openTTY() (io.ReadWriteCloser, error) {
	return os.OpenFile(ttyPath, os.O_RDWR, 0)
}

type line struct {
	text string
	err  error
}

func (p *Prompter) Ask(ctx context.Context, req domain.ApprovalRequest) (domain.Answer, error) {
	tty, err := p.open()
	if err != nil {
		return domain.Answer{}, fmt.Errorf("%w: %w", domain.ErrNoChannel, err)
	}
	defer func() { _ = tty.Close() }()

	if _, err := io.WriteString(tty, p.describe(req)); err != nil {
		return domain.Answer{}, fmt.Errorf("write approval prompt: %w", err)
	}

	lines := make(chan line)
	done := make(chan struct{})
	defer close(done)
	go readLines(tty, lines, done)

	for {
		if _, err := io.WriteString(tty, "Allow? [y]es once / [n]o: "); err != nil {
			return domain.Answer{}, fmt.Errorf("write approval prompt: %w", err)
		}
		select {
		case <-ctx.Done():
			return domain.Answer{}, fmt.Errorf("%w: %w", domain.ErrPromptCancelled, ctx.Err())
		case l := <-lines:
			if ctx.Err() != nil {
				return domain.Answer{}, fmt.Errorf("%w: %w", domain.ErrPromptCancelled, ctx.Err())
			}
			if l.err != nil {
				return domain.Answer{}, fmt.Errorf("%w: read answer: %w", domain.ErrPromptCancelled, l.err)
			}
			switch strings.ToLower(strings.TrimSpace(l.text)) {
			case "y", "yes":
				return domain.Answer{Choice: domain.ChoiceAllowOnce}, nil
			case "", "n", "no":
				return domain.Answer{Choice: domain.ChoiceDeny}, nil
			}
			if _, err := io.WriteString(tty, "Please answer y or n.\n"); err != nil {
				return domain.Answer{}, fmt.Errorf("write approval prompt: %w", err)
			}
		}
	}
}

func readLines(r io.Reader, lines chan<- line, done <-chan struct{}) {
	br := bufio.NewReader(r)
	for {
		text, err := br.ReadString('\n')
		select {
		case lines <- line{text: text, err: err}:
		case <-done:
			return
		}
		if err != nil {
			return
		}
	}
}

func (p *Prompter) describe(req domain.ApprovalRequest) string {
	var b strings.Builder
	b.WriteString("\nZest needs your approval to run a command.\n")
	fmt.Fprintf(&b, "  tool:    %s\n", p.exact(req.Action.Tool))
	fmt.Fprintf(&b, "  runs in: %s\n", p.exact(req.SessionRoot))
	b.WriteString("  command:\n")
	for cmdLine := range strings.SplitSeq(p.exact(req.Action.Command), "\n") {
		fmt.Fprintf(&b, "    %s\n", cmdLine)
	}
	return b.String()
}

func (p *Prompter) exact(text string) string {
	return p.sanitizer.Reveal(text)
}
