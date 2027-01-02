package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	MaxReviewFocus       = 10_000
	ReviewInlineMax      = 256 << 10
	MaxReviewPromptBytes = 32 << 10

	ReviewStarts       = "`/review` starts its adversarial reviewer on "
	ReviewOpensNoOther = "`/review` opens no pull request, link or commit range, "
)

type ReviewFile struct {
	Path   string
	Status string
}

type ReviewChange struct {
	Top         string
	File        string
	Base        string
	BaseCommit  string
	Remote      bool
	Fetched     time.Time
	FetchKnown  bool
	Head        string
	NoCommits   bool
	NoShared    bool
	Uncommitted bool
	Merging     bool
	Files       []ReviewFile
	Secret      []string
	Own         []string
	Locks       []string
	Content     string
	Hashes      map[string]string
}

type ReviewRefusal struct {
	*conversation.OwnError
}

func RefuseReview(format string, args ...any) *ReviewRefusal {
	return &ReviewRefusal{conversation.OwnErrorf(format, args...)}
}

type ReviewRequest struct {
	Typed   string
	Piped   string
	Prompts []string
}

type ReviewShortfall struct {
	Reason EndReason
	Limit  LimitKind
	Why    string
}

type ReviewResult struct {
	Shortfall ReviewShortfall
	Serious   int
}

func SeriousFindings(n int) string {
	return CountOf(n, "serious finding wasn't refuted", "serious findings weren't refuted")
}

func ReviewFocus(text string) (string, error) {
	focus := strings.TrimSpace(strings.Map(keptFocusRune, strings.ToValidUTF8(text, "�")))
	if n := utf8.RuneCountInString(focus); n > MaxReviewFocus {
		return "", conversation.OwnErrorf("the `/review` focus has %d characters; it takes at most %d", n, MaxReviewFocus)
	}
	return focus, nil
}

var otherChange = regexp.MustCompile(`^(#?[0-9]+|(PR|pr|MR|mr|pull|issue) ?[#!]?[0-9]+|https?://\S+|([^\s.]|[^\s.]\S*[^\s/])\.\.\.?[^\s./]\S*)$`)

func NamesOtherChange(focus string) bool {
	return otherChange.MatchString(focus)
}

func ReviewFocusNotice(change ReviewChange, focus string) string {
	return ReviewOpensNoOther + "so it reviews " + change.What() + " and passes " + focus + " on as what to look at first"
}

func ReviewStart(change ReviewChange, readOnly bool) string {
	start := ReviewStarts + change.What()
	if readOnly {
		return start
	}
	return start + "; its commands run without asking"
}

func RecentPrompts(prompts []string, maxBytes int, cutNote string) (kept []string, left int) {
	total, start := 0, len(prompts)
	for start > 0 && total+len(prompts[start-1]) <= maxBytes {
		start--
		total += len(prompts[start])
	}
	if start == len(prompts) && start > 0 {
		newest := prompts[start-1]
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(newest[cut]) {
			cut--
		}
		return []string{newest[:BeforeHiddenKey(newest, cut)] + "\n" + cutNote}, start - 1
	}
	return prompts[start:], start
}

func WithImageCount(text string, images int) string {
	switch {
	case images == 1:
		text += "\n[1 image was attached to this prompt]"
	case images > 1:
		text += fmt.Sprintf("\n[%d images were attached to this prompt]", images)
	}
	return strings.TrimSpace(text)
}

func (c ReviewChange) MainLine(now time.Time) string {
	switch {
	case c.Base == "":
		return ""
	case !c.Remote:
		return fmt.Sprintf("Main is the local branch %s at %s (no remote).", c.Base, c.BaseCommit)
	case c.FetchKnown:
		return fmt.Sprintf("Main is %s at %s, as fetched %s ago (Zest doesn't fetch; run git fetch for a newer one).", c.Base, c.BaseCommit, FormatElapsed(now.Sub(c.Fetched)))
	}
	return fmt.Sprintf("Main is %s at %s; when it was last fetched is unknown (Zest doesn't fetch; run git fetch for a newer one).", c.Base, c.BaseCommit)
}

func (c ReviewChange) Opening(now time.Time) []string {
	var lines []string
	switch {
	case c.Uncommitted:
		lines = append(lines, "Only the uncommitted work is reviewed: the edits and the new files not yet committed, against HEAD. The branch's commits aren't; `/review` alone reviews both together.")
	case c.File != "":
		lines = append(lines, "The whole file "+c.File+" is reviewed as it is now, committed or not. No other change is.")
	case c.NoCommits:
		lines = append(lines, "This repository has no commits yet, so every file is reviewed as new.")
	case c.NoShared:
		lines = append(lines, fmt.Sprintf("This branch shares no commit with %s, so every file is reviewed as new.", c.Base))
	default:
		lines = append(lines, "Everything main doesn't have is reviewed as one change: the branch's commits and the uncommitted work.")
	}
	if c.Merging {
		lines = append(lines, "A merge isn't finished here, so the change can also hold the other branch's work and conflict markers.")
	}
	if main := c.MainLine(now); main != "" {
		lines = append(lines, main)
	}
	return lines
}

func (c ReviewChange) Holds() string {
	switch {
	case c.Uncommitted:
		return "the uncommitted edits and the new files not yet added to git, against HEAD"
	case c.NoCommits:
		return "every file in the repository, as new"
	case c.NoShared:
		return "every file here, as new"
	}
	return "the commits since the branch split off main and the uncommitted work, new files not yet added to git included, as one change"
}

const maxLeftOutNamed = 10

