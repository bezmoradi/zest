package domain

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	tempProgram = "mktemp"
	tempMark    = "XXX"
	tempPlaced  = "$TMPDIR"

	tempPlaceOption = "--tmpdir"
)

var (
	TempPlaces  = []string{"PATH", "TMPDIR"}
	tempSetters = map[string]string{
		"compgen": "", "declare": "", "float": "", "getln": "", "getopts": "", "integer": "", "local": "", "pcre_match": "", "print": "v", "private": "", "set": "A", "strftime": "", "sysread": "",
		"typeset": "", "vared": "", "wait": "p", "zcurses": "", "zformat": "", "zparseopts": "", "zregexparse": "", "zselect": "", "zstat": "", "zstyle": "", "zsystem": "", "ztcp": "",
	}
	shellChangers = []string{".", "source", "autoload", "disable", "emulate", "enable", "hash", "zmodload"}
	tempPlace     = regexp.MustCompile("^\\$(?:TMPDIR|\\{TMPDIR(?:%/|:?-(/[^$`{}*?\\[]*))?\\})(?:/([^$`{}*?\\[]*))?$")
	shellSets     = []string{"_", "BASH_REMATCH", "COPROC", "DIRSTACK", "FUNCNAME", "LINENO", "MAPFILE", "OLDPWD", "OPTARG", "OPTIND", "PIPESTATUS", "PWD", "RANDOM", "REPLY", "SECONDS"}
	namedVariable = regexp.MustCompile(`\$\{?([A-Za-z_]\w*|[0-9@*])`)
	unsplitPath   = regexp.MustCompile(`^(?:/[A-Za-z0-9/_.+-]*)?$`)
	unsplitWord   = regexp.MustCompile(`^[A-Za-z0-9/_.+=:%${}-]*$`)
	tempFlags     = map[string]bool{"d": true, "directory": true, "q": true, "quiet": true}
)

type TempFile struct {
	Paths  []string
	Folder bool
	Whole  bool
	Below  string
	Copied []string
}

func (t TempFile) Or(other TempFile) TempFile {
	return TempFile{Paths: slices.Concat(t.Paths, other.Paths), Folder: t.Folder && other.Folder, Whole: t.Whole && other.Whole}
}

func MakesTempFile(words []string) bool {
	return len(words) > 0 && words[0] == tempProgram
}

func ResetsVariables(words []string) (names []string, all bool) {
	if Unread(words[0]) || slices.Contains(shellChangers, words[0]) {
		return nil, true
	}
	letter, sets := tempSetters[words[0]]
	if !sets || letter != "" && !slices.ContainsFunc(words[1:], func(word string) bool { return strings.HasPrefix(Written(word), "-") && strings.Contains(word, letter) }) {
		return nil, false
	}
	for _, word := range words[1:] {
		if Unread(word) {
			return nil, true
		}
		names = append(names, strings.FieldsFunc(word, func(r rune) bool { return !isNameRune(r) })...)
	}
	return names, false
}

func SetByShell(name string) bool {
	return slices.Contains(shellSets, name)
}

func isNameRune(r rune) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func ReadTempFile(words []string) (TempFile, bool) {
	out := TempFile{Whole: !slices.ContainsFunc(words[1:], splits)}
	place, template := "", ""
	inPlace := func(value string) bool {
		_, own := out.inTempPlace(value)
		if !own {
			place = value
		}
		return own || !Unread(value) && !strings.ContainsAny(value, GlobChars)
	}
	args := words[1:]
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if name, value, long := strings.Cut(Written(arg), "="); long && name == tempPlaceOption && Unread(arg) {
			if !inPlace(UnreadWord(value)) {
				return TempFile{}, false
			}
			continue
		}
		if below, own := out.inTempPlace(arg); own && strings.Contains(filepath.Base(below), tempMark) && template == "" {
			template = tempPlaced
			continue
		}
		if Unread(arg) || strings.ContainsAny(arg, GlobChars) {
			return TempFile{}, false
		}
		if long, ok := strings.CutPrefix(arg, "--"); ok {
			name, value, _ := strings.Cut(long, "=")
			switch {
			case tempFlags[name] && name == long:
				out.Folder = out.Folder || name == "directory"
			case name == "tmpdir":
				place = value
			case name != "suffix" || strings.Contains(value, "/"):
				return TempFile{}, false
			}
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			if template != "" || !strings.Contains(filepath.Base(arg), tempMark) {
				return TempFile{}, false
			}
			template = arg
			continue
		}
		for letters := arg[1:]; letters != ""; letters = letters[1:] {
			letter := letters[:1]
			if tempFlags[letter] {
				out.Folder = out.Folder || letter == "d"
				continue
			}
			value := letters[1:]
			if value == "" && i+1 < len(args) {
				i++
				value = args[i]
			}
			switch {
			case value == "", letter != "p" && letter != "t", letter == "p" && !inPlace(value):
				return TempFile{}, false
			case letter == "t" && (Unread(value) || strings.ContainsAny(value, GlobChars+"/")):
				return TempFile{}, false
			}
			break
		}
	}
	switch template {
	case tempPlaced:
		return out, place == ""
	case "":
	default:
		out.Paths = append(out.Paths, template)
	}
	if place != "" {
		out.Paths = append(out.Paths, filepath.Join(place, cmp.Or(template, tempMark)))
	}
	return out, true
}

