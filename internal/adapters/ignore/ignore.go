package ignore

import (
	"bytes"
	"path"
	"slices"
	"strings"
)

const (
	File     = ".gitignore"
	anyDepth = "**"

	patternChars   = `*?[\`
	lettersPerTest = 8
)

type rule struct {
	parts    []string
	negated  bool
	dirOnly  bool
	anywhere bool
	cost     int
}

type Frame struct {
	dir    string
	rules  []rule
	named  map[string]latest
	ending map[string]latest
	others []int
	fold   bool
	parent *Frame
}

type latest struct {
	forAny, forFolder int
}

func parse(data []byte, fold bool) []rule {
	var rules []rule
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if rule, ok := parseLine(string(bytes.TrimSuffix(line, []byte{'\r'})), fold); ok {
			rules = append(rules, rule)
		}
	}
	return rules
}

func parseLine(line string, fold bool) (rule, bool) {
	line = trimSpaces(line)
	if line == "" || line[0] == '#' {
		return rule{}, false
	}
	var out rule
	if line[0] == '!' {
		out.negated = true
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		out.dirOnly = true
		line = strings.TrimRight(line, "/")
	}
	if line == "" {
		return rule{}, false
	}
	if fold {
		line = strings.ToLower(line)
	}
	out.anywhere = !strings.Contains(line, "/")
	out.parts = strings.Split(strings.TrimPrefix(line, "/"), "/")
	for i, part := range out.parts {
		if part != anyDepth || out.anywhere {
			out.parts[i] = strings.ReplaceAll(oneStar(part), "[!", "[^")
		}
	}
	out.cost = 1 + len(line)/lettersPerTest
	return out, true
}

func oneStar(part string) string {
	for strings.Contains(part, anyDepth) {
		part = strings.ReplaceAll(part, anyDepth, "*")
	}
	return part
}

func trimSpaces(line string) string {
	end := len(line)
	for end > 0 && line[end-1] == ' ' && !escapedAt(line, end-1) {
		end--
	}
	return line[:end]
}

func escapedAt(line string, i int) bool {
	slashes := 0
	for j := i - 1; j >= 0 && line[j] == '\\'; j-- {
		slashes++
	}
	return slashes%2 == 1
}

func (f *Frame) With(dir string, data []byte) *Frame {
	return f.with(dir, data, false)
}

func (f *Frame) with(dir string, data []byte, fold bool) *Frame {
	rules := parse(data, fold)
	if len(rules) == 0 {
		return f
	}
	out := &Frame{dir: dir, rules: rules, fold: fold, parent: f, named: map[string]latest{}, ending: map[string]latest{}}
	for i, rule := range rules {
		text := rule.parts[0]
		switch end, starred := strings.CutPrefix(text, "*"); {
		case !rule.anywhere:
			out.others = append(out.others, i)
		case !strings.ContainsAny(text, patternChars):
			out.named[text] = out.named[text].or(i, rule.dirOnly)
		case starred && strings.HasPrefix(end, ".") && !strings.ContainsAny(end, patternChars):
			out.ending[end] = out.ending[end].or(i, rule.dirOnly)
		default:
			out.others = append(out.others, i)
		}
	}
	return out
}

func (l latest) or(i int, dirOnly bool) latest {
	l.forFolder = i + 1
	if !dirOnly {
		l.forAny = i + 1
	}
	return l
}

func (l latest) of(dir bool) int {
	if dir {
		return l.forFolder
	}
	return l.forAny
}

func (f *Frame) Ignored(rel string, dir bool) bool {
	ignored, _ := f.judge(rel, dir)
	return ignored
}

func (f *Frame) judge(rel string, dir bool) (ignored bool, tests int) {
	for frame := f; frame != nil; frame = frame.parent {
		inner, ok := insideDir(frame.dir, rel)
		if !ok {
			continue
		}
		last, cost := frame.lastMatch(inner, dir)
		tests += cost
		if last > 0 {
			return !frame.rules[last-1].negated, tests
		}
	}
	return false, tests
}

func (f *Frame) lastMatch(rel string, dir bool) (last, tests int) {
	if f.fold {
		rel = strings.ToLower(rel)
	}
	name := path.Base(rel)
	last = f.named[name].of(dir)
	for i := range len(name) {
		if name[i] == '.' {
			tests++
			last = max(last, f.ending[name[i:]].of(dir))
		}
	}
	parts := strings.Split(rel, "/")
	tests += len(parts)
	for _, i := range slices.Backward(f.others) {
		if i < last {
			break
		}
		rule := f.rules[i]
		tests += rule.cost
		if !rule.anywhere {
			if rule.parts[0] != anyDepth && !globSegment(rule.parts[0], parts[0]) {
				continue
			}
			tests += rule.cost * len(parts)
		}
		if rule.matches(name, parts, dir) {
			return i + 1, tests
		}
	}
	return last, tests
}

func insideDir(dir, rel string) (string, bool) {
	if dir == "." {
		return rel, true
	}
	inner, ok := strings.CutPrefix(rel, dir+"/")
	return inner, ok
}

func (r rule) matches(name string, parts []string, dir bool) bool {
	if r.dirOnly && !dir {
		return false
	}
	if r.anywhere {
		return globSegment(r.parts[0], name)
	}
	return globParts(r.parts, parts)
}

func globParts(pattern, parts []string) bool {
	reach := make([]bool, len(parts)+1)
	reach[0] = true
	for i, part := range pattern {
		next := make([]bool, len(parts)+1)
		if part == anyDepth {
			if i == len(pattern)-1 {
				return slices.Contains(reach[:len(parts)], true)
			}
			first := slices.Index(reach, true)
			if first < 0 {
				return false
			}
			for j := first; j <= len(parts); j++ {
				next[j] = true
			}
		} else {
			for j, name := range parts {
				next[j+1] = reach[j] && globSegment(part, name)
			}
		}
		reach = next
	}
	return reach[len(parts)]
}

func globSegment(pattern, name string) bool {
	matched, err := path.Match(pattern, name)
	return err == nil && matched
}
