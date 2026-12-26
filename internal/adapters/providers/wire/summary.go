package wire

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	summaryKeeps  = "Summaries tend to lose the following, so keep each of them, with exact values: the results of commands and tests, with their numbers and error messages; each cause found and each decision made, with its reason; the approaches tried or rejected, and why; the absolute paths of the files created, changed or saved, such as reports and plans; how the user asked for the work to be done, in their own words; the ID and command of each background shell still running; and the last question you asked the user that is still open, word for word, with any numbered options and their numbers, since the user may answer with just a number."
	summaryLayout = "Start the summary with this line: \"Written at a compaction: compare it with the files and git before acting on it, and trust them where they differ.\" Then use these headings, in this order, leaving out any that would be empty: ## Goal, ## How the user asked for the work to be done, ## Done, ## In progress, ## Background shells, ## Next steps, ## Decisions, ## Open questions, ## Gotchas, ## Workspace. Be honest: say what is broken, untested or uncertain. Your session notes, kept with the notes tool, are sent again after the summary, so leave out what they already hold."
	brailleBlank  = '\u2800'
	summaryFocus  = "The user asked for this summary with the request below. Where it differs from the list above, follow the request.\n<focus>\n%s\n</focus>"
)

func SaysNothing(summary string) bool {
	return !strings.ContainsFunc(summary, func(r rune) bool {
		return unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S) && !unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) && r != brailleBlank
	})
}

func SummaryInstructions(task, focus, closing string) string {
	parts := []string{task + " " + summaryKeeps, summaryLayout}
	if focus != "" {
		parts = append(parts, fmt.Sprintf(summaryFocus, focus))
	}
	return strings.Join(append(parts, closing), "\n\n")
}
