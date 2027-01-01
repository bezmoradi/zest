package domain

import (
	"regexp"
	"strings"
)

const uncommittedWord = "uncommitted"

type ReviewTarget struct {
	Uncommitted bool
	File        string
	InsideOnly  bool
	Focus       string
}

type fileAsked struct {
	path   string
	rest   string
	asPath bool
}

func ReadReview(typed, piped string, isFile, isThere func(path string) bool) (ReviewTarget, error) {
	line, below, _ := strings.Cut(strings.TrimSpace(typed), "\n")
	line = strings.TrimSpace(line)
	from := func(rest string) string {
		return strings.TrimSpace(strings.TrimSpace(rest+"\n"+below) + "\n\n" + piped)
	}
	if line == uncommittedWord {
		return ReviewTarget{Uncommitted: true, Focus: from("")}, nil
	}
	if rest, ok := strings.CutPrefix(line, uncommittedWord+":"); ok {
		return ReviewTarget{Uncommitted: true, Focus: from(rest)}, nil
	}
	everything := ReviewTarget{Focus: from(line)}
	if line == "" || NamesOtherChange(line) {
		return everything, nil
	}
	asked := readFileAsked(line)
	if (asked.asPath || asked.rest == "") && isFile(asked.path) {
		return ReviewTarget{File: asked.path, Focus: from(asked.rest)}, nil
	}
	if asked.rest == "" && looksLikePath(asked.path) && !isThere(asked.path) {
		return ReviewTarget{}, RefuseReview("`/review` found no file %s, so nothing was reviewed. To review the whole change and say where to start, type more than the one word, such as `/review start with the tests`", asked.path)
	}
	return everything, nil
}

func readFileAsked(line string) fileAsked {
	mentioned, mention := strings.CutPrefix(line, mentionMark)
	if opensQuote(mentioned) {
		if shut := closing(mentioned, 1, mentioned[0]); shut > 0 {
			return fileAsked{path: mentioned[1:shut], rest: strings.TrimSpace(strings.TrimPrefix(mentioned[shut+1:], ":")), asPath: true}
		}
	}
	written, rest, _ := strings.Cut(mentioned, " ")
	word, colon := strings.CutSuffix(written, ":")
	asked := fileAsked{path: word, rest: strings.TrimSpace(rest), asPath: mention || colon || looksLikePath(word)}
	if mention {
		asked.path = MentionTyped(word)
	}
	return asked
}

var fileEnding = regexp.MustCompile(`[^./]\.[A-Za-z][A-Za-z0-9]{0,9}$`)

func looksLikePath(word string) bool {
	return strings.Contains(word, "/") || fileEnding.MatchString(word)
}
