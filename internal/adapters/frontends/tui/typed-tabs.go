package tui

import "strings"

const (
	tabHead    = "\u2001"
	tabRest    = "\u2000"
	tabCell    = tabHead + tabRest + tabRest + tabRest
	pastedHead = "\ufdd1"
	pastedRest = "\ufdd0"
)

var (
	inputForm = strings.NewReplacer("\t", tabCell, tabHead, pastedHead, tabRest, pastedRest)
	typedForm = strings.NewReplacer(tabCell, "\t", tabHead, " ", tabRest, " ", pastedHead, tabHead, pastedRest, tabRest)
	shownForm = strings.NewReplacer(tabHead, " ", tabRest, " ", pastedHead, " ", pastedRest, " ")
)

func (m *model) typedText() string {
	return typedForm.Replace(m.input.Value())
}
