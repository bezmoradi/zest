package services

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const findingsAttempts = 2

type findingsIntake struct {
	tool        ports.FindingsTool
	attempts    int
	received    bool
	findings    domain.ReviewFindings
	problem     string
	refused     string
	reminded    bool
	reminderEnd domain.RunEnd
	strayed     bool
}

func (f *findingsIntake) closed() bool {
	return f.received || f.attempts == findingsAttempts
}

func (f *findingsIntake) over() bool {
	return f != nil && (f.closed() || f.strayed && f.attempts == 0)
}

func (f *findingsIntake) missing() bool {
	return f != nil && !f.received && f.attempts == 0
}

func (f *findingsIntake) report(before, text string) string {
	switch {
	case f == nil:
		return text
	case f.reminded && strings.TrimSpace(before) != "":
		return before
	case f.attempts > 0:
		return before + "\n\n" + text
	}
	return text
}

func (f *findingsIntake) take(call conversation.ToolCall) (conversation.ToolResult, bool) {
	if f == nil {
		return conversation.ToolResult{}, false
	}
	if f.closed() {
		return conversation.ToolResult{CallID: call.ID, Content: "Not run: the review is over, and Zest takes no more calls.", IsError: true}, true
	}
	if call.Name != domain.FindingsTool {
		if !f.reminded {
			return conversation.ToolResult{}, false
		}
		f.strayed = true
		return conversation.ToolResult{CallID: call.ID, Content: "Not run: the review is done, and Zest takes only " + domain.FindingsTool + " now.", IsError: true}, true
	}
	f.attempts++
	findings, err := f.tool.Decode(call.Input)
	if err == nil {
		findings, err = findings.Checked()
	}
	if err != nil {
		f.problem, f.refused = err.Error(), string(call.Input)
		return conversation.ToolResult{CallID: call.ID, Content: "Zest took nothing from this call: " + f.problem + ". Call " + domain.FindingsTool + " again with every finding, in exactly the fields its schema lists.", IsError: true}, true
	}
	f.received, f.findings = true, findings
	return conversation.ToolResult{CallID: call.ID, Content: "Zest has the findings."}, true
}

func (f *findingsIntake) noList(limited string) string {
	switch {
	case f.received:
		return ""
	case limited != "":
		return limited
	case f.problem != "":
		return "its " + domain.FindingsTool + " call wasn't valid: " + f.problem
	}
	why := "it ended without calling " + domain.FindingsTool
	switch f.reminderEnd.Reason {
	case domain.EndFinished:
		return why + ", also after Zest reminded it"
	case domain.EndCancelled:
		return why
	}
	return why + ", and Zest's reminder failed: " + f.reminderEnd.Message
}

func (f *findingsIntake) ownText(text string) string {
	if f.received || f.refused == "" {
		return text
	}
	return strings.TrimSpace(text + "\n\nThe " + domain.FindingsTool + " call Zest couldn't use:\n\n```json\n" + f.refused + "\n```")
}
