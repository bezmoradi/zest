package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	GroupFixNow   = "fix now"
	GroupDecision = "your decision"
	GroupWontFix  = "won't fix"

	VerdictHolds      = "HOLDS"
	VerdictHoldsIf    = "HOLDS ONLY IF"
	VerdictRefuted    = "REFUTED"
	VerdictUnresolved = "UNRESOLVED"

	FixWorks    = "works"
	FixBroken   = "doesn't work"
	FixUntested = "untested"
)

var (
	findingsHeading = "## Findings table"
	headingLine     = regexp.MustCompile(`^#+[ \t]`)
	separatorRow    = regexp.MustCompile(`^[ \t|:-]*$`)
	noFindingsLine  = regexp.MustCompile(`^[ \t*_]*No findings\.?[ \t*_]*$`)
)

type NamedReport struct {
	Name string
	Text string
}

func CountFindings(report string) int {
	sections, rows, header, none, in := 0, 0, false, false, false
	var code fence
	for line := range strings.SplitSeq(report, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if code.holds(line) {
			if line == findingsHeading {
				sections++
			}
			continue
		}
		if line == findingsHeading {
			sections++
			in = true
			continue
		}
		if !in {
			continue
		}
		switch {
		case headingLine.MatchString(line):
			in = false
		case strings.HasPrefix(strings.TrimLeft(line, " \t"), "|"):
			if !header {
				header = true
				continue
			}
			if !separatorRow.MatchString(line) {
				rows++
			}
		case noFindingsLine.MatchString(line):
			none = true
		}
	}
	switch {
	case sections != 1:
		return -1
	case none && rows == 0 && !header:
		return 0
	case header:
		return rows
	}
	return -1
}

func AdjudicatorVerdict(report string) (string, string) {
	first, _, _ := strings.Cut(report, "\n")
	verdict := ""
	switch strings.TrimRight(first, " \r") {
	case VerdictHolds, VerdictHoldsIf, VerdictRefuted, VerdictUnresolved:
		verdict = strings.TrimRight(first, " \r")
	}
	fix := ""
	for line := range strings.SplitSeq(report, "\n") {
		switch strings.ReplaceAll(strings.TrimRight(line, " \r"), "’", "'") {
		case "Fix: " + FixWorks:
			fix = FixWorks
		case "Fix: " + FixBroken:
			fix = FixBroken
		case "Fix: " + FixUntested:
			fix = FixUntested
		}
		if fix != "" {
			break
		}
	}
	return verdict, fix
}

type MergedFinding struct {
	Title    string
	Severity string
	Location string
	Sources  []string
	Evidence string
	Fix      string
	Tested   string
	Group    string
	Claim    string
}

type OpenRisk struct {
	Title   string
	Check   string
	Sources []string
}

type MergedFindings struct {
	Findings []MergedFinding
	Risks    []OpenRisk
}

func (f MergedFinding) Serious() bool {
	return f.Severity == "Critical" || f.Severity == "High"
}

type Adjudication struct {
	Verdict string
	Fix     string
	Missing string
}

func (a Adjudication) Group(model string) string {
	switch a.Verdict {
	case VerdictHoldsIf, VerdictUnresolved:
		return GroupDecision
	case VerdictRefuted:
		return GroupWontFix
	}
	return model
}

type ReviewReport struct {
	Change        ReviewChange
	Now           time.Time
	Focus         string
	Reviewers     []ReviewRow
	Skipped       []SkippedReviewer
	Merged        MergedFindings
	MergeFailed   string
	Unmerged      []NamedReport
	Nowhere       map[int]string
	Judged        map[int]Adjudication
	HeadMoved     string
	HeadUnchecked string
	Changed       []string
	Path          string
}

type numbered struct {
	n       int
	finding *MergedFinding
	index   int
	risk    *OpenRisk
}

func (r ReviewReport) groups() map[string][]numbered {
	out := map[string][]numbered{}
	order := []string{GroupFixNow, GroupDecision, GroupWontFix}
	byGroup := map[string][]int{}
	for i := range r.Merged.Findings {
		f := r.Merged.Findings[i]
		g := r.Judged[i].Group(f.Group)
		byGroup[g] = append(byGroup[g], i)
	}
	n := 0
	for _, g := range order {
		for _, i := range byGroup[g] {
			n++
			out[g] = append(out[g], numbered{n: n, finding: &r.Merged.Findings[i], index: i})
		}
		if g == GroupDecision {
			for i := range r.Merged.Risks {
				n++
				out[g] = append(out[g], numbered{n: n, risk: &r.Merged.Risks[i]})
			}
		}
	}
	return out
}

