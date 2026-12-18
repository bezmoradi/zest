package domain

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	agreementMarker  = "- A"
	replacedByPrefix = " (replaced by A"
	maxNumberDigits  = 6
)

type Agreement struct {
	Number     int
	ReplacedBy int
	Text       string
}

func (a Agreement) line() string {
	if a.ReplacedBy == 0 {
		return fmt.Sprintf("- A%d: %s", a.Number, a.Text)
	}
	return fmt.Sprintf("- A%d (replaced by A%d): %s", a.Number, a.ReplacedBy, a.Text)
}

type Agreements struct {
	ByNumber map[int]Agreement
	Chars    int
}

func ParseAgreements(notes string) (Agreements, error) {
	parsed := Agreements{ByNumber: map[int]Agreement{}}
	for line := range strings.Lines(notes) {
		agreement, ok := parseAgreementLine(strings.TrimRight(line, "\r\n"))
		if !ok {
			continue
		}
		if _, dup := parsed.ByNumber[agreement.Number]; dup {
			return Agreements{}, fmt.Errorf("the notes have agreed entry A%d twice: give each agreed entry its own number", agreement.Number)
		}
		parsed.ByNumber[agreement.Number] = agreement
		parsed.Chars += utf8.RuneCountInString(line)
	}
	for _, agreement := range parsed.ByNumber {
		if agreement.ReplacedBy == 0 {
			continue
		}
		if agreement.ReplacedBy == agreement.Number {
			return Agreements{}, fmt.Errorf("agreed entry A%d is replaced by itself: name the entry with the new version", agreement.Number)
		}
		if _, ok := parsed.ByNumber[agreement.ReplacedBy]; !ok {
			return Agreements{}, fmt.Errorf("agreed entry A%d is replaced by A%d, which the notes don't have: add A%d as an agreed entry", agreement.Number, agreement.ReplacedBy, agreement.ReplacedBy)
		}
	}
	return parsed, nil
}

func parseAgreementLine(line string) (Agreement, bool) {
	rest, ok := strings.CutPrefix(line, agreementMarker)
	if !ok {
		return Agreement{}, false
	}
	number, rest, ok := cutNumber(rest)
	if !ok {
		return Agreement{}, false
	}
	agreement := Agreement{Number: number}
	if after, replaced := strings.CutPrefix(rest, replacedByPrefix); replaced {
		by, tail, ok := cutNumber(after)
		if !ok {
			return Agreement{}, false
		}
		if rest, ok = strings.CutPrefix(tail, ")"); !ok {
			return Agreement{}, false
		}
		agreement.ReplacedBy = by
	}
	text, ok := strings.CutPrefix(rest, ": ")
	if !ok {
		return Agreement{}, false
	}
	agreement.Text = strings.TrimRight(text, " \t")
	return agreement, agreement.Text != ""
}

func cutNumber(s string) (int, string, bool) {
	end := 0
	for end < len(s) && end < maxNumberDigits && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 || s[0] == '0' || (end < len(s) && s[end] >= '0' && s[end] <= '9') {
		return 0, "", false
	}
	number, err := strconv.Atoi(s[:end])
	if err != nil {
		return 0, "", false
	}
	return number, s[end:], true
}

func CheckAgreementsKept(previous, next Agreements) error {
	for _, number := range sortedNumbers(previous.ByNumber) {
		before := previous.ByNumber[number]
		after, ok := next.ByNumber[number]
		if !ok {
			return fmt.Errorf("the notes leave out agreed entry A%d, so they weren't saved. Agreed entries are never removed: keep this line word for word, or if the agreement changed, add the new version under a new number and move this line under ## Replaced agreements as\n%s", number, Agreement{Number: number, ReplacedBy: nextNumber(previous, next), Text: before.Text}.line())
		}
		if after.Text != before.Text {
			return fmt.Errorf("the notes change the words of agreed entry A%d, so they weren't saved. Agreed entries are never reworded: keep this line word for word, or if the agreement changed, add the new version under a new number and move this line under ## Replaced agreements as\n%s", number, Agreement{Number: number, ReplacedBy: nextNumber(previous, next), Text: before.Text}.line())
		}
		switch {
		case after.ReplacedBy == before.ReplacedBy:
		case before.ReplacedBy != 0:
			return fmt.Errorf("the notes change what replaced agreed entry A%d, so they weren't saved: keep this line as it was\n%s", number, before.line())
		default:
			if _, existed := previous.ByNumber[after.ReplacedBy]; existed {
				return fmt.Errorf("the notes mark agreed entry A%d as replaced by A%d, which was agreed before, so they weren't saved: add the new version under a new number and name that number", number, after.ReplacedBy)
			}
		}
	}
	return nil
}

func nextNumber(previous, next Agreements) int {
	highest := 0
	for _, set := range []map[int]Agreement{previous.ByNumber, next.ByNumber} {
		for number := range set {
			highest = max(highest, number)
		}
	}
	return highest + 1
}

func sortedNumbers(set map[int]Agreement) []int {
	return slices.Sorted(maps.Keys(set))
}
