package services

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
)

type Document struct {
	Path  string
	About string
	Text  string
}

type heading struct {
	level  int
	title  string
	anchor string
	line   int
}

var (
	headingLine  = regexp.MustCompile(`^(#{1,6}) +(.+?) *$`)
	fenceLine    = regexp.MustCompile("^ *(`{3,}|~{3,})")
	markdownLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
)

func (d Document) Title() string {
	if found := headingsOf(strings.Split(d.Text, "\n")); len(found) > 0 {
		return found[0].title
	}
	return d.Path
}

func readDocument(documents []Document, file string) (string, error) {
	name, anchor, _ := strings.Cut(file, "#")
	name, err := domain.SkillFile(name)
	if err != nil {
		return "", err
	}
	for _, d := range documents {
		if d.Path == name {
			return d.part(anchor)
		}
	}
	for _, d := range documents {
		if path.Base(d.Path) == path.Base(name) {
			return "", fmt.Errorf("there is no document %s; did you mean %s?", name, d.Path)
		}
	}
	return "", fmt.Errorf("there is no document %s; the skill's guide lists them", name)
}

func (d Document) part(anchor string) (string, error) {
	lines := strings.Split(d.Text, "\n")
	headings := headingsOf(lines)
	start, end, below := 0, len(lines), headings
	if len(headings) > 0 && headings[0].line == 0 {
		below = headings[1:]
	}
	if anchor != "" {
		at := -1
		for i, h := range headings {
			if h.anchor == anchor {
				at = i
				break
			}
		}
		if at < 0 {
			return "", fmt.Errorf("%s has no section #%s; open it without one to read it or to see its sections", d.Path, anchor)
		}
		start, below = headings[at].line, headings[at+1:]
		for i, h := range below {
			if h.level <= headings[at].level {
				end, below = h.line, below[:i]
				break
			}
		}
	}
	text := strings.Join(lines[start:end], "\n")
	if len(text) <= domain.MaxSkillBytes || len(below) == 0 {
		return text, nil
	}
	return d.outline(strings.Join(lines[start:below[0].line], "\n"), len(text), below), nil
}

func (d Document) outline(opening string, size int, below []heading) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n[The rest is left out here, since this part of the document is %d KiB long. Open the section you need with `file`:]\n\n", strings.TrimRight(opening, "\n"), size>>10)
	level := below[0].level
	for _, h := range below {
		if h.level <= level {
			level = h.level
			fmt.Fprintf(&b, "- `%s#%s`: %s\n", d.Path, h.anchor, h.title)
		}
	}
	return b.String()
}

func headingsOf(lines []string) []heading {
	var found []heading
	used := map[string]int{}
	fence := ""
	for i, line := range lines {
		if mark := fenceLine.FindStringSubmatch(line); mark != nil {
			switch {
			case fence == "":
				fence = mark[1]
			case strings.HasPrefix(mark[1], fence):
				fence = ""
			}
			continue
		}
		parts := headingLine.FindStringSubmatch(line)
		if fence != "" || parts == nil {
			continue
		}
		title := strings.ReplaceAll(markdownLink.ReplaceAllString(parts[2], "$1"), "`", "")
		anchor := anchorOf(title)
		seen := used[anchor]
		used[anchor]++
		if seen > 0 {
			anchor = fmt.Sprintf("%s-%d", anchor, seen)
		}
		found = append(found, heading{level: len(parts[1]), title: title, anchor: anchor, line: i})
	}
	return found
}

func anchorOf(title string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-', r == '_', unicode.IsLetter(r), unicode.IsDigit(r):
			return unicode.ToLower(r)
		}
		return -1
	}, title)
}
