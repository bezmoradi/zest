package tui

import (
	"strings"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const stepLabel = 9

func stepMark(th theme, r screen.Record) span {
	if r.Warns {
		return warningMark.row(th).leads()
	}
	if err := screen.CheckStepState(r.State); err != nil {
		return refusedState(th, err)
	}
	if r.State == screen.Asked {
		return span{"? ", th.accent}
	}
	return doneMark.row(th).leads()
}

func stepRow(th theme, width int, r screen.Record) string {
	return fit(spans(append([]span{stepMark(th, r), {stepName(r.Name), th.plain}}, valueSpans(th, r.Text, false)...)...), width)
}

func stepName(name string) string {
	return name + strings.Repeat(" ", stepLabel-len(name))
}

func underStep(th theme, width int, v screen.Value) []string {
	return barred(belowMark, wrapSpans(valueSpans(th, []screen.Value{v}, false), width-len(belowMark)))
}
