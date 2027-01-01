package shellparse

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	fieldMark   = "\x02"
	allValues   = "@"
	readsPlain  = "rse"
	unnamedRead = "REPLY"
	maxGiven    = 1 << 16
)

var valueParam = regexp.MustCompile(`^\$(?:(\w+|@)|\{(\w+|@)(?:\[(\d+|@)\])?\})$`)

func (w *walker) holds(name string, values ...string) {
	for _, value := range values {
		w.expandsHeld(name + "=" + value)
	}
	if name == homeVariable || domain.Unread(name) || domain.SetByShell(name) {
		values = nil
	}
	w.keeps(name, values...)
}

func (w *walker) keeps(name string, values ...string) {
	if !w.script.WrittenOut {
		w.names(name, values)
		return
	}
	known := slices.ContainsFunc(values, func(value string) bool { return !domain.Unread(value) })
	if size := givenSize(values); known && size <= maxGiven && w.effort.Spend(1+size/bytesPerStep) {
		w.given = w.given.With(name, values)
		return
	}
	w.forgets(name)
}

func (w *walker) names(name string, values []string) {
	for _, value := range values {
		climbs, given := w.named.Of(value)
		if !domain.Unread(value) {
			w.valued, given = true, true
		}
		if given {
			w.named[name] = w.named[name] || climbs || domain.Climbs(value)
		}
	}
}

func givenSize(values []string) int {
	size := len(values)
	for _, value := range values {
		size += len(value)
	}
	return size
}

func (w *walker) forgets(name string) {
	if w.given != nil {
		w.given = w.given.With(name)
	}
}

func (w *walker) restores(outer *domain.Given, names []string) {
	for _, name := range names {
		if w.given != outer {
			w.given = w.given.With(name, outer.Of(w.effort, name)...)
		}
	}
}

func (w *walker) assigns(a *syntax.Assign) {
	switch {
	case a.Name == nil || a.Naked:
	case a.Array != nil:
		var values []string
		if a.Append {
			values = slices.Clone(w.way(a.Name.Value))
		}
		for _, element := range a.Array.Elems {
			if element.Index != nil || element.Value == nil {
				w.holds(a.Name.Value)
				return
			}
			values = append(values, w.fields(element.Value)...)
		}
		w.holds(a.Name.Value, values...)
	case a.Index != nil:
		w.holds(a.Name.Value)
	default:
		value := ""
		if a.Value != nil {
			value = w.value(a.Value)
			if _, made := w.makesTemp(a.Value); made {
				w.valued = true
				if w.script.WrittenOut {
					value = domain.OwnTempPlace(a.Name.Value)
				}
			}
		}
		if a.Append && !domain.Unread(value) {
			before := w.way(a.Name.Value)
			if len(before) != 1 || domain.Unread(before[0]) {
				w.holds(a.Name.Value)
				return
			}
			value = before[0] + value
		}
		w.holds(a.Name.Value, value)
	}
}

func (w *walker) way(name string) []string {
	ways := w.given.Of(w.effort, name)
	if len(ways) == 0 || name == workingFolder && w.place.AfterCd {
		return nil
	}
	w.ways = max(w.ways, len(ways))
	way := ways[w.script.Pick%len(ways)]
	if !w.effort.Spend(1 + givenSize(way)/bytesPerStep) {
		return nil
	}
	return way
}

func (w *walker) valuesOf(p *syntax.ParamExp) (values []string, all, known bool) {
	if w.given == nil || !w.script.WrittenOut {
		return nil, false, false
	}
	named := valueParam.FindStringSubmatch(w.written(p))
	if named == nil {
		return nil, false, false
	}
	name, index := named[1]+named[2], named[3]
	if at, err := strconv.Atoi(name); err == nil && at > 0 {
		name, index = domain.PositionalValues, strconv.Itoa(at-1)
	} else if name == domain.PositionalValues {
		index = allValues
	}
	values = w.way(name)
	if values == nil || index == allValues {
		return values, true, values != nil
	}
	at := 0
	if index != "" {
		parsed, err := strconv.Atoi(index)
		if err != nil {
			return nil, false, false
		}
		at = parsed
	}
	if at >= len(values) || domain.Unread(values[at]) {
		return nil, false, false
	}
	return values[at : at+1], false, true
}

func (w *walker) valueGiven(p *syntax.ParamExp) (string, bool) {
	values, all, known := w.valuesOf(p)
	if !known || all && (len(values) != 1 || domain.Unread(values[0])) {
		return "", false
	}
	return values[0], true
}

func (w *walker) fields(word *syntax.Word) []string {
	if !w.script.WrittenOut {
		return []string{w.value(word)}
	}
	if len(word.Parts) == 1 {
		if p, ok := onlyParam(word.Parts[0]); ok {
			if values, all, known := w.valuesOf(p); known && all {
				return values
			}
		}
	}
	w.splits = true
	text := w.value(word)
	w.splits = false
	if domain.Unread(text) || !strings.Contains(text, fieldMark) {
		if _, param := word.Parts[0].(*syntax.ParamExp); text == "" && param && len(word.Parts) == 1 {
			return nil
		}
		return []string{text}
	}
	return slices.DeleteFunc(strings.Split(text, fieldMark), func(field string) bool { return field == "" })
}

func onlyParam(part syntax.WordPart) (*syntax.ParamExp, bool) {
	if quoted, ok := part.(*syntax.DblQuoted); ok && !quoted.Dollar && len(quoted.Parts) == 1 {
		part = quoted.Parts[0]
	}
	p, ok := part.(*syntax.ParamExp)
	return p, ok
}