func (r ReviewReport) Counts() (fixNow, decision, wontFix int) {
	g := r.groups()
	return len(g[GroupFixNow]), len(g[GroupDecision]), len(g[GroupWontFix])
}

func (r ReviewReport) Text(show func(string) string) string {
	var s strings.Builder
	s.WriteString("# Review report\n")
	change := r.Change
	change.Base = CodeSpan(change.Base)
	for _, line := range change.Opening(r.Now) {
		s.WriteString("\n" + line + "\n")
	}
	if r.Change.Head != "" {
		fmt.Fprintf(&s, "\nHEAD pointed at %s when the review started.\n", r.Change.Head)
	}
	s.WriteString(r.Change.LeftOutLine(show))
	if r.Focus != "" {
		fmt.Fprintf(&s, "\nYou asked the reviewers to start with: %s\n\nThey started there, and still reviewed the whole change.\n", proseLine(r.Focus))
		if NamesOtherChange(r.Focus) {
			s.WriteString("\n" + reviewOpensNoOther + "so what was reviewed is " + change.What() + ".\n")
		}
	}
	s.WriteString("\nReviewers:\n\n")
	for _, row := range r.Reviewers {
		fmt.Fprintf(&s, "- %s: %s\n", proseLine(row.Name), proseLine(row.Result()))
	}
	if len(r.Skipped) > 0 {
		s.WriteString("\nSkipped:\n\n")
		for _, sk := range r.Skipped {
			fmt.Fprintf(&s, "- %s (%s)\n", sk.Name, sk.Why)
		}
	}
	unmerged := 0
	switch {
	case r.MergeFailed != "":
		fmt.Fprintf(&s, "\nThe merge failed (%s), so each reviewer's findings follow as it reported them, unmerged and not adjudicated. Their numbers run on from one reviewer to the next.\n", proseLine(r.MergeFailed))
		for _, u := range r.Unmerged {
			var section string
			section, unmerged = renumbered(findingsSection(u.Text), unmerged)
			fmt.Fprintf(&s, "\n## Findings of the %s reviewer\n\n%s\n", u.Name, section)
		}
	case len(r.Merged.Findings) == 0 && len(r.Merged.Risks) == 0:
		s.WriteString("\n" + r.nothingFound() + "\n")
	default:
		groups := r.groups()
		for _, g := range []string{GroupFixNow, GroupDecision, GroupWontFix} {
			items := groups[g]
			if len(items) == 0 {
				continue
			}
			fmt.Fprintf(&s, "\n## %s\n\n", strings.ToUpper(g[:1])+g[1:])
			for _, it := range items {
				r.writeItem(&s, it, show)
			}
		}
	}
	s.WriteString("\n")
	s.WriteString(r.movedLine(show))
	fixNow, decision, wontFix := r.Counts()
	if example := fixExample(fixNow + decision + wontFix + unmerged); example != "" {
		s.WriteString("\nZest fixes nothing by itself: ask for the fixes you want by number, such as " + example + ".\n")
	}
	if r.Path != "" {
		fmt.Fprintf(&s, "\nSaved to %s\n", CodeSpan(r.Path))
	}
	return s.String()
}

func (r ReviewReport) writeItem(s *strings.Builder, it numbered, show func(string) string) {
	indent := strings.Repeat(" ", len(fmt.Sprintf("%d. ", it.n)))
	if it.risk != nil {
		fmt.Fprintf(s, "%d. Open risk: %s (from %s)\n", it.n, proseLine(it.risk.Title), proseLine(strings.Join(it.risk.Sources, ", ")))
		if it.risk.Check != "" {
			s.WriteString(itemField("Check:", it.risk.Check, indent))
		}
		return
	}
	f := it.finding
	fmt.Fprintf(s, "%d. %s: %s (%s; from %s)\n", it.n, f.Severity, proseLine(f.Title), asCode(show)(f.place())+r.nowhere(it.index), proseLine(strings.Join(f.Sources, ", ")))
	if f.Serious() {
		a, ok := r.Judged[it.index]
		switch {
		case !ok || a.Verdict == "":
			why := "its verdict couldn't be read"
			if ok && a.Missing != "" {
				why = a.Missing
			}
			fmt.Fprintf(s, "%sAdjudicator: not checked (%s).\n", indent, proseLine(why))
		default:
			fix := a.Fix
			if fix == "" {
				fix = "not said"
			}
			fmt.Fprintf(s, "%sAdjudicator: %s; fix: %s.\n", indent, a.Verdict, fix)
		}
	}
	if f.Evidence != "" {
		s.WriteString(itemField("Evidence:", f.Evidence, indent))
	}
	if f.Fix != "" {
		s.WriteString(itemField("Fix ("+f.Tested+"):", f.Fix, indent))
	}
}

