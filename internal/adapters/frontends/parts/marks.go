package parts

import screen "github.com/bezmoradi/zest/internal/core/screen/domain"

const (
	promptMark   = "prompt"
	doneMark     = "done"
	resultMark   = "result"
	answerMark   = "answer"
	bulletMark   = "bullet"
	quoteMark    = "quote"
	lineMark     = "line"
	columnMark   = "column"
	crossMark    = "cross"
	selectedMark = "selected"
)

func marks() []screen.Mark {
	return []screen.Mark{
		{Name: promptMark, Text: "›", ASCII: ">"},
		{Name: doneMark, Text: "✓"},
		{Name: resultMark, Text: "↳"},
		{Name: answerMark, Text: "◆", ASCII: "*"},
		{Name: bulletMark, Text: "•", ASCII: "*"},
		{Name: quoteMark, Text: "│", ASCII: "|"},
		{Name: lineMark, Text: "─", ASCII: "-"},
		{Name: columnMark, Text: "│", ASCII: "|"},
		{Name: crossMark, Text: "┼", ASCII: "+"},
		{Name: selectedMark, Text: "▸"},
	}
}