func (c ReviewChange) LeftOut(show func(string) string) string {
	var groups []string
	for _, g := range []struct {
		paths     []string
		one, many string
	}{
		{c.Secret, "file whose name looks secret", "files whose names look secret"},
		{c.Own, "file of Zest's own", "files of Zest's own"},
		{c.Locks, "lock file a package manager writes", "lock files package managers write"},
	} {
		if len(g.paths) == 0 {
			continue
		}
		named := make([]string, 0, len(g.paths))
		for _, path := range g.paths {
			named = append(named, show(path))
		}
		groups = append(groups, CountOf(len(g.paths), g.one, g.many)+" ("+FirstNamed(named, maxLeftOutNamed)+")")
	}
	return strings.Join(groups, ", ")
}

func (c ReviewChange) LeftOutLine(show func(string) string) string {
	left := c.LeftOut(asCode(show))
	if left == "" {
		return ""
	}
	return "\nLeft out of the diff the reviewer got: " + left + ".\n"
}

func (c ReviewChange) What() string {
	switch {
	case c.Uncommitted:
		return "the uncommitted work"
	case c.File != "":
		return "the file " + c.File
	case c.NoCommits:
		return "every file in a repository with no commits"
	case c.Base == "":
		return "the change"
	}
	return "the change against " + c.Base
}

type ReviewBrief struct {
	Change  ReviewChange
	Prompts []string
	Focus   string
	SavedIn string
	Now     time.Time
}

func (b ReviewBrief) Text() string {
	c := b.Change
	var s strings.Builder
	if c.File == "" {
		s.WriteString("Review this change.")
	} else {
		s.WriteString("Review one whole file: a document, a plan or code, as it stands. It is no change, and there is no base and no diff: where your instructions speak of the change, they mean this file.")
	}
	s.WriteString(" Zest sends each Critical or High finding to an adjudicator of its own.\n\n")
	fmt.Fprintf(&s, "%s is %s.\n", c.topIs(), c.Top)
	for _, line := range c.Opening(b.Now) {
		s.WriteString(line + "\n")
	}
	if c.Head != "" {
		fmt.Fprintf(&s, "HEAD pointed at %s when the review started.\n", c.Head)
	}
	if c.File == "" {
		s.WriteString("\nThe changed files, " + c.Holds() + ":\n")
		for _, f := range c.Files {
			fmt.Fprintf(&s, "- %s %s\n", f.Status, f.Path)
		}
	} else {
		s.WriteString("\nCheck what the file claims against the project: whether the code, files, commands and numbers it names are there and do what it says, whether its parts agree with each other, and what it leaves out that its reader needs. In each finding's evidence, name what you found and where, or say that it is a guess and what it rests on. A file has no older version here, so give every finding the relation introduced; the report leaves it out.\n")
	}
	if len(c.Secret) > 0 {
		fmt.Fprintf(&s, "Left out of the diff, since their names look secret: %s\n", strings.Join(c.Secret, ", "))
	}
	if len(c.Own) > 0 {
		fmt.Fprintf(&s, "Left out of the diff, since they are Zest's own files: %s\n", strings.Join(c.Own, ", "))
	}
	if len(c.Locks) > 0 {
		fmt.Fprintf(&s, "Left out of the diff, since a package manager writes these lock files: %s. Read one with git diff or read when a finding depends on it.\n", strings.Join(c.Locks, ", "))
	}
	if b.Focus != "" {
		s.WriteString("\nThe user asked you to start here, then cover the rest of the " + c.noun() + ":\n<focus>\n")
		s.WriteString(b.Focus)
		s.WriteString("\n</focus>\n")
	}
	s.WriteString("\nThe prompts the user typed in this session, oldest first, as evidence of what they wanted (the model's replies are left out):\n")
	if len(b.Prompts) == 0 {
		s.WriteString("The user typed no prompt in this session before /review.\n")
	}
	kept, left := RecentPrompts(b.Prompts, MaxReviewPromptBytes, "[the rest of this prompt is left out]")
	if left > 0 {
		fmt.Fprintf(&s, "[%s left out, to keep this brief short]\n", CountOf(left, "older prompt", "older prompts"))
	}
	for _, p := range kept {
		s.WriteString("<prompt>\n" + p + "\n</prompt>\n")
	}
	what, tag := "diff", "diff"
	if c.File != "" {
		what, tag = "file's text", conversation.TagReviewFile
	}
	if b.SavedIn != "" {
		fmt.Fprintf(&s, "\nThe %s is %d KiB, more than fits here, so it is saved in %s: read it a part at a time with read.\n", what, (len(c.Content)+1023)/1024, b.SavedIn)
		return s.String()
	}
	fmt.Fprintf(&s, "\nThe %s:\n<%s>\n", what, tag)
	content := conversation.MarkForeign(c.Content)
	s.WriteString(content)
	if !strings.HasSuffix(content, "\n") {
		s.WriteString("\n")
	}
	fmt.Fprintf(&s, "</%s>\n", tag)
	return s.String()
}

func (c ReviewChange) SavedAs() string {
	if c.File != "" {
		return "review-file"
	}
	return "review-diff"
}

func (c ReviewChange) topIs() string {
	if c.File != "" {
		return "The session's folder"
	}
	return "The repository's top level"
}

type ReviewPrompts struct {
	Reviewer    string
	Adjudicator string
}

func ReviewerSystem(prompt string) string {
	return "You are part of Zest's /review, as its adversarial reviewer.\n\n" + prompt
}

func AdjudicatorSystem(prompt string) string {
	return "You are part of Zest's /review, as its adjudicator.\n\n" + prompt
}