func (r ReviewReport) movedLine(show func(string) string) string {
	names := make([]string, 0, len(r.Changed))
	for _, path := range r.Changed {
		names = append(names, asCode(show)(path))
	}
	changed := strings.Join(names, ", ")
	unchecked := proseLine(r.HeadUnchecked)
	switch {
	case r.HeadUnchecked != "" && len(r.Changed) > 0:
		return fmt.Sprintf("Zest couldn't check whether HEAD moved during the review (%s), and these files changed: %s.\n", unchecked, changed)
	case r.HeadUnchecked != "":
		return fmt.Sprintf("Zest couldn't check whether HEAD moved during the review (%s); the change's files stayed as they were.\n", unchecked)
	case r.HeadMoved != "" && len(r.Changed) > 0:
		return fmt.Sprintf("During the review, %s, and these files changed: %s.\n", r.HeadMoved, changed)
	case r.HeadMoved != "":
		return fmt.Sprintf("During the review, %s.\n", r.HeadMoved)
	case len(r.Changed) > 0:
		return fmt.Sprintf("These files changed during the review, so a finding may describe an older version: %s.\n", changed)
	}
	return "HEAD and the change's files stayed as they were during the review.\n"
}

func (r ReviewReport) Summary(elapsed time.Duration, costMicroUSD int64) string {
	fixNow, decision, wontFix := r.Counts()
	total := fixNow + decision + wontFix
	what := "no findings"
	if r.MergeFailed != "" {
		what = "findings not merged"
	} else if total > 0 {
		what = fmt.Sprintf("%s (%d fix now, %d your decision, %d won't fix)", CountOf(total, "finding", "findings"), fixNow, decision, wontFix)
	}
	return fmt.Sprintf("review finished: %s, %s in %s, %s", r.whoFinished(), what, FormatElapsed(elapsed), FormatMicroUSD(costMicroUSD))
}

func (r ReviewReport) unfinished() []string {
	var names []string
	for _, row := range r.Reviewers {
		if row.State != RowDone {
			names = append(names, row.Name)
		}
	}
	return names
}

func (r ReviewReport) AnyFailed() bool {
	return slices.ContainsFunc(r.Reviewers, func(row ReviewRow) bool { return row.State == RowFailed })
}

func (r ReviewReport) whoFinished() string {
	total := CountOf(len(r.Reviewers), "reviewer", "reviewers")
	var failed, stopped []string
	for _, row := range r.Reviewers {
		switch row.State {
		case RowFailed:
			failed = append(failed, row.Name)
		case RowStopped:
			stopped = append(stopped, row.Name)
		}
	}
	if len(failed) == 0 {
		return total
	}
	who := fmt.Sprintf("%d of %s, %s failed", len(r.Reviewers)-len(failed)-len(stopped), total, listed(failed))
	if len(stopped) > 0 {
		who += ", " + listed(stopped) + " stopped"
	}
	return who
}

func (r ReviewReport) nothingFound() string {
	names := r.unfinished()
	if len(names) == 0 {
		return "No reviewer reported a finding."
	}
	return "No reviewer that finished reported a finding, and " + listed(names) + " didn't finish."
}

func (r ReviewReport) nowhere(i int) string {
	if why := r.Nowhere[i]; why != "" {
		return ", " + why
	}
	return ""
}

func fixExample(findings int) string {
	switch findings {
	case 0:
		return ""
	case 1:
		return `"fix 1"`
	case 2:
		return `"fix 1 and 2"`
	}
	return `"fix 1 and 3"`
}

