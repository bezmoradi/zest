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
)

type rule struct {
	parts    []string
	negated  bool
	dirOnly  bool
	anywhere bool
}

type Frame struct {
	dir    string
	rules  []rule
	parent *Frame
}

func parse(data []byte) []rule {
	var rules []rule
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if rule, ok := parseLine(string(bytes.TrimSuffix(line, []byte{'\r'}))); ok {
			rules = append(rules, rule)
		}
	}
	return rules
}

func parseLine(line string) (rule, bool) {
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
	out.anywhere = !strings.Contains(line, "/")
	out.parts = strings.Split(strings.TrimPrefix(line, "/"), "/")
	return out, true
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
	rules := parse(data)
	if len(rules) == 0 {
		return f
	}
	return &Frame{dir: dir, rules: rules, parent: f}
}

func (f *Frame) Ignored(rel string, dir bool) bool {
	var frames []*Frame
	for frame := f; frame != nil; frame = frame.parent {
		frames = append(frames, frame)
	}
	ignored := false
	for _, frame := range slices.Backward(frames) {
		inner, ok := insideDir(frame.dir, rel)
		if !ok {
			continue
		}
		for _, rule := range frame.rules {
			if rule.matches(inner, dir) {
				ignored = !rule.negated
			}
		}
	}
	return ignored
}

func insideDir(dir, rel string) (string, bool) {
	if dir == "." {
		return rel, true
	}
	inner, ok := strings.CutPrefix(rel, dir+"/")
	return inner, ok
}

func (r rule) matches(rel string, dir bool) bool {
	if r.dirOnly && !dir {
		return false
	}
	if r.anywhere {
		return globSegment(r.parts[0], path.Base(rel))
	}
	return globParts(r.parts, strings.Split(rel, "/"))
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
	pattern = strings.ReplaceAll(pattern, anyDepth, "*")
	pattern = strings.ReplaceAll(pattern, "[!", "[^")
	matched, err := path.Match(pattern, name)
	return err == nil && matched
}
