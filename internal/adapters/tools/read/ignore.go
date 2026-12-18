package read

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

const (
	ignoreFile = ".gitignore"
	anyDepth   = "**"
)

type ignoreRule struct {
	parts    []string
	negated  bool
	dirOnly  bool
	anywhere bool
}

type ignoreFrame struct {
	dir    string
	rules  []ignoreRule
	parent *ignoreFrame
}

func parseIgnore(data []byte) []ignoreRule {
	var rules []ignoreRule
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if rule, ok := parseIgnoreLine(string(bytes.TrimSuffix(line, []byte{'\r'}))); ok {
			rules = append(rules, rule)
		}
	}
	return rules
}

func parseIgnoreLine(line string) (ignoreRule, bool) {
	line = trimIgnoreSpaces(line)
	if line == "" || line[0] == '#' {
		return ignoreRule{}, false
	}
	var rule ignoreRule
	if line[0] == '!' {
		rule.negated = true
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		rule.dirOnly = true
		line = strings.TrimRight(line, "/")
	}
	if line == "" {
		return ignoreRule{}, false
	}
	rule.anywhere = !strings.Contains(line, "/")
	rule.parts = strings.Split(strings.TrimPrefix(line, "/"), "/")
	return rule, true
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

func (f *ignoreFrame) with(dir string, data []byte) *ignoreFrame {
	rules := parseIgnore(data)
	if len(rules) == 0 {
		return f
	}
	return &ignoreFrame{dir: dir, rules: rules, parent: f}
}

func (f *ignoreFrame) ignored(rel string, dir bool) bool {
	var frames []*ignoreFrame
	for frame := f; frame != nil; frame = frame.parent {
		frames = append(frames, frame)
	}
	ignored := false
	for _, frame := range slices.Backward(frames) {
		inner, ok := insideIgnoreDir(frame.dir, rel)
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

func insideIgnoreDir(dir, rel string) (string, bool) {
	if dir == "." {
		return rel, true
	}
	inner, ok := strings.CutPrefix(rel, dir+"/")
	return inner, ok
}

func (r ignoreRule) matches(rel string, dir bool) bool {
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
