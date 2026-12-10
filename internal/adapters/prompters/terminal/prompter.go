package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/contracts"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	ttyPath        = "/dev/tty"
	waitStep       = 100 * time.Millisecond
	maxAnswerBytes = 64
)

var errAnswerTooLong = errors.New("answer too long")

type Config struct {
	Sanitizer contracts.Sanitizer
}

type Prompter struct {
	sanitizer contracts.Sanitizer
}

var _ ports.Prompter = (*Prompter)(nil)

func New(cfg Config) *Prompter {
	return &Prompter{sanitizer: cfg.Sanitizer}
}

func (p *Prompter) Ask(ctx context.Context, req domain.ApprovalRequest) (domain.Answer, error) {
	tty, err := os.OpenFile(ttyPath, os.O_RDWR, 0)
	if err != nil {
		return domain.Answer{}, fmt.Errorf("%w: %w", domain.ErrNoChannel, err)
	}
	defer func() { _ = tty.Close() }()
	fd := int(tty.Fd())

	if _, err := io.WriteString(tty, p.describe(req)); err != nil {
		return domain.Answer{}, fmt.Errorf("write approval prompt: %w", err)
	}
	for {
		if _, err := io.WriteString(tty, "Allow? [y]es once / [n]o: "); err != nil {
			return domain.Answer{}, fmt.Errorf("write approval prompt: %w", err)
		}
		if err := discardInput(fd); err != nil {
			return domain.Answer{}, fmt.Errorf("discard input typed before the prompt: %w", err)
		}
		text, err := readLine(ctx, fd)
		switch {
		case ctx.Err() != nil:
			return domain.Answer{}, fmt.Errorf("%w: %w", domain.ErrPromptCancelled, ctx.Err())
		case errors.Is(err, errAnswerTooLong):
		case err != nil:
			return domain.Answer{}, fmt.Errorf("%w: read answer: %w", domain.ErrPromptCancelled, err)
		default:
			switch strings.ToLower(strings.TrimSpace(text)) {
			case "y", "yes":
				return domain.Answer{Choice: domain.ChoiceAllowOnce}, nil
			case "", "n", "no":
				return domain.Answer{Choice: domain.ChoiceDeny}, nil
			}
		}
		if _, err := io.WriteString(tty, "Please answer y or n.\n"); err != nil {
			return domain.Answer{}, fmt.Errorf("write approval prompt: %w", err)
		}
	}
}

func readLine(ctx context.Context, fd int) (string, error) {
	var line []byte
	tooLong := false
	var buf [256]byte
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		ready, err := waitReadable(fd, waitStep)
		if err != nil && !errors.Is(err, unix.EINTR) {
			return "", err
		}
		if !ready {
			continue
		}
		n, err := unix.Read(fd, buf[:])
		if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
			continue
		}
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", io.EOF
		}
		chunk := buf[:n]
		end := len(chunk)
		for i, b := range chunk {
			if b == '\n' {
				end = i
				break
			}
		}
		if len(line)+end > maxAnswerBytes {
			tooLong = true
		} else {
			line = append(line, chunk[:end]...)
		}
		if end < len(chunk) {
			if tooLong {
				return "", errAnswerTooLong
			}
			return string(line), nil
		}
	}
}

func (p *Prompter) describe(req domain.ApprovalRequest) string {
	if req.Action.Kind == domain.ActionEdit {
		return p.describeEdit(req)
	}
	var b strings.Builder
	b.WriteString("\nZest needs your approval to run a command.\n")
	fmt.Fprintf(&b, "  tool:    %s\n", p.exact(req.Action.Tool))
	fmt.Fprintf(&b, "  runs in: %s\n", p.exact(req.SessionRoot))
	b.WriteString("  command:\n")
	for cmdLine := range strings.SplitSeq(p.exact(req.Action.Command), "\n") {
		fmt.Fprintf(&b, "    %s\n", cmdLine)
	}
	if len(req.Shell.Hints) > 0 {
		hints := make([]string, len(req.Shell.Hints))
		for i, h := range req.Shell.Hints {
			hints[i] = string(h)
		}
		fmt.Fprintf(&b, "  note:    %s\n", strings.Join(hints, " · "))
	}
	if req.Shell.PathTrap != "" {
		fmt.Fprintf(&b, "  PATH:    %s\n", p.exact(req.Shell.PathTrap))
	}
	return b.String()
}

func (p *Prompter) describeEdit(req domain.ApprovalRequest) string {
	change := req.Action.Edit
	var b strings.Builder
	b.WriteString("\nZest needs your approval to apply an edit.\n")
	fmt.Fprintf(&b, "  file:    %s\n", p.exact(change.Path))
	if change.Target != "" {
		fmt.Fprintf(&b, "  leads to: %s\n", p.exact(change.Target))
	}
	fmt.Fprintf(&b, "  where:   %s\n", change.Location.Describe())
	if change.Location == domain.LocationOutside || change.Diff == "" {
		b.WriteString("  old text:\n")
		p.indent(&b, change.OldText)
		b.WriteString("  new text:\n")
		p.indent(&b, change.NewText)
		return b.String()
	}
	b.WriteString("  diff:\n")
	p.indent(&b, strings.TrimSuffix(change.Diff, "\n"))
	return b.String()
}

func (p *Prompter) indent(b *strings.Builder, text string) {
	for line := range strings.SplitSeq(p.exact(text), "\n") {
		fmt.Fprintf(b, "    %s\n", line)
	}
}

func (p *Prompter) exact(text string) string {
	return p.sanitizer.Reveal(text)
}
