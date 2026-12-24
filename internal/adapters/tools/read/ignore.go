package read

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	ignoreFile = ".gitignore"
	anyDepth   = "**"

	patternChars   = `*?[\`
	comparedByByte = `[?\`
	readAsWritten  = `[\`
	lettersPerTest = 8
)

type ignoreRule struct {
	parts    []string
	negated  bool
	dirOnly  bool
	anywhere bool
	cost     int
}

type ignoreFrame struct {
	dir    string
	rules  []ignoreRule
	named  map[string]latestRule
	ending map[string]latestRule
	others []int
	fold   bool
	parent *ignoreFrame
}

type latestRule struct {
	forAny, forFolder int
}

func parseIgnore(data []byte, fold bool) []ignoreRule {
	var rules []ignoreRule
	data = bytes.TrimPrefix(data, []byte(execution.ByteOrderMark))
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if rule, ok := parseIgnoreLine(string(bytes.TrimSuffix(line, []byte{'\r'})), fold); ok {
			rules = append(rules, rule)
		}
	}
	return rules
}

func parseIgnoreLine(line string, fold bool) (ignoreRule, bool) {
	line = trimIgnoreSpaces(line)
	if line == "" || line[0] == '#' {
		return ignoreRule{}, false
	}
	var out ignoreRule
	if line[0] == '!' {
		out.negated = true
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		out.dirOnly = true
		line = strings.TrimRight(line, "/")
	}
	if line == "" {
		return ignoreRule{}, false
	}
	out.anywhere = !strings.Contains(line, "/")
	out.parts = strings.Split(strings.TrimPrefix(line, "/"), "/")
	for i, part := range out.parts {
		if part != anyDepth || out.anywhere {
			out.parts[i] = oneStar(part)
		}
		if fold {
			out.parts[i] = foldedPart(out.parts[i])
		}
	}
	out.cost = 1 + len(line)/lettersPerTest
	return out, true
}

func foldedPart(part string) string {
	if strings.ContainsAny(part, readAsWritten) {
		return part
	}
	return asciiLower(part)
}

func asciiLower(text string) string {
	return strings.Map(func(r rune) rune {
		if r > unicode.MaxASCII {
			return r
		}
		return unicode.ToLower(r)
	}, text)
}

func oneStar(part string) string {
	for strings.Contains(part, anyDepth) {
		part = strings.ReplaceAll(part, anyDepth, "*")
	}
	return part
}

func trimIgnoreSpaces(line string) string {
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

func (f *ignoreFrame) with(dir string, data []byte, fold bool) *ignoreFrame {
	rules := parseIgnore(data, fold)
	if len(rules) == 0 {
		return f
	}
	out := &ignoreFrame{dir: dir, rules: rules, fold: fold, parent: f, named: map[string]latestRule{}, ending: map[string]latestRule{}}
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

func (l latestRule) or(i int, dirOnly bool) latestRule {
	l.forFolder = i + 1
	if !dirOnly {
		l.forAny = i + 1
	}
	return l
}

func (l latestRule) of(dir bool) int {
	if dir {
		return l.forFolder
	}
	return l.forAny
}

func (f *ignoreFrame) ignored(rel string, dir bool) bool {
	ignored, _ := f.judge(rel, dir)
	return ignored
}

func (f *ignoreFrame) judge(rel string, dir bool) (ignored bool, tests int) {
	for frame := f; frame != nil; frame = frame.parent {
		inner, ok := insideIgnoreDir(frame.dir, rel)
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

func (f *ignoreFrame) lastMatch(rel string, dir bool) (last, tests int) {
	if f.fold {
		rel = asciiLower(rel)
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
			if rule.parts[0] != anyDepth && !globSegment(rule.parts[0], parts[0], f.fold) {
				continue
			}
			tests += rule.cost * len(parts)
		}
		if rule.matches(name, parts, dir, f.fold) {
			return i + 1, tests
		}
	}
	return last, tests
}

func insideIgnoreDir(dir, rel string) (string, bool) {
	if dir == "." {
		return rel, true
	}
	inner, ok := strings.CutPrefix(rel, dir+"/")
	return inner, ok
}

func (r ignoreRule) matches(name string, parts []string, dir, fold bool) bool {
	if r.dirOnly && !dir {
		return false
	}
	if r.anywhere {
		return globSegment(r.parts[0], name, fold)
	}
	return globParts(r.parts, parts, fold)
}

func globParts(pattern, parts []string, fold bool) bool {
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
				next[j+1] = reach[j] && globSegment(part, name, fold)
			}
		}
		reach = next
	}
	return reach[len(parts)]
}

func globSegment(pattern, name string, fold bool) bool {
	if strings.ContainsAny(pattern, comparedByByte) {
		return permission.MatchGitGlob(pattern, name, fold)
	}
	matched, err := path.Match(pattern, name)
	return err == nil && matched
}

func readIgnore(root *os.Root, name string) ([]byte, bool) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, !errors.Is(err, fs.ErrNotExist)
	}
	if !info.Mode().IsRegular() {
		return nil, false
	}
	data, skip := load(root, name, false)
	return data, skip != notSkipped
}