func (w *walker) unquoted(value string) string {
	if !w.splits || !strings.ContainsAny(value, " \t\n") {
		return value
	}
	out := strings.Join(strings.Fields(value), fieldMark)
	if strings.TrimLeft(value, " \t\n") != value {
		out = fieldMark + out
	}
	if strings.TrimRight(value, " \t\n") != value {
		out += fieldMark
	}
	return out
}

func (w *walker) spread(args []*syntax.Word) (words []string, from []*syntax.Word) {
	for _, arg := range args {
		for _, field := range w.fields(arg) {
			words, from = append(words, field), append(from, arg)
		}
	}
	if len(words) == 0 && len(args) > 0 {
		return []string{""}, args[:1]
	}
	return words, from
}

func (w *walker) forEach(loop syntax.Loop, read func()) {
	words, ok := loop.(*syntax.WordIter)
	if !ok || words.Name == nil {
		w.sometimes(func() { w.round(read) })
		return
	}
	var items []string
	if words.InPos.IsValid() {
		items, _ = w.spread(words.Items)
	} else {
		items = w.way(domain.PositionalValues)
	}
	name, start, known := words.Name.Value, w.place, false
	w.holds(name)
	for _, item := range items {
		if domain.Unread(item) {
			if !w.script.WrittenOut {
				w.holds(name, item)
			}
			continue
		}
		w.holds(name, item)
		if known = w.script.WrittenOut; !known {
			break
		}
		w.place = start
		read()
	}
	if !known {
		w.sometimes(func() { w.round(read) })
	}
}

func (w *walker) sometimes(read func()) {
	before := w.given
	read()
	w.given = before.Either(w.effort, before, w.given)
}

type readCall struct {
	names []string
	array string
	until string
	most  int
}

func followedRead(args []string) (readCall, bool) {
	call := readCall{until: "\n", most: -1}
	for i := 0; i < len(args); i++ {
		letters, option := strings.CutPrefix(args[i], "-")
		if !option || letters == "" {
			call.names = args[i:]
			break
		}
		if letters == "-" {
			call.names = args[i+1:]
			break
		}
		letters = strings.TrimLeft(letters, readsPlain)
		if letters == "" {
			continue
		}
		letter, value := letters[0], letters[1:]
		if value == "" && i+1 < len(args) {
			i++
			value = args[i]
		}
		if !call.takes(letter, value) {
			return readCall{}, false
		}
	}
	return call, true
}

func (c *readCall) takes(letter byte, value string) bool {
	switch letter {
	case 'a':
		c.array = value
	case 'd':
		c.until = "\x00"
		if value != "" {
			c.until = value[:1]
		}
		return !domain.Unread(value)
	case 'n':
		most, err := strconv.Atoi(value)
		c.most = most
		return err == nil && most > 0
	case 'u':
		return value == "0"
	case 'p', 't':
	default:
		return false
	}
	return true
}

func (w *walker) readGiven(args []string) {
	call, followed := followedRead(args)
	if !followed {
		return
	}
	line, known := w.lines.next(call.until, call.most)
	if !known {
		return
	}
	if len(call.names) == 0 && call.array == "" {
		w.keeps(unnamedRead, line)
		return
	}
	separators := usualSeparators
	if own := w.way(fieldSeparators); len(own) == 1 && !domain.Unread(own[0]) {
		separators = own[0]
	}
	blanks := strings.Map(func(r rune) rune {
		if strings.ContainsRune(usualSeparators, r) {
			return r
		}
		return -1
	}, separators)
	line = strings.Trim(line, blanks)
	if call.array != "" {
		w.holds(call.array, strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(separators, r) })...)
		return
	}
	for i, name := range call.names {
		value := line
		if at := strings.IndexAny(line, separators); at >= 0 && i+1 < len(call.names) {
			value, line = line[:at], strings.TrimLeft(line[at+1:], blanks)
		} else {
			line = ""
		}
		w.holds(name, value)
	}
}

func linesIn(input domain.Origin) unreadLines {
	return unreadLines{rest: strings.TrimSuffix(input.Text, "\n") + "\n", known: input.Text != ""}
}

func (l *unreadLines) next(until string, most int) (string, bool) {
	if !l.known || l.rest == "" {
		return "", false
	}
	line, rest, _ := strings.Cut(l.rest, until)
	if letters := []rune(line); most > 0 && most <= len(letters) {
		line = string(letters[:most])
		rest = l.rest[len(line):]
	}
	l.rest = rest
	return strings.TrimSuffix(line, "\n"), true
}

func (w *walker) eachLine(read func()) {
	for start := w.lines; ; start = w.lines {
		read()
		if !w.script.WrittenOut || w.lines.rest == "" || len(w.lines.rest) >= len(start.rest) {
			return
		}
	}
}

func (w *walker) setsArguments(words []string) {
	args := words[1:]
	if len(args) == 0 || args[0] != "--" && strings.IndexByte("-+", (args[0] + "-")[0]) >= 0 {
		return
	}
	if args[0] == "--" {
		args = args[1:]
	}
	w.holds(domain.PositionalValues, args...)
}

func (w *walker) shifts(words []string) {
	count := 1
	if len(words) > 1 {
		given, err := strconv.Atoi(words[1])
		if err != nil {
			w.forgets(domain.PositionalValues)
			return
		}
		count = given
	}
	if values := w.way(domain.PositionalValues); len(values) >= count && count >= 0 {
		w.given = w.given.With(domain.PositionalValues, values[count:])
	}
}
