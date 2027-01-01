package tui

import (
	"fmt"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const shownOutputLines = 6

func summary(o agentdomain.Outcome, firstLine func(string) string) (string, kind) {
	switch o.Status {
	case agentdomain.StatusCompleted:
		text := "completed"
		how := asDone
		if o.HasExitCode {
			text = fmt.Sprintf("exit %d", o.ExitCode)
			if o.ExitCode != 0 {
				how = asError
			}
		} else if o.Signal != "" {
			text, how = endedBySignal+o.Signal, asError
		}
		if o.Truncated {
			text += ", output truncated"
		}
		return text, how
	case agentdomain.StatusTimedOut:
		return o.TimedOut(), asWarning
	case agentdomain.StatusCancelled:
		return "cancelled", asWarning
	case agentdomain.StatusNotRun:
		return "not run (" + string(o.NotRun) + ")", asWarning
	case agentdomain.StatusRejected:
		return "rejected: " + firstLine(o.Reason()), asError
	case agentdomain.StatusFailed:
		return "failed: " + firstLine(o.Reason()), asError
	}
	return fmt.Sprintf("unknown result %d", o.Status), asError
}

func succeeded(o agentdomain.Outcome) bool {
	return o.Status == agentdomain.StatusCompleted && o.HasExitCode && o.ExitCode == 0
}

func printedLines(o agentdomain.Outcome, kept int) int {
	if o.OutputLines > 0 {
		return o.OutputLines
	}
	return kept
}

func lineCount(n int) string {
	if n == 0 {
		return "no output"
	}
	return agentdomain.CountOf(n, "line", "lines")
}

func commandOutput(o agentdomain.Outcome) []string {
	switch o.Status {
	case agentdomain.StatusCompleted, agentdomain.StatusTimedOut, agentdomain.StatusCancelled:
	default:
		return nil
	}
	lines := strings.Split(o.OwnContent(), "\n")
	i := 0
	for i < len(lines) && !agentdomain.IsStreamHeader(lines[i], "stdout") {
		i++
	}
	if i >= len(lines) {
		return nil
	}
	stdoutAt := i
	stderrAt := -1
	for j := len(lines) - 1; j > stdoutAt; j-- {
		if agentdomain.IsStreamHeader(lines[j], "stderr") {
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
