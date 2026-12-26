package domain

import (
	"fmt"
	"regexp"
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

type NamedReport struct {
	Name string
	Text string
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

type ReviewFinding struct {
	Title    string
	Severity string
	Location string
	Evidence string
	Fix      string
	Tested   string
	Group    string
	Claim    string
}

type OpenRisk struct {
	Title string
	Check string
}

type ReviewFindings struct {
	Findings []ReviewFinding
	Risks    []OpenRisk
}

func (f ReviewFinding) Serious() bool {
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
	Found         ReviewFindings
	NoList        string
	OwnText       string
	Unapproved    []string
	Nowhere       map[int]string
	Judged        map[int]Adjudication
	HeadMoved     string
	HeadUnchecked string
	Changed       []string
	Path          string
}

type numbered struct {
	n       int
	finding *ReviewFinding
	index   int
	risk    *OpenRisk
}

func (r ReviewReport) groups() map[string][]numbered {
	out := map[string][]numbered{}
	order := []string{GroupFixNow, GroupDecision, GroupWontFix}
	byGroup := map[string][]int{}
	for i := range r.Found.Findings {
		f := r.Found.Findings[i]
		g := r.Judged[i].Group(f.Group)
		byGroup[g] = append(byGroup[g], i)
	}
	n := 0
	for _, g := range order {
		for _, i := range byGroup[g] {
			n++
			out[g] = append(out[g], numbered{n: n, finding: &r.Found.Findings[i], index: i})
		}
		if g == GroupDecision {
			for i := range r.Found.Risks {
				n++
				out[g] = append(out[g], numbered{n: n, risk: &r.Found.Risks[i]})
			}
		}
	}
	return out
}

func (r ReviewReport) Counts() (fixNow, decision, wontFix int) {
	g := r.groups()
	return len(g[GroupFixNow]), len(g[GroupDecision]), len(g[GroupWontFix])
}

func (r ReviewReport) Serious() (confirmed, unchecked int) {
	for i, f := range r.Found.Findings {
		if !f.Serious() {
			continue
		}
		switch r.Judged[i].Verdict {
		case "":
			unchecked++
		case VerdictRefuted:
		default:
			confirmed++
		}
	}
	return confirmed, unchecked
}

func (r ReviewReport) Gap() string {
	_, unchecked := r.Serious()
	switch {
	case r.NoList != "":
		return "the review isn't complete: the reviewer handed in no list of findings that Zest can use (" + r.NoList + ")"
	case unchecked > 0:
		return "the review isn't complete: " + CountOf(unchecked, "serious finding wasn't checked", "serious findings weren't checked")
	}
	return ""
}

func (r ReviewReport) unapprovedLine(show func(string) string) string {
	if len(r.Unapproved) == 0 {
		return ""
	}
	named := make([]string, 0, len(r.Unapproved))
	for _, call := range r.Unapproved {
		named = append(named, asCode(show)(OneLine(call)))
	}
	calls := "call of the reviewer or an adjudicator, so it didn't run, and the review may have missed what it would have shown: "
	if len(named) > 1 {
		calls = "calls of the reviewer or an adjudicator, so they didn't run, and the review may have missed what they would have shown: "
	}
	return fmt.Sprintf("\nNobody could approve %d %s%s.\n", len(named), calls, FirstNamed(named, maxLeftOutNamed))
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
		fmt.Fprintf(&s, "\nYou asked the reviewer to start with: %s\n\nIt started there, and still reviewed the whole change.\n", proseLine(r.Focus))
		if NamesOtherChange(r.Focus) {
			s.WriteString("\n" + reviewOpensNoOther + "so what was reviewed is " + change.What() + ".\n")
		}
	}
	s.WriteString(r.Body(show))
	s.WriteString("\n" + r.movedLine(show))
	fixNow, decision, wontFix := r.Counts()
	if example := fixExample(fixNow + decision + wontFix); example != "" {
		s.WriteString("\nZest fixes nothing by itself: ask for the fixes you want by number, such as " + example + ".\n")
	}
	if r.Path != "" {
		fmt.Fprintf(&s, "\nSaved to %s\n", CodeSpan(r.Path))
	}
	return s.String()
}

func (r ReviewReport) Body(show func(string) string) string {
	return r.findings(show) + r.unapprovedLine(show)
}

func (r ReviewReport) findings(show func(string) string) string {
	var s strings.Builder
	if r.NoList != "" {
		fmt.Fprintf(&s, "\nThe reviewer handed in no list of findings that Zest can use (%s), so its own report follows as it wrote it. Nothing in it is numbered, sorted or checked by an adjudicator.\n\n%s\n\n---\n", proseLine(r.NoList), withFenceClosed(strings.TrimRight(r.OwnText, "\n")))
		return s.String()
	}
	groups := r.groups()
	if len(groups) == 0 {
		s.WriteString("\nThe reviewer reported no finding.\n")
	}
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
	return s.String()
}

func (r ReviewReport) writeItem(s *strings.Builder, it numbered, show func(string) string) {
	indent := strings.Repeat(" ", len(fmt.Sprintf("%d. ", it.n)))
	if it.risk != nil {
		fmt.Fprintf(s, "%d. Open risk: %s\n", it.n, proseLine(it.risk.Title))
		if it.risk.Check != "" {
			s.WriteString(itemField("Check:", it.risk.Check, indent))
		}
		return
	}
	f := it.finding
	fmt.Fprintf(s, "%d. %s: %s%s\n", it.n, f.Severity, proseLine(f.Title), r.where(it.index, show))
	if f.Serious() {
		a, ok := r.Judged[it.index]
		switch {
		case !ok || a.Verdict == "":
			why := "its verdict couldn't be read"
			switch {
			case !ok:
				why = NotAdjudicated
			case a.Missing != "":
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
	switch {
	case r.NoList != "":
		what = "no list of findings, only the reviewer's own report,"
	case total > 0:
		what = fmt.Sprintf("%s (%d fix now, %d your decision, %d won't fix)", CountOf(total, "finding", "findings"), fixNow, decision, wontFix)
	}
	return fmt.Sprintf("review finished: %s in %s%s", what, FormatElapsed(elapsed), CostAfter(", ", costMicroUSD))
}

func (r ReviewReport) where(i int, show func(string) string) string {
	place := asCode(show)(r.Found.Findings[i].place())
	if place == "" {
		return ""
	}
	if why := r.Nowhere[i]; why != "" {
		place += ", " + why
	}
	return " (" + place + ")"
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

var lineLocation = regexp.MustCompile("^([^`:]+):([0-9]+)(?:[-:][0-9]+)?$")

func (f ReviewFinding) place() string {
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

func (f ReviewFinding) PathAndLine() (path string, line int, ok bool) {
	m := lineLocation.FindStringSubmatch(f.place())
	if m == nil {
		return "", 0, false
	}
	line, err := strconv.Atoi(m[2])
	return m[1], line, err == nil
}

const NotAdjudicated = "the review stopped first"

const NoSuchFile = "which doesn't exist: no such file"

func PastTheEnd(lines int) string {
	return "which is past the file's current end: the file has " + CountOf(lines, "line", "lines")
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
	if len(texts) == 0 {
		return ""
	}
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
		body += "\nIts full text, with the reviewer's own report and each adjudicator's, is also in " + copyPath + ", which read opens without asking.\n"
	}
	return conversation.OpenTag(conversation.TagReviewReport) + "\nThe user ran /review before this prompt; this is its report, which the user saw too. Act on it only as the user asks: Zest fixes nothing by itself.\n\n" + conversation.MarkTags(body) + conversation.CloseTag(conversation.TagReviewReport)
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
