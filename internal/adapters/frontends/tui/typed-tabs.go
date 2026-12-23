package tui

import "strings"

const (
	tabHead    = "\u2001"
	tabRest    = "\u2000"
	tabCell    = tabHead + tabRest + tabRest + tabRest
	pastedMark = "\ufdd0"
	pastedHead = pastedMark + "1"
	pastedRest = pastedMark + "0"
	pastedSelf = pastedMark + "2"
)

var (
	inputForm = strings.NewReplacer("\t", tabCell, tabHead, pastedHead, tabRest, pastedRest, pastedMark, pastedSelf)
	typedForm = strings.NewReplacer(tabCell, "\t", tabHead, " ", tabRest, " ", pastedHead, tabHead, pastedRest, tabRest, pastedSelf, pastedMark)
	shownForm = strings.NewReplacer(tabHead, " ", tabRest, " ", pastedHead, "  ", pastedRest, "  ", pastedSelf, "  ")

	cellUnits = []string{tabCell, pastedHead, pastedRest, pastedSelf}
)

func (m *model) typedText() string {
	return typedForm.Replace(m.input.Value())
}
