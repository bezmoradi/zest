package tui

import "strings"

const (
	tabHead    = "\u2001"
	tabRest    = "\u2000"
	tabCell    = tabHead + tabRest + tabRest + tabRest
	pastedRest = "\ufdd1"
	pastedHead = "\ufdd2"
	pastedMark = "\ufdd0"

	markItself = pastedMark + "0"
	restItself = pastedMark + "1"
	headItself = pastedMark + "2"
	standIns   = tabHead + tabRest + pastedHead + pastedRest + pastedMark
)

var (
	inputForm = strings.NewReplacer("\t", tabCell, tabHead, pastedHead, tabRest, pastedRest, pastedMark, markItself, pastedRest, restItself, pastedHead, headItself)
	typedForm = strings.NewReplacer(tabCell, "\t", tabHead, " ", tabRest, " ", pastedHead, tabHead, pastedRest, tabRest, markItself, pastedMark, restItself, pastedRest, headItself, pastedHead)
	shownForm = strings.NewReplacer(tabHead, " ", tabRest, " ", pastedHead, " ", pastedRest, " ", markItself, "  ", restItself, "  ", headItself, "  ")

	cellUnits = []string{tabCell, markItself, restItself, headItself}
)

func (m *model) typedText() string {
	return typedForm.Replace(m.input.Value())
}