func splits(word string) bool {
	if Unread(word) {
		word = inputQuotes.Replace(Written(word))
	}
	return !unsplitWord.MatchString(word)
}

func UnsplitTempPlace(place string) bool {
	return unsplitPath.MatchString(place)
}

func UnsplitName(name string) bool {
	return unsplitWord.MatchString(name) && !strings.ContainsAny(name, "${}")
}

func (t *TempFile) inTempPlace(word string) (below string, own bool) {
	if !Unread(word) || strings.Contains(word, `\\`) {
		return "", false
	}
	found := tempPlace.FindStringSubmatch(inputQuotes.Replace(Written(word)))
	if found == nil || climbs(found[2]) {
		return "", false
	}
	if found[1] != "" {
		t.Paths = append(t.Paths, filepath.Join(found[1], cmp.Or(found[2], tempMark)))
	}
	return found[2], true
}

func (t TempFile) Relative() bool {
	return slices.ContainsFunc(t.Paths, func(path string) bool { return !filepath.IsAbs(path) })
}

func (t TempFile) Deep() bool {
	return strings.Count(t.Below, "/") > 1
}

func MakesLinks(words []string) bool {
	return slices.Contains([]string{linkProgram, linkOnly}, ProgramKey(words[0]))
}

func (t TempFile) Reaches(rest string) (TempFile, bool) {
	if rest == "" {
		return t, true
	}
	t.Below = rest
	return t, t.Folder && rest[0] == '/' && !entersFolder(rest) && !strings.ContainsAny(rest, GlobChars+expansionChars+`\`) && !climbs(rest)
}

func (s Spot) tempHold(temp TempFile, call Call) (string, bool) {
	if temp.Below != "" && s.Exists != nil && s.Exists(temp.Below) {
		return "", false
	}
	if temp.Deep() && slices.ContainsFunc(temp.Copied, func(source string) bool { return s.copiesLink(source, temp.Below, call) }) {
		return "", false
	}
	return s.deletes(temp.Paths, call, nil), true
}

func (s Spot) copiesLink(source, below string, call Call) bool {
	if Unread(source) || strings.ContainsAny(source, GlobChars) || call.AfterCd && !filepath.IsAbs(source) || s.onDisk == nil {
		return true
	}
	top := s.absolute(source)
	above, ok := s.RealPath(filepath.Dir(top))
	if !ok || !s.Effort.Spend(pathSteps) {
		return true
	}
	parts := strings.Split(strings.Trim(below, "/"), "/")
	for i := range parts {
		inside := filepath.Join(parts[i : len(parts)-1]...)
		if real, ok := s.RealPath(filepath.Join(top, inside)); !ok || real != filepath.Join(above, filepath.Base(top), inside) {
			return true
		}
	}
	return false
}

type Move struct {
	Lost bool
	Into string
	From []string
}

func Moves(reached Reached, words []string) []Move {
	var out []Move
	for _, command := range reached.Commands {
		into, from := command.movesInto()
		if into == "" {
			continue
		}
		if command.Args.Kind != InputNone {
			from = append(slices.Clone(from), AddedWord(foundPath))
		}
		if command.Found && ProgramKey(words[0]) == "find" && slices.Contains(from, foundPath) {
			from = append(slices.DeleteFunc(slices.Clone(from), func(source string) bool { return source == foundPath }), readFind(words[1:]).starts...)
		}
		out = append(out, Move{Into: into, From: from, Lost: command.AfterCd && len(command.Folders) == 0})
	}
	return out
}

func (c Call) movesInto() (into string, from []string) {
	name, args := ProgramKey(c.Words[0]), c.Words[1:]
	switch name {
	case "mv":
		return moveOptions.joinedArguments(args).destination()
	case "rsync":
		if given := rsyncOptions.joinedArguments(args); given.has(optSources) {
			return given.destination()
		}
	case "git":
		if _, at := gitOwnOptions(args); wordAt(args, at) == "mv" {
			return arguments{operands: operands(args[at+1:])}.destination()
		}
	}
	if given, removes := archivedAway(name, args); removes {
		return archiveOf(name, given), packedFiles(name, given)
	}
	return "", nil
}

func archiveOf(name string, given arguments) string {
	if name == zipProgram && !given.has(optTarget) {
		return wordAt(given.operands, 0)
	}
	return given.last(optTarget)
}

func Copies(reached Reached) []Move {
	var out []Move
	for _, command := range reached.Commands {
		name, args := ProgramKey(command.Words[0]), command.Words[1:]
		into, from, copies := copiedInto(name, args)
		if !copies {
			continue
		}
		if command.Args.Kind != InputNone || command.Found {
			from = append(slices.Clone(from), AddedWord(foundPath))
		}
		if into != "" {
			out = append(out, Move{Into: into, From: from})
		}
	}
	return out
}

func copiedInto(name string, args []string) (into string, from []string, copies bool) {
	switch {
	case slices.Contains(mirrorPrograms, name):
		into, from, copies = mirrored(name, writerReadings[name][0].joinedArguments(args))
		if len(from) == 0 {
			from = []string{AddedWord(foundPath)}
		}
		return into, from, copies
	case name == syncProgram, name == copyProgram && slices.ContainsFunc(args, copiesFolders):
		into, from = writerReadings[name][0].joinedArguments(args).destination()
		return into, from, true
	}
	return "", nil, false
}

func copiesFolders(arg string) bool {
	return shortened(arg, "--archive") || shortened(arg, "--recursive") || shortFlag(arg, 'a', "") || shortFlag(arg, 'r', "") || shortFlag(arg, 'R', "")
}

func RelativePath(word string) bool {
	return !Unread(word) && !filepath.IsAbs(word)
}

func NamedVariables(word string) []string {
	if !Unread(word) {
		return nil
	}
	var out []string
	for _, found := range namedVariable.FindAllStringSubmatch(Written(word), -1) {
		out = append(out, found[1])
	}
	return out
}

func NamesVariable(word, name string) bool {
	if !Unread(word) {
		return false
	}
	_, rest, found := strings.Cut(Written(word), "$")
	if name == PositionalValues {
		for ; found; _, rest, found = strings.Cut(rest, "$") {
			if opened := strings.TrimPrefix(rest, "{"); opened != "" && strings.IndexByte(positionalNames, opened[0]) >= 0 {
				return true
			}
		}
		return false
	}
	for ; found; _, rest, found = strings.Cut(rest, "$") {
		after, named := strings.CutPrefix(strings.TrimPrefix(rest, "{"), name)
		if named && (after == "" || !isNameRune(rune(after[0]))) {
			return true
		}
	}
	return false
}

func BelowVariable(word string) (name string, ok bool) {
	rest, found := strings.CutPrefix(inputQuotes.Replace(Written(word)), "$")
	if !found || !Unread(word) {
		return "", false
	}
	if inside, braced := strings.CutPrefix(rest, "{"); braced {
		name, rest, ok = strings.Cut(inside, "}")
	} else {
		at := strings.IndexFunc(rest, func(r rune) bool { return !isNameRune(r) })
		if at < 0 {
			at = len(rest)
		}
		name, rest, ok = rest[:at], rest[at:], true
	}
	return name, ok && (rest == "" || rest[0] == '/') && !climbs(rest)
}
