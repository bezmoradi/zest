package domain

import (
	"strings"
	"unicode/utf8"
)

const (
	longNameRunes  = 6
	shortNameEdits = 1
	longNameEdits  = 2
)

func Closest(typed string, names []string) (string, bool) {
	best, bestEdits, ties := "", longNameEdits+1, 0
	typedRunes := utf8.RuneCountInString(typed)
	for _, name := range names {
		allowed := allowedEdits(name)
		if longer := typedRunes - utf8.RuneCountInString(name); max(longer, -longer) > allowed {
			continue
		}
		edits := editDistance(strings.ToLower(typed), strings.ToLower(name))
		if edits > allowed {
			continue
		}
		switch {
		case edits < bestEdits:
			best, bestEdits, ties = name, edits, 1
		case edits == bestEdits:
			ties++
		}
	}
	return best, ties == 1
}

func allowedEdits(name string) int {
	if len([]rune(name)) < longNameRunes {
		return shortNameEdits
	}
	return longNameEdits
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	rows := make([][]int, len(ra)+1)
	for i := range rows {
		rows[i] = make([]int, len(rb)+1)
		rows[i][0] = i
	}
	for j := range rows[0] {
		rows[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			replaced := rows[i-1][j-1]
			if ra[i-1] != rb[j-1] {
				replaced++
			}
			rows[i][j] = min(rows[i-1][j]+1, rows[i][j-1]+1, replaced)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				rows[i][j] = min(rows[i][j], rows[i-2][j-2]+1)
			}
		}
	}
	return rows[len(ra)][len(rb)]
}
