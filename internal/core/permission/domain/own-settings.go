package domain

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	changesOwnSettings = "it can change Zest's own settings"
	nameMarks          = "_-."
	pathSteps          = 40
	longestName        = 255
)

var (
	homeSpellings = []string{"~", "$HOME", "${HOME}"}
	namesHome     = regexp.MustCompile(`(?:^|[^\pL\pN_.-])~|\bhome\b|homedir|pw_dir|chdir`)
	otherFolder   = regexp.MustCompile(`^(?:-[A-Za-z]*C|--chdir|--directory)`)
	shortOptions  = regexp.MustCompile(`^-[A-Za-z]+`)
	samePlace     = strings.NewReplacer("/./", "/", "//", "/")
)

func (p Places) NamesOwn(a Action, folder string) bool {
	text := a.searched()
	return p.OwnFolder(folder) || strings.Contains(text, FoldName(zestHomeVariable)) || slices.ContainsFunc(p.Own, func(dir string) bool { return names(text, dir, p.Home) || namesBelow(text, dir, p.Home) })
}

func (p Places) ReachOwn(effort *Effort, s Survey, folder string) bool {
	return p.reaches(effort, s, folder, p.OwnFolder)
}

func (p Places) NamesAgents(effort *Effort, s Survey, a Action, folder string) bool {
	text := a.searched()
	return p.reaches(effort, s, folder, func(path string) bool {
		return slices.ContainsFunc(p.Agents, func(dir string) bool { return within(path, dir) })
	}) || slices.ContainsFunc(p.Agents, func(dir string) bool {
		return names(text, dir, p.Home) || namesBelow(text, dir, p.Home) && p.mayLeave(s, text, folder)
	})
}

func (p Places) mayLeave(s Survey, text, folder string) bool {
	return mentions(text, "..", false) || namesHome.MatchString(text) || mentions(text, plainPaths(p.Home), false) ||
		slices.ContainsFunc(p.Spellings(folder, p.Real(folder)), func(path string) bool { return foldedPath(path) == foldedPath(p.Home) }) ||
		s.changesFolder() || s.Any(startsElsewhere)
}

func startsElsewhere(step Step) bool {
	return slices.ContainsFunc(step.Commands, func(call Call) bool {
		return slices.ContainsFunc(call.Words, otherFolder.MatchString)
	})
}

func (p Places) reaches(effort *Effort, s Survey, folder string, counts func(path string) bool) bool {
	leads := func(path string) bool { return slices.ContainsFunc(p.Spellings(path, p.Real(path)), counts) }
	checked := map[string]bool{}
	reaches := func(word string) bool {
		if checked[word] || Unread(word) || !effort.Spend(pathSteps) {
			return false
		}
		checked[word] = true
		_, value, _ := strings.Cut(word, "=")
		return leads(below(folder, word)) || value != "" && leads(below(folder, value))
	}
	named := func(word string) bool {
		return reaches(word) || slices.ContainsFunc(attachedValues(word), reaches)
	}
	return slices.ContainsFunc(s.Redirected, reaches) || s.Any(func(step Step) bool {
		return slices.ContainsFunc(step.Commands, func(call Call) bool { return slices.ContainsFunc(call.Words, named) }) ||
			slices.ContainsFunc(step.Inner, func(inner Survey) bool { return slices.ContainsFunc(inner.Redirected, reaches) })
	})
}

func attachedValues(word string) []string {
	var values []string
	letters := len(shortOptions.FindString(word))
	rest, _, _ := strings.Cut(word[letters:], "/")
	fits := letters - max(0, longestName-letterCount(rest))
	for at := max(2, fits); at <= letters && at < len(word); at++ {
		values = append(values, word[at:])
	}
	return values
}

func letterCount(name string) int {
	count := 0
	for _, r := range name {
		if !unicode.Is(unicode.Mn, r) {
			count++
		}
	}
	return count
}

func (a Action) searched() string {
	return plainPaths(strings.Join([]string{a.Command, a.Dir, a.Input.Text}, "\n"))
}

func plainPaths(text string) string {
	text = FoldName(quotesOut.Replace(text))
	for shorter := samePlace.Replace(text); shorter != text; shorter = samePlace.Replace(text) {
		text = shorter
	}
	return text
}

func names(text, folder, home string) bool {
	if mentions(text, plainPaths(folder), false) {
		return true
	}
	below := belowHome(folder, home)
	return below != "" && (!plainASCII(home) && mentions(text, "/"+below, false) || slices.ContainsFunc(homeSpellings, func(home string) bool {
		return mentions(text, FoldName(home)+"/"+below, false)
	}))
}

func namesBelow(text, folder, home string) bool {
	below := belowHome(folder, home)
	return below != "" && (mentions(text, below, true) || mentions(text, "./"+below, true) || mentions(text, "../"+below, false))
}

func belowHome(folder, home string) string {
	below, err := filepath.Rel(home, folder)
	if home == "" || err != nil || below == "." || !filepath.IsLocal(below) {
		return ""
	}
	return plainPaths(filepath.ToSlash(below))
}

func mentions(text, path string, startsWord bool) bool {
	for at := 0; ; {
		found := strings.Index(text[at:], path)
		if found < 0 {
			return false
		}
		start, end := at+found, at+found+len(path)
		if !endsInName(text[end:]) && (!startsWord || !continuesPath(text[:start])) {
			return true
		}
		at = end
	}
}

func endsInName(after string) bool {
	for _, next := range after {
		return partOfName(next)
	}
	return false
}

func continuesPath(before string) bool {
	runes := []rune(before[max(0, len(before)-len("\U0010ffff")):])
	return len(runes) > 0 && (partOfName(runes[len(runes)-1]) || runes[len(runes)-1] == '/')
}

func partOfName(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(nameMarks, r)
}
