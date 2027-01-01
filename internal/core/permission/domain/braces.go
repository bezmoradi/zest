package domain

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const mostBraced = 256

var bracedRange = regexp.MustCompile(`^(?:(-?\d+)\.\.(-?\d+)|([A-Za-z])\.\.([A-Za-z]))(?:\.\.(-?\d+))?$`)

func (s Spot) braced(word string) []string {
	out, whole := s.bracedWords(word)
	if !whole {
		s.Effort.Spend(math.MaxInt)
	}
	return out
}

func (s Spot) bracedWords(word string) (out []string, whole bool) {
	if !bracesExpand(word) {
		return []string{word}, true
	}
	left := []string{inputQuotes.Replace(Written(word))}
	for len(left) > 0 && len(out)+len(left) <= mostBraced && s.Effort.Spend(1+len(left[0])/pathBytesPerStep) {
		choices, all := s.firstChoices(left[0])
		if !all || choices == nil {
			out = append(out, bracedText(left[0]))
		}
		left = slices.Concat(choices, left[1:])
	}
	for _, text := range left {
		out = append(out, bracedText(text))
	}
	return out, len(left) == 0
}

func bracedText(text string) string {
	if strings.ContainsAny(text, expansionChars) || strings.HasPrefix(text, "~") {
		return UnreadWord(text)
	}
	return text
}

func (s Spot) typedOut(name string, call Call) []Call {
	if !writesFiles(name) && !rewritesFiles(name) || !slices.ContainsFunc(call.Words[1:], bracesExpand) || !s.Effort.Spend(len(call.Words)) {
		return []Call{call}
	}
	typed := call
	typed.Words = call.Words[:1:1]
	for _, word := range call.Words[1:] {
		choices, _ := s.bracedWords(word)
		if !s.Effort.Spend(len(choices)) {
			return []Call{call}
		}
		for _, choice := range choices {
			switch path, inHome := InHome(choice, s.Places.Home); {
			case choice == "":
			case Unread(choice) && inHome:
				typed.Words = append(typed.Words, path)
			case bracesExpand(choice):
				typed.Words = append(typed.Words, choice, choice)
			default:
				typed.Words = append(typed.Words, choice)
			}
		}
	}
	return []Call{call, typed.marked(s.Effort)}
}

func (s Spot) firstChoices(text string) (choices []string, all bool) {
	pairs := bracePairs(text)
	for open := range len(text) {
		if text[open] != '{' || open > 0 && text[open-1] == '$' || open == 0 && strings.HasPrefix(text, "{}") {
			continue
		}
		end, found := s.expandingEnd(text, open, pairs)
		if !found {
			continue
		}
		inside := listedChoices(text[open+1 : end])
		all = true
		if inside == nil {
			inside = rangeChoices(text[open+1 : end])
			if len(inside) > mostBraced {
				inside, all = inside[:1], false
			}
		}
		if inside == nil {
			continue
		}
		if !s.Effort.Spend(len(inside) * (1 + len(text)/pathBytesPerStep)) {
			return nil, false
		}
		for i, choice := range inside {
			inside[i] = text[:open] + choice + text[end+1:]
		}
		return inside, all
	}
	return nil, true
}

func (s Spot) expandingEnd(text string, open int, pairs map[int]int) (end int, found bool) {
	parted, looked := false, 0
	for at := open + 1; at < len(text); at++ {
		if looked++; looked%pathBytesPerStep == 0 && !s.Effort.Spend(1) {
			return 0, false
		}
		switch {
		case text[at] == '{':
			end, paired := pairs[at]
			if !paired {
				return 0, false
			}
			at = end
		case text[at] == ',', strings.HasPrefix(text[at:], "..") && !strings.HasPrefix(text[at:], "..}"):
			parted = true
		case text[at] == '}' && parted:
			return at, true
		}
	}
	return 0, false
}

func bracePairs(text string) map[int]int {
	ends := map[int]int{}
	var open []int
	for at := range len(text) {
		switch {
		case text[at] == '{':
			open = append(open, at)
		case text[at] == '}' && len(open) > 0:
			ends[open[len(open)-1]] = at
			open = open[:len(open)-1]
		}
	}
	return ends
}

func listedChoices(inside string) []string {
	var out []string
	depth, start := 0, 0
	for at := range len(inside) {
		switch {
		case inside[at] == '{':
			depth++
		case inside[at] == '}':
			depth = max(0, depth-1)
		case inside[at] == ',' && depth == 0:
			out = append(out, inside[start:at])
			start = at + 1
		}
	}
	if !strings.Contains(inside, ",") {
		return nil
	}
	return append(out, inside[start:])
}

func rangeChoices(inside string) []string {
	ends := bracedRange.FindStringSubmatch(inside)
	if ends == nil {
		return nil
	}
	step := 1
	if ends[5] != "" {
		given, err := strconv.Atoi(ends[5])
		if err != nil {
			return nil
		}
		step = max(1, given, -given)
	}
	if ends[3] != "" {
		return countedChoices(int(ends[3][0]), int(ends[4][0]), step, func(at int) string { return string(rune(at)) })
	}
	first, badFirst := strconv.Atoi(ends[1])
	last, badLast := strconv.Atoi(ends[2])
	if badFirst != nil || badLast != nil {
		return nil
	}
	width := 0
	if startsPadded(ends[1]) || startsPadded(ends[2]) {
		width = max(len(ends[1]), len(ends[2]))
	}
	return countedChoices(first, last, step, func(at int) string { return fmt.Sprintf("%0*d", width, at) })
}

func startsPadded(number string) bool {
	digits := strings.TrimPrefix(number, "-")
	return len(digits) > 1 && digits[0] == '0'
}

func countedChoices(first, last, step int, name func(at int) string) []string {
	var out []string
	for at := first; first <= last && at <= last || first > last && at >= last; {
		if len(out) > mostBraced {
			break
		}
		out = append(out, name(at))
		if first <= last {
			at += step
		} else {
			at -= step
		}
	}
	return out
}

func (s Spot) bracedAll(words []string) []string {
	if !slices.ContainsFunc(words, bracesExpand) {
		return words
	}
	var out []string
	for _, word := range words {
		out = append(out, s.braced(word)...)
	}
	return out
}
