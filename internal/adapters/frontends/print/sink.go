package print

import (
	"fmt"
	"io"
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type Config struct {
	Stdout    io.Writer
	Stderr    io.Writer
	Sanitizer contracts.Sanitizer
}

type Sink struct {
	cfg   Config
	final string
}

var _ ports.EventSink = (*Sink)(nil)

var endReasons = map[domain.EndReason]string{
	domain.EndFinished:            "finished",
	domain.EndLimit:               "limit",
	domain.EndOutputLimit:         "output_limit",
	domain.EndRefused:             "refused",
	domain.EndContextLimit:        "context_limit",
	domain.EndResponseInterrupted: "response_interrupted",
	domain.EndUnexpectedStop:      "unexpected_stop",
	domain.EndError:               "error",
	domain.EndCancelled:           "cancelled",
}

func New(cfg Config) *Sink {
	return &Sink{cfg: cfg}
}

func (s *Sink) Emit(ev domain.Event) error {
	switch ev.Kind {
	case domain.EventAssistantText:
		s.final = ev.Text
	case domain.EventActionRequested:
		s.progress(s.requested(ev.Action))
	case domain.EventDecision:
		if !ev.Decision.Allowed {
			s.progress(s.denied(ev))
		}
	case domain.EventActionResult:
		s.progress("  " + s.result(ev.Outcome))
	case domain.EventNotice:
		s.progress("zest: " + s.cfg.Sanitizer.Sanitize(ev.Text))
	case domain.EventRunEnd:
		return s.end(ev.End)
	}
	return nil
}

func (s *Sink) requested(a permission.Action) string {
	if a.Kind == permission.ActionEdit {
		return "✎ " + s.exact(a.Edit.Path)
	}
	return "$ " + strings.ReplaceAll(s.exact(a.Command), "\n", "\n> ")
}

func (s *Sink) end(end domain.RunEnd) error {
	if end.Reason != domain.EndFinished {
		line := "zest: run ended: " + endReason(end.Reason)
		if end.Limit != domain.LimitNone {
			line += " (" + string(end.Limit) + ")"
		}
		if end.Message != "" {
			line += ": " + s.cfg.Sanitizer.Sanitize(end.Message)
		}
		s.progress(line)
	}
	if s.final == "" {
		return nil
	}
	answer := s.cfg.Sanitizer.Sanitize(s.final)
	if !strings.HasSuffix(answer, "\n") {
		answer += "\n"
	}
	if _, err := io.WriteString(s.cfg.Stdout, answer); err != nil {
		return fmt.Errorf("write the final answer to stdout: %w", err)
	}
	return nil
}

func endReason(r domain.EndReason) string {
	if name, ok := endReasons[r]; ok {
		return name
	}
	return fmt.Sprintf("unknown (%d)", r)
}

func (s *Sink) denied(ev domain.Event) string {
	line := "  denied (" + s.cfg.Sanitizer.Sanitize(string(ev.Decision.Source)) + ")"
	if ev.Decision.Detail != "" {
		line += ": " + s.cfg.Sanitizer.Sanitize(ev.Decision.Detail)
	}
	return line
}

func (s *Sink) result(o domain.Outcome) string {
	switch o.Status {
	case domain.StatusCompleted:
		line := "completed"
		if o.HasExitCode {
			line = fmt.Sprintf("exit code %d", o.ExitCode)
		}
		if o.Truncated {
			line += ", output truncated"
		}
		return line
	case domain.StatusRejected:
		return "rejected: " + s.firstLine(o.Content)
	case domain.StatusFailed:
		return "failed: " + s.firstLine(o.Content)
	case domain.StatusTimedOut:
		return "timed out"
	case domain.StatusCancelled:
		return "cancelled"
	case domain.StatusNotRun:
		return "not run: " + s.cfg.Sanitizer.Sanitize(string(o.NotRun))
	}
	return fmt.Sprintf("unknown status %d", o.Status)
}

func (s *Sink) firstLine(text string) string {
	line, _, _ := strings.Cut(s.cfg.Sanitizer.Sanitize(text), "\n")
	return line
}

func (s *Sink) exact(text string) string {
	return s.cfg.Sanitizer.Reveal(text)
}

func (s *Sink) progress(line string) {
	_, _ = io.WriteString(s.cfg.Stderr, line+"\n")
}
