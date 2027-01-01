package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const FindingsTool = "report_findings"

var (
	severities = []string{"Critical", "High", "Medium", "Low"}
	groups     = []string{GroupFixNow, GroupDecision, GroupWontFix}

	relationLines = map[string]string{
		"introduced":   "The change introduced it.",
		"made worse":   "The change made it worse.",
		"there before": "It was there before the change.",
	}
)

func (m ReviewFindings) Checked() (ReviewFindings, error) {
	for i, f := range m.Findings {
		switch {
		case !slices.Contains(severities, f.Severity):
			return ReviewFindings{}, fmt.Errorf("finding %d: severity %q isn't Critical, High, Medium or Low", i+1, f.Severity)
		case !slices.Contains(groups, f.Group):
			return ReviewFindings{}, fmt.Errorf("finding %d: group %q isn't fix now, your decision or won't fix", i+1, f.Group)
		case relationLines[f.Relation] == "":
			return ReviewFindings{}, fmt.Errorf("finding %d: relation %q isn't introduced, made worse or there before", i+1, f.Relation)
		case f.Tested != "tested" && f.Tested != "untested":
			return ReviewFindings{}, fmt.Errorf("finding %d: tested %q isn't tested or untested", i+1, f.Tested)
		case strings.TrimSpace(f.Title) == "" || strings.TrimSpace(f.Claim) == "":
			return ReviewFindings{}, fmt.Errorf("finding %d: its title or claim is empty", i+1)
		}
	}
	out := ReviewFindings{Findings: slices.Clone(m.Findings), Risks: m.Risks}
	for i, f := range out.Findings {
		if title := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(f.Title), "["+f.Severity+"]")); title != "" {
			out.Findings[i].Title = title
		}
	}
	slices.SortStableFunc(out.Findings, func(a, b ReviewFinding) int {
		return slices.Index(severities, a.Severity) - slices.Index(severities, b.Severity)
	})
	return out, nil
}

func FindingsMissingPrompt() string {
	return conversation.OpenTag(conversation.TagNotice) + "\nYou ended without calling " + FindingsTool + ", so Zest asks once more. Zest has your report as you wrote it: don't review again and don't write it again. Call " + FindingsTool + " now with every finding and open risk in that report, or with empty lists if it has none. Zest runs no other tool now.\n" + conversation.CloseTag(conversation.TagNotice)
}

func AdjudicatorBrief(change ReviewChange, f ReviewFinding, now time.Time) string {
	var s strings.Builder
	about, blocks := "a change", "so it blocks the change if it holds"
	if change.File != "" {
		about, blocks = "a whole file, which is no change", "so it must be put right if it holds"
	}
	s.WriteString("Check one claim about " + about + ". The reviewer of Zest's /review reported it and graded it ")
	s.WriteString(f.Severity + ", " + blocks + ".\n\n")
	fmt.Fprintf(&s, "%s is %s.\n", change.topIs(), change.Top)
	for _, line := range change.Opening(now) {
		s.WriteString(line + "\n")
	}
	if change.Head != "" {
		fmt.Fprintf(&s, "HEAD pointed at %s when the review started; the change is %s.\n", change.Head, change.Holds())
	}
	s.WriteString("\nThe claim:\n<claim>\n" + strings.TrimSpace(f.Claim) + "\n</claim>\n")
	fmt.Fprintf(&s, "\nWhere: %s\n", OneLine(f.Location))
	if strings.TrimSpace(f.Fix) != "" {
		s.WriteString("\nThe proposed correction:\n<correction>\n" + strings.TrimSpace(f.Fix) + "\n</correction>\n")
		s.WriteString("Does this correction remove the failure and keep what must still work?\n")
	} else {
		s.WriteString("\nNo correction was proposed, so answer Fix: untested.\n")
	}
	return s.String()
}
