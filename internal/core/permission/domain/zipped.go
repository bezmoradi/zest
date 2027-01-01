package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	zipProgram     = "zip"
	zipListEnd     = "@"
	zipLetterPair  = 2
	zipArchiveName = ".zip"
	zipLogName     = ".log"
)

var (
	zipOptions = options{
		long: table(map[option][]string{
			optCheck:   {"show-files", "show-just-unicode", "show-unicode"},
			optTarget:  {"output-file"},
			optRecords: {"logfile-path"},
			optSources: {"move"},
			optNamed:   {"names-stdin"},
			optValue: {
				"before-date", "compression-method", "dot-size", "from-date", "password", "split-size", "suffixes", "temp-path", "unicode", "unzip-command",
			},
		}),
	}
	zipListOptions = []string{"exclude", "include"}
	zipLetters     = map[string]string{
		"@": "names-stdin", "O": "output-file", "P": "password", "TT": "unzip-command", "UN": "unicode", "Z": "compression-method", "b": "temp-path", "ds": "dot-size", "i": "include", "lf": "logfile-path", "m": "move", "n": "suffixes",
		"s": "split-size", "sU": "show-just-unicode", "sf": "show-files", "su": "show-unicode", "t": "from-date", "tt": "before-date", "x": "exclude",
	}
	zipFlagPairs = []string{
		"DF", "FF", "FI", "FS", "MM", "RE", "db", "dc", "dd", "dg", "du", "dv", "fd", "fz", "h2", "la", "li", "ll", "mm", "nw", "sb", "sc", "sd", "so", "sp", "sv", "ws",
	}
)

func zipSpelledOut(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		word := args[i]
		if word == "--" {
			return append(out, args[i:]...)
		}
		text := opening(word)
		if len(text) < len("-x") || text[0] != '-' {
			out = append(out, word)
			continue
		}
		spelled, listed := zipOption(text, Unread(word))
		out = append(out, spelled...)
		if listed {
			i += zipListLength(args[i+1:])
		}
	}
	return out
}

func zipOption(text string, unread bool) (spelled []string, listed bool) {
	if long, ok := strings.CutPrefix(text, "--"); ok {
		name, value, attached := strings.Cut(long, "=")
		if zipLists(name) {
			return nil, !attached
		}
		if attached && slices.Contains(valueOptions, zipOptions.named(name)) {
			return []string{"--" + name, zipValue(value, unread)}, false
		}
		return []string{"--" + name}, false
	}
	for at := 1; at < len(text) && strings.IndexByte(expansionChars, text[at]) < 0; {
		letters := text[at:min(at+zipLetterPair, len(text))]
		if zipLetters[letters] == "" && !slices.Contains(zipFlagPairs, letters) {
			letters = letters[:1]
		}
		at += len(letters)
		name, value := zipLetters[letters], strings.TrimPrefix(text[at:], "=")
		switch {
		case name == "":
		case zipLists(name):
			return spelled, value == ""
		case !slices.Contains(valueOptions, zipOptions.named(name)):
			spelled = append(spelled, "--"+name)
		case value == "":
			return append(spelled, "--"+name), false
		default:
			return append(spelled, "--"+name, zipValue(value, unread)), false
		}
	}
	return spelled, false
}

func zipLists(name string) bool {
	return slices.ContainsFunc(zipListOptions, func(list string) bool { return len(name) > 1 && strings.HasPrefix(list, name) })
}

func zipValue(value string, unread bool) string {
	if unread {
		return UnreadWord(value)
	}
	return value
}

func zipListLength(words []string) int {
	for i, word := range words {
		if word == zipListEnd {
			return i + 1
		}
		if strings.HasPrefix(opening(word), "-") {
			return i
		}
	}
	return len(words)
}

func zippedTo(given arguments) []writtenPath {
	var files []writtenPath
	for _, log := range given.values(optRecords) {
		files = append(files, writtenPath{name: zipNamed(log, zipLogName)})
	}
	archives := given.values(optTarget)
	if len(archives) == 0 {
		archives = given.operands[:min(1, len(given.operands))]
	}
	if !given.has(optCheck) {
		files = append(files, archivesNamed(archives, zipArchiveName)...)
	}
	return files
}

func archivesNamed(archives []string, ending string) []writtenPath {
	var files []writtenPath
	for _, archive := range archives {
		if archive != loneDash {
			files = append(files, writtenPath{name: zipNamed(archive, ending)})
		}
	}
	return files
}

func zipNamed(file, ending string) string {
	if Unread(file) || strings.Contains(filepath.Base(file), ".") || strings.Contains(file, foundPath) {
		return file
	}
	return file + ending
}
