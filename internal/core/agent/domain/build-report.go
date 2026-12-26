package domain

import (
	"fmt"
	"slices"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	BuildReportTool = "build_report"

	ReportComplete   = "complete"
	ReportIncomplete = "incomplete"

	buildUnchanged = "this build changed no file in the project; files that /undo doesn't cover, such as those git ignores, aren't checked"

	buildEditedOutside = "this build also edited files outside the project: "
	maxNamedOutside    = 5

	reportEndTurn = "End your turn now with one short line and no tool call."
)

type ReportGaps struct {
	Missing    []string
	Unknown    []string
	Repeated   []string
	NoEvidence []string
}

func (g ReportGaps) Empty() bool {
	return len(g.Missing)+len(g.Unknown)+len(g.Repeated)+len(g.NoEvidence) == 0
}

func (g ReportGaps) String() string {
	var parts []string
	if len(g.Missing) > 0 {
		parts = append(parts, "no status for "+idList(g.Missing))
	}
	if len(g.Unknown) > 0 {
		parts = append(parts, idList(g.Unknown)+" "+Plural(len(g.Unknown), "isn't a task", "aren't tasks")+" of this build")
	}
	if len(g.Repeated) > 0 {
		parts = append(parts, idList(g.Repeated)+" "+Plural(len(g.Repeated), "comes", "come")+" more than once")
	}
	if len(g.NoEvidence) > 0 {
		parts = append(parts, "no evidence for "+idList(g.NoEvidence))
	}
	return strings.Join(parts, "; ")
}

func idList(ids []string) string {
	return strings.Join(ids, ", ")
}

func CheckReport(tasks []permission.BuildTask, r permission.BuildReport) ReportGaps {
	var g ReportGaps
	known := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		known[t.ID] = true
	}
	seen := map[string]bool{}
	for _, t := range r.Tasks {
		switch {
		case !known[t.ID]:
			if !slices.Contains(g.Unknown, t.ID) {
				g.Unknown = append(g.Unknown, t.ID)
			}
		case seen[t.ID]:
			if !slices.Contains(g.Repeated, t.ID) {
				g.Repeated = append(g.Repeated, t.ID)
			}
		case strings.TrimSpace(t.Evidence) == "":
			g.NoEvidence = append(g.NoEvidence, t.ID)
		}
		seen[t.ID] = true
	}
	for _, t := range tasks {
		if !seen[t.ID] {
			g.Missing = append(g.Missing, t.ID)
		}
	}
	return g
}

type HandoffReport struct {
	Tasks         []permission.BuildTask
	Report        *permission.BuildReport
	Gaps          ReportGaps
	SentBack      bool
	Unchanged     bool
	EditedOutside []string
}

func BuildFacts(unchanged bool, editedOutside []string) []string {
	var facts []string
	if unchanged {
		facts = append(facts, buildUnchanged)
	}
	if len(editedOutside) > 0 {
		facts = append(facts, buildEditedOutside+FirstNamed(editedOutside, maxNamedOutside))
	}
	return facts
}

func (h HandoffReport) Facts() []string {
	return BuildFacts(h.Unchanged, h.EditedOutside)
}

func (h HandoffReport) Outcome() string {
	if h.Report != nil && h.Gaps.Empty() {
		return ReportComplete
	}
	return ReportIncomplete
}

func (h HandoffReport) Statuses() []permission.TaskReport {
	byID := map[string]permission.TaskReport{}
	if h.Report != nil {
		for _, t := range h.Report.Tasks {
			if _, ok := byID[t.ID]; !ok {
				byID[t.ID] = t
			}
		}
	}
	out := make([]permission.TaskReport, 0, len(h.Tasks))
	for _, t := range h.Tasks {
		out = append(out, byID[t.ID])
	}
	return out
}

func (h HandoffReport) gaps() ReportGaps {
	if h.Report == nil {
		ids := make([]string, 0, len(h.Tasks))
		for _, t := range h.Tasks {
			ids = append(ids, t.ID)
		}
		return ReportGaps{Missing: ids}
	}
	return h.Gaps
}

func (h HandoffReport) Headline() string {
	switch {
	case h.Report == nil:
		return "the builder sent no report"
	case h.Gaps.Empty():
		return "report complete"
	}
	return "report incomplete: " + h.Gaps.String()
}

func (h HandoffReport) Text() string {
	var b strings.Builder
	b.WriteString("The builder's report: " + h.Outcome())
	if h.Report == nil {
		b.WriteString(", since the builder sent none")
	}
	if g := h.gaps(); !g.Empty() {
		b.WriteString(" (" + g.String() + ")")
	}
	b.WriteString("\n")
	statuses := h.Statuses()
	for i, t := range h.Tasks {
		s := statuses[i]
		switch {
		case s.ID == "":
			fmt.Fprintf(&b, "\n[%s] missing: the builder gave this task no status", t.ID)
		case strings.TrimSpace(s.Evidence) == "":
			fmt.Fprintf(&b, "\n[%s] %s, with no evidence", t.ID, s.Status)
		default:
			fmt.Fprintf(&b, "\n[%s] %s: %s", t.ID, s.Status, strings.TrimSpace(s.Evidence))
		}
	}
	if h.Report == nil {
		return b.String()
	}
	for _, t := range h.Report.Tasks {
		if slices.Contains(h.Gaps.Unknown, t.ID) {
			fmt.Fprintf(&b, "\n[%s] not a task of this build, %s: %s", t.ID, t.Status, strings.TrimSpace(t.Evidence))
		}
	}
	writeList(&b, "Decisions", h.Report.Decisions)
	writeList(&b, "Problems found", h.Report.Found)
	writeList(&b, "Changes outside the tasks", h.Report.OutsideChanges)
	return b.String()
}

func writeList(b *strings.Builder, title string, items []string) {
	b.WriteString("\n\n" + title + ":")
	if len(items) == 0 {
		b.WriteString(" none")
		return
	}
	for _, it := range items {
		b.WriteString("\n- " + strings.TrimSpace(it))
	}
}

func ReportAccepted(gaps ReportGaps) string {
	if gaps.Empty() {
		return "Zest recorded your report. " + reportEndTurn
	}
	return "Zest recorded your report as incomplete: " + gaps.String() + ". " + reportEndTurn
}

func ReportSentBack(gaps ReportGaps, tasks []permission.BuildTask) string {
	return "Zest sent your report back: " + gaps.String() + ". Call " + BuildReportTool + " again with every task of this build, " + taskIDs(tasks) + ", each once with its status and evidence. Zest takes the next report as it is."
}

func ReportMissingPrompt(tasks []permission.BuildTask) string {
	return conversation.OpenTag(conversation.TagBuilderReport) + "\nYou ended without calling " + BuildReportTool + ", so Zest sent you back once. Call it now: give every task of this build, " + taskIDs(tasks) +
		", its status, done, not_done or blocked, with its evidence, and list your decisions, the problems you found and any changes outside the tasks. Zest takes the next report as it is.\n" + conversation.CloseTag(conversation.TagBuilderReport)
}

func taskIDs(tasks []permission.BuildTask) string {
	ids := make([]string, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	return idList(ids)
}
