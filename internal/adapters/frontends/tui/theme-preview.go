package tui

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/bezmoradi/zest/internal/core/contracts"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const previewAnswer = `# A heading

A paragraph with **strong** words, *emphasis*, ` + "`code`" + ` and [a link](https://example.com).

- A bullet
1. A number

> A quote

---

` + "```go\nreturn nil\n```" + `

| Table | Head |
|---|---|
| one | two |`

var previewRows = []screen.Record{
	{Name: "Selected", Text: details("the row Enter would choose")},
	{Name: "In use", Text: withMark(details("a row of a list"), "in use")},
}

var previewStatus = screen.Status{
	Folder: "~/projects/demo", Model: "Model", HasEffortLevels: true,
	Context: screen.Context{Shown: true, Percent: 42}, Cost: screen.Cost{Session: "$0.12"},
	Shells: 1, DraftKept: true,
}

func (t Theme) Preview(out io.Writer, width int, wideSymbols bool, own Standard, sanitizer contracts.Sanitizer) error {
	m := newModel(context.Background(), Config{Items: own.Items, Conversation: own.Conversation, Theme: t, Sanitizer: sanitizer, Display: Display{HighlightCode: true}}, nil)
	m.width, m.dark, m.wideSymbols = width, t.appearance == appearanceDark, wideSymbols
	m.useColorsOfOutput()
	m.commitPrompt("What you send")
	m.commitBlocks(parseBlocks(strings.Split(previewAnswer, "\n")), true, "")
	m.commitPrompt("What you send next")
	m.commitCommand("make test")
	m.commitOutput("exit 0", asDone, shownOutput{lines: []string{"What a command prints"}})
	m.commitDone([]cell{{"What Zest did", asValue}})
	m.commitList(previewRows, 0)
	m.commitReport(screen.Report{Title: "A report", Note: "its note", Groups: []screen.ReportGroup{{Records: []screen.Record{valueRow("Name", "value")}}}})
	if err := m.printWithInput(out, previewStatus); err != nil {
		return fmt.Errorf("showing the theme: %w", err)
	}
	return nil
}
