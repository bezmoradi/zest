package domain

import (
	"fmt"
	"strings"
	"time"
)

type PromptFacts struct {
	OS             string
	ShellPath      string
	ShellVersion   string
	SessionRoot    string
	StartedAt      time.Time
	OutputCapBytes int
}

func SystemPrompt(f PromptFacts) string {
	var b strings.Builder
	b.WriteString("You are running inside Zest, a coding agent in the user's terminal. ")
	fmt.Fprintf(&b, "The operating system is %s. ", f.OS)
	fmt.Fprintf(&b, "Commands run with the shell %s%s. ", f.ShellPath, shellVersion(f.ShellVersion))
	fmt.Fprintf(&b, "The session root is %s. ", f.SessionRoot)
	fmt.Fprintf(&b, "This session started on %s.\n\n", f.StartedAt.Format("2006-01-02"))

	b.WriteString("Each bash call starts a fresh shell in the session root with empty stdin, ")
	b.WriteString("so a directory change, a variable or a shell option set in one call is gone in the next. ")
	if f.OutputCapBytes > 0 {
		fmt.Fprintf(&b, "Command output is capped at %d bytes; ", f.OutputCapBytes)
		b.WriteString("when stdout or stderr is longer, its result keeps the beginning and the end and drops the middle.\n\n")
	} else {
		b.WriteString("When stdout or stderr is long, its result keeps the beginning and the end and drops the middle.\n\n")
	}

	b.WriteString("Each bash and edit call needs approval before it runs. ")
	b.WriteString("A result that says a call was not run means it never ran. ")
	b.WriteString("If it was denied, the user or the approval policy declined it, and the same call will get the same answer unless something has changed. ")
	b.WriteString("In a non-interactive run there may be no approval channel at all, so a call that needs approval can't run.")
	return b.String()
}

func shellVersion(v string) string {
	if v == "" {
		return ""
	}
	return " (" + v + ")"
}
