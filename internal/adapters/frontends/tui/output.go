package tui

import (
	"fmt"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const shownOutputLines = 6

func summary(o agentdomain.Outcome, firstLine func(string) string) (string, string) {
	switch o.Status {
	case agentdomain.StatusCompleted:
		text := "completed"
		kind := "ok"
		if o.HasExitCode {
			text = fmt.Sprintf("exit %d", o.ExitCode)
			if o.ExitCode != 0 {
				kind = "bad"
			}
		} else if o.Signal != "" {
			text, kind = "ended by signal "+o.Signal, "bad"
		}
		if o.Truncated {
			text += ", output truncated"
		}
		return text, kind
	case agentdomain.StatusTimedOut:
		return "timed out", "warn"
	case agentdomain.StatusCancelled:
		return "cancelled", "warn"
	case agentdomain.StatusNotRun:
		return "not run (" + string(o.NotRun) + ")", "warn"
	case agentdomain.StatusRejected:
		return "rejected: " + firstLine(o.Content), "bad"
	case agentdomain.StatusFailed:
		return "failed: " + firstLine(o.Content), "bad"
	}
	return fmt.Sprintf("unknown result %d", o.Status), "bad"
}

func succeeded(o agentdomain.Outcome) bool {
	return o.Status == agentdomain.StatusCompleted && o.HasExitCode && o.ExitCode == 0
}

func lineCount(n int) string {
	if n == 0 {
		return "no output"
	}
	return plural(n, "line", "lines")
}

func commandOutput(o agentdomain.Outcome) []string {
	switch o.Status {
	case agentdomain.StatusCompleted, agentdomain.StatusTimedOut, agentdomain.StatusCancelled:
	default:
		return nil
	}
	lines := strings.Split(o.Content, "\n")
	i := 0
	for i < len(lines) && i < 2 && isStatusLine(lines[i]) {
		i++
	}
	if i >= len(lines) || !isStreamHeader(lines[i], "stdout") {
		return nil
	}
	stdoutAt := i
	stderrAt := -1
	for j := len(lines) - 1; j > stdoutAt; j-- {
		if isStreamHeader(lines[j], "stderr") {
			stderrAt = j
			break
		}
	}
	if stderrAt < 0 {
		return nil
	}
	out := append([]string{}, lines[stdoutAt+1:stderrAt]...)
	return append(out, lines[stderrAt+1:]...)
}

func isStatusLine(line string) bool {
	for _, prefix := range []string{"exit code: ", "cancelled: ", "timed out: "} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func isStreamHeader(line, label string) bool {
	if line == label+":" || line == label+": empty" {
		return true
	}
	return strings.HasPrefix(line, label+" (truncated: ") && strings.HasSuffix(line, "):")
}
