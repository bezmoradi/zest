package tui

import "strings"

const (
	tabHead = "\u2001"
	tabRest = "\u2000"
	tabCell = tabHead + tabRest + tabRest + tabRest
)

var plainSpaces = strings.NewReplacer(tabHead, " ", tabRest, " ")

func keepTabs(text string) string {
	return strings.ReplaceAll(text, "\t", tabCell)
}

func typedText(text string) string {
	return plainSpaces.Replace(strings.ReplaceAll(text, tabCell, "\t"))
}
