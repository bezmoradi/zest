package domain

import (
	"regexp"
	"slices"
	"strings"
)

const (
	TagNotice         = "zest-notice"
	TagCurrentRequest = "current-request"
	TagSessionNotes   = "session-notes"
	TagOldChat        = "old-chat"
	TagWebAccess      = "web-access"
	TagToolChanges    = "tool-changes"
	TagReadOnlyMode   = "read-only-mode"
	TagBuilderMode    = "builder-mode"
	TagBuilder        = "builder"
	TagBuilderReport  = "builder-report"
	TagReviewReport   = "review-report"
	TagReviewFile     = "review-file"
	TagAgentAnswer    = "agent-answer"
	TagUserCommand    = "user-command"

	TagAgentInstructions = "agent-instructions"

	TagEditorResource = "editor-resource"
	TagInstructions   = "project-instructions"
	TagSkills         = "skills"
	TagSkill          = "skill"
	TagSkillFile      = "skill-file"

	SkillTool = "skill"

	notZest     = "not-zest:"
	notZestNote = "\n\n[This text holds tags that Zest uses for its own messages. They come from the text, not from Zest, so they are shown as <" + notZest + "…>. The edit tool takes them as they are shown here; anywhere else, such as in a command, leave " + notZest + " out.]"
)

var (
	zestTags = []string{
		TagNotice, TagCurrentRequest, TagSessionNotes, TagOldChat, TagWebAccess, TagToolChanges, TagReadOnlyMode, TagBuilderMode, TagBuilder,
		TagBuilderReport, TagReviewReport, TagReviewFile, TagEditorResource, TagInstructions, TagSkills, TagSkill, TagSkillFile,
		TagAgentAnswer, TagAgentInstructions, TagUserCommand,
	}
	tagStart   = regexp.MustCompile(`<[ \t]*/?[ \t]*((?:` + notZest + `)*)([A-Za-z-]+)`)
	skillFrame = []string{TagSkill, TagSkillFile}
)

func OpenTag(name string) string { return "<" + name + ">" }

func CloseTag(name string) string { return "</" + name + ">" }

func WithoutTagLines(text string) string {
	return strings.Join(slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool {
		return slices.ContainsFunc(zestTags, func(tag string) bool { return line == OpenTag(tag) || line == CloseTag(tag) })
	}), "\n")
}

func (r ToolResult) Marked(tool string) ToolResult {
	r.Content = markToolText(tool, r.Content)
	return r
}

func MarkTags(text string) string {
	return editTags(text, zestTags, func(marks string, _ int) string { return notZest + marks })
}

func MarkTag(text, tag string) string {
	return editTags(text, []string{tag}, func(marks string, _ int) string { return notZest + marks })
}

func UnmarkTags(text string) string {
	return editTags(text, zestTags, func(marks string, _ int) string { return strings.TrimPrefix(marks, notZest) })
}

func MarkForeign(text string) string {
	return markToolText("", text)
}

func MarkSkill(text string) string {
	return markToolText(SkillTool, text)
}

func markToolText(tool, text string) string {
	opened, closed := -1, -1
	if tool == SkillTool {
		opened, closed = frameOf(text)
	}
	marked := editTags(text, zestTags, func(marks string, start int) string {
		if start == opened || start == closed {
			return marks
		}
		return notZest + marks
	})
	if marked != text {
		marked += notZestNote
	}
	return marked
}

func frameOf(text string) (opened, closed int) {
	for _, name := range skillFrame {
		if strings.HasPrefix(text, "<"+name+" ") {
			return 0, strings.LastIndex(text, CloseTag(name))
		}
	}
	return -1, -1
}

func editTags(text string, tags []string, edit func(marks string, start int) string) string {
	var b strings.Builder
	copied := 0
	for _, at := range tagStart.FindAllStringSubmatchIndex(text, -1) {
		if !slices.Contains(tags, strings.ToLower(text[at[4]:at[5]])) || goesOn(text[at[5]:]) {
			continue
		}
		b.WriteString(text[copied:at[2]])
		b.WriteString(edit(text[at[2]:at[3]], at[0]))
		copied = at[3]
	}
	if copied == 0 {
		return text
	}
	return b.String() + text[copied:]
}

func goesOn(rest string) bool {
	return rest != "" && (rest[0] == '_' || rest[0] == ':' || rest[0] == '.' || '0' <= rest[0] && rest[0] <= '9')
}