func listed(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

var lineLocation = regexp.MustCompile("^([^`:]+):([0-9]+)(?:[-:][0-9]+)?$")

func (f MergedFinding) place() string {
	place := strings.TrimSpace(f.Location)
	inner, ok := strings.CutPrefix(place, "`")
	if ok {
		inner, ok = strings.CutSuffix(inner, "`")
	}
	if !ok || strings.Contains(inner, "`") {
		return place
	}
	return inner
}

func (f MergedFinding) PathAndLine() (path string, line int, ok bool) {
	m := lineLocation.FindStringSubmatch(f.place())
	if m == nil {
		return "", 0, false
	}
	line, err := strconv.Atoi(m[2])
	return m[1], line, err == nil
}

const NoSuchFile = "which doesn't exist: no such file"

func PastTheEnd(lines int) string {
	return "which is past the file's current end: the file has " + CountOf(lines, "line", "lines")
}

func renumbered(section string, last int) (string, int) {
	lines := strings.Split(section, "\n")
	header, numbers := false, false
	var code fence
	for i, line := range lines {
		fenced := code.holds(line)
		row := strings.TrimLeft(line, " \t")
		if fenced || !strings.HasPrefix(row, "|") {
			continue
		}
		first, rest, _ := strings.Cut(row[1:], "|")
		if !header {
			header, numbers = true, strings.TrimSpace(first) == "#"
			if !numbers {
				lines[i] = "| # " + row
			}
			continue
		}
		cell := " --- "
		if !separatorRow.MatchString(line) {
			last++
			cell = fmt.Sprintf(" %d ", last)
		} else if numbers {
			continue
		}
		if numbers {
			lines[i] = "|" + cell + "|" + rest
		} else {
			lines[i] = "|" + cell + row
		}
	}
	return strings.Join(lines, "\n"), last
}

func ReviewRowsList(rows []ReviewRow) string {
	var s strings.Builder
	s.WriteString("\nWhen it stopped:\n\n")
	for _, row := range rows {
		fmt.Fprintf(&s, "- %s: %s\n", proseLine(row.Name), proseLine(row.Result()))
	}
	return s.String()
}

func ReviewAppendix(texts []NamedReport) string {
	var s strings.Builder
	s.WriteString("\n# Appendix: the full reports\n")
	for _, t := range texts {
		fmt.Fprintf(&s, "\n## %s\n\n%s\n", t.Name, withFenceClosed(strings.TrimRight(t.Text, "\n")))
	}
	return s.String()
}

func ReviewAttachment(report, copyPath string) string {
	body := strings.TrimRight(report, "\n") + "\n"
	if copyPath != "" {
		body += "\nIts full text, with each reviewer's own report after the merged one, is also in " + copyPath + ", which read opens without asking.\n"
	}
	return conversation.OpenTag(conversation.TagReviewReport) + "\nThe user ran /review before this prompt; this is its report, which the user saw too. Act on it only as the user asks: Zest fixes nothing by itself.\n\n" + conversation.MarkTags(body) + conversation.CloseTag(conversation.TagReviewReport)
}

func findingsSection(report string) string {
	var lines []string
	in, found := false, false
	var code fence
	for line := range strings.SplitSeq(report, "\n") {
		line = strings.TrimSuffix(line, "\r")
		fenced := code.holds(line)
		switch {
		case !in && !fenced && line == findingsHeading:
			in, found = true, true
		case in && !fenced && headingLine.MatchString(line):
			return strings.TrimSpace(strings.Join(lines, "\n"))
		case in:
			lines = append(lines, line)
		}
	}
	if !found {
		return "Its findings table couldn't be read; its full report is in the saved file."
	}
	return withFenceClosed(strings.TrimSpace(strings.Join(lines, "\n")))
}

var lineBreaks = regexp.MustCompile(`[ \t]*[\n\r\v\f\x{85}\x{2028}\x{2029}][ \t\n\r\v\f\x{85}\x{2028}\x{2029}]*`)

func OneLine(s string) string {
	return lineBreaks.ReplaceAllString(strings.TrimSpace(s), " ")
}

func ReviewHeadMoved(before, after string) string {
	if before == after {
		return ""
	}
	if after == "" {
		return "HEAD went from " + before + " to no commit"
	}
	if before == "" {
		return "the first commit, " + after + ", was made"
	}
	return "HEAD moved from " + before + " to " + after
}

func SortedSources(sources []string) []string {
	out := slices.Clone(sources)
	slices.Sort(out)
	return slices.Compact(out)
}
