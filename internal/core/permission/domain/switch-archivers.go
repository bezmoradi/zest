package domain

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	sevenZipAdds   = "a"
	unpacks        = "x"
	unpacksFlat    = "e"
	sevenZipInto   = "o"
	ownFolder      = "*"
	rarInto        = "op"
	rarAdds        = "afmu"
	rarMoves       = "m"
	rarEveryFile   = "*"
	fromInput      = "si"
	listMark       = "@"
	sevenZipEnding = ".7z"
	rarEnding      = ".rar"
)

type switchArchiver struct {
	ending string
	reads  func(line switchedLine) arguments
}

type switchedLine struct {
	command  string
	switches []string
	words    []string
	afterEnd []string
}

var (
	switchArchivers = map[string]switchArchiver{
		"7z":    {ending: sevenZipEnding, reads: sevenZipped},
		"7za":   {ending: sevenZipEnding, reads: sevenZipped},
		"7zr":   {ending: sevenZipEnding, reads: sevenZipped},
		"7zz":   {ending: sevenZipEnding, reads: sevenZipped},
		"rar":   {ending: rarEnding, reads: rarred},
		"unrar": {ending: rarEnding, reads: rarred},
	}
	sevenZipNames = regexp.MustCompile(`(?is)^i(?:r[-0]?)?(?:m[-2]?)?(?:w-?)?([!@])(.*)$`)
	rarDeletes    = []string{"df", "dw"}
)

func (a switchArchiver) arguments(args []string) arguments {
	line := switchedLine{}
	for i, word := range args {
		if word == "--" {
			line.afterEnd = args[i+1:]
			break
		}
		if text, given := strings.CutPrefix(opening(word), "-"); given {
			if Unread(word) {
				text = UnreadWord(text)
			}
			line.switches = append(line.switches, text)
			continue
		}
		line.words = append(line.words, word)
	}
	if len(line.words) == 0 {
		return arguments{}
	}
	line.command, line.words = strings.ToLower(line.words[0]), line.words[1:]
	return a.reads(line)
}

func (l switchedLine) has(names ...string) bool {
	return slices.ContainsFunc(l.switches, func(text string) bool { return slices.Contains(names, strings.ToLower(text)) })
}

func (l switchedLine) unpacksFiles() bool {
	return l.command == unpacks || l.command == unpacksFlat
}

func (l switchedLine) folderAfter(name string) string {
	folder := ""
	for _, text := range l.switches {
		if written := opening(text); len(written) > len(name) && strings.EqualFold(written[:len(name)], name) {
			folder = written[len(name):]
			if Unread(text) {
				folder = UnreadWord(folder)
			}
		}
	}
	return folder
}

func (l switchedLine) unpacked(names []string, folder string) arguments {
	archive := min(1, len(names))
	members := slices.Clone(names[archive:])
	if l.command == unpacksFlat {
		for i, member := range members {
			if !Unread(member) {
				members[i] = filepath.Base(member)
			}
		}
	}
	out := arguments{operands: slices.Concat(names[:archive], members), options: []given{{kind: optMakes}}}
	if folder != "" {
		out.options = append(out.options, given{kind: optFolder, value: folder})
	}
	return out
}

func (l switchedLine) readsInput() bool {
	return slices.ContainsFunc(l.switches, func(text string) bool { return strings.HasPrefix(strings.ToLower(opening(text)), fromInput) })
}

func sevenZipped(line switchedLine) arguments {
	if line.command != sevenZipAdds && !line.unpacksFiles() {
		return arguments{}
	}
	names, listed := withoutLists(line.words)
	names = append(names, line.afterEnd...)
	if line.has("an") {
		names = append([]string{loneDash}, names...)
	}
	for _, text := range line.switches {
		found := sevenZipNames.FindStringSubmatch(opening(text))
		switch {
		case found == nil:
		case found[1] == listMark:
			listed = true
		case Unread(text):
			names = append(names, UnreadWord(found[2]))
		default:
			names = append(names, found[2])
		}
	}
	if line.unpacksFiles() {
		folder := line.folderAfter(sevenZipInto)
		if folder == ownFolder {
			folder = ""
		}
		out := line.unpacked(names, folder)
		if line.has("so") {
			out.options = append(out.options, given{kind: optCheck})
		}
		return out
	}
	return archivedWith(names, currentFolder, listed, line.has("sdel"), line.readsInput())
}

func rarred(line switchedLine) arguments {
	if line.command == "" || !strings.Contains(rarAdds, line.command[:1]) && !line.unpacksFiles() {
		return arguments{}
	}
	names, listed := slices.Concat(line.words, line.afterEnd), false
	if !line.has(listMark) {
		names, listed = withoutLists(names)
	}
	if line.unpacksFiles() {
		return line.rarUnpacked(names)
	}
	return archivedWith(names, rarEveryFile, listed, line.command[:1] == rarMoves || line.has(rarDeletes...), line.readsInput())
}

func (l switchedLine) rarUnpacked(names []string) arguments {
	folder := l.folderAfter(rarInto)
	var others []string
	for i, name := range names {
		if i > 0 && strings.HasSuffix(strings.TrimRight(Written(name), `"'`), "/") {
			folder = name
			continue
		}
		others = append(others, name)
	}
	if last := len(others) - 1; folder == "" && last > 0 && filepath.IsAbs(others[last]) {
		folder, others = others[last], others[:last]
	}
	return l.unpacked(others, folder)
}

func withoutLists(words []string) (names []string, listed bool) {
	for _, word := range words {
		if strings.HasPrefix(opening(word), listMark) {
			listed = true
			continue
		}
		names = append(names, word)
	}
	return names, listed
}

func archivedWith(names []string, unnamed string, listed, deletes, fed bool) arguments {
	out := arguments{operands: names, options: []given{{kind: optPacks}}}
	if fed || !deletes {
		return out
	}
	out.options = append(out.options, given{kind: optSources})
	if listed {
		out.options = append(out.options, given{kind: optNamesFile})
	} else if len(names) == 1 {
		out.operands = append(out.operands, unnamed)
	}
	return out
}
