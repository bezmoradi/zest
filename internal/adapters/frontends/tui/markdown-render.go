package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

type mdBlock interface {
	take(line string) bool
	render(th theme, width int) []string
}

type mdOpener func(line string) (mdBlock, bool)

var paragraphInterrupters = []mdOpener{openFence, openHeading, openThematicBreak, openQuote, openList, openTable}

var blockOpeners = append(append([]mdOpener{}, paragraphInterrupters...), openIndentedCode, openParagraph)

func renderMarkdown(text string, th theme, width int) []string {
	return renderBlocks(parseBlocks(strings.Split(expandTabs(text), "\n")), th, max(width, 1), true)
}

func parseBlocks(lines []string) []mdBlock {
	blocks, _ := parseBlocksAt(lines)
	return blocks
}

func parseBlocksAt(lines []string) ([]mdBlock, []int) {
	var blocks []mdBlock
	var starts []int
	var open mdBlock
	for i, line := range lines {
		if open != nil && open.take(line) {
			continue
		}
		open = nil
		if isBlank(line) {
			continue
		}
		for _, opener := range blockOpeners {
			if b, ok := opener(line); ok {
				open = b
				blocks = append(blocks, b)
				starts = append(starts, i)
				break
			}
		}
	}
	return blocks, starts
}

func renderBlocks(blocks []mdBlock, th theme, width int, spaced bool) []string {
	var out []string
	for i, b := range blocks {
		if spaced && i > 0 {
			out = append(out, "")
		}
		out = append(out, b.render(th, width)...)
	}
	return out
}

func interruptsParagraph(line string) bool {
	for _, opener := range paragraphInterrupters {
		if _, ok := opener(line); ok {
			return true
		}
	}
	return false
}

func isBlank(line string) bool {
	return strings.TrimSpace(line) == ""
}

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

func dropIndent(line string, n int) string {
	return line[min(indentOf(line), n):]
}

func prefixRows(rows []string, first, rest string, style lipgloss.Style) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		lead := rest
		if i == 0 {
			lead = first
		}
		if row == "" {
			lead = strings.TrimRight(lead, " ")
		}
		if strings.TrimSpace(lead) != "" {
			lead = style.Render(lead)
		}
		out[i] = lead + row
	}
	return out
}
