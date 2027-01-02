package read

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
)

const (
	maxIgnoreFileBytes = 1 << 20
	excludesFile       = "info/exclude"
	indexFile          = "index"
)

func UserExcludes(home, configHome string) string {
	switch {
	case filepath.IsAbs(configHome):
		return filepath.Join(configHome, "git", "ignore")
	case filepath.IsAbs(home):
		return filepath.Join(home, ".config", "git", "ignore")
	}
	return ""
}

func excludeFiles(userExcludes, top string) ([]string, error) {
	var files []string
	if userExcludes != "" {
		files = append(files, userExcludes)
	}
	folder, err := sharedGitFolder(top)
	if err != nil {
		return files, err
	}
	return append(files, filepath.Join(folder, excludesFile)), nil
}

func failures(err error) []error {
	if err == nil {
		return nil
	}
	return []error{err}
}

func GitIndex(top string) (string, error) {
	folder, err := ownGitFolder(top)
	if err != nil {
		return "", fmt.Errorf("finding the repository's index: %w", err)
	}
	return filepath.Join(folder, indexFile), nil
}

func GitExcludes(userExcludes, root string) ([]byte, error) {
	rules, failed := rulesAt(userExcludes, root)
	if len(failed) > 0 {
		return nil, fmt.Errorf("reading what git ignores: %w", errors.Join(failed...))
	}
	return rules, nil
}

func rulesAt(userExcludes, root string) (rules []byte, failed []error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, []error{err}
	}
	top, found, err := contain.RepositoryTop(real)
	if err != nil || !found {
		return nil, failures(err)
	}
	below, err := filepath.Rel(top, real)
	if err != nil {
		return nil, []error{err}
	}
	files, err := excludeFiles(userExcludes, top)
	if err != nil {
		failed = append(failed, fmt.Errorf("finding the repository's info/exclude: %w", err))
	}
	var judged *ignoreFrame
	read := func(dir, rest, file string) {
		data, err := ignoreFileText(file)
		if err != nil {
			failed = append(failed, err)
			return
		}
		judged = judged.with(dir, data, false)
		rules = append(rules, rulesBelow(data, rest)...)
	}
	rest := filepath.ToSlash(below)
	for _, file := range files {
		read(".", rest, file)
	}
	for dir := "."; rest != "."; {
		read(dir, rest, filepath.Join(top, filepath.FromSlash(dir), ignoreFile))
		next, after, _ := strings.Cut(rest, "/")
		dir, rest = path.Join(dir, next), path.Clean(after)
		if judged.ignored(dir, true) {
			return nil, failed
		}
	}
	return rules, failed
}

func rulesBelow(data []byte, folder string) []byte {
	if folder == "." {
		if data = bytes.TrimPrefix(data, []byte(execution.ByteOrderMark)); len(data) > 0 {
			data = append(data, '\n')
		}
		return data
	}
	var out []byte
	for _, rule := range parseIgnore(data, false) {
		for _, line := range rule.below(folder) {
			out = append(append(out, line...), '\n')
		}
	}
	return out
}

func (r ignoreRule) below(folder string) []string {
	if r.anywhere {
		return []string{r.line("", r.parts)}
	}
	folder += "/"
	if start, inside := strings.CutPrefix(r.start, folder); inside {
		return []string{r.line("/"+start, r.parts)}
	}
	rest, reached := strings.CutPrefix(folder, r.start)
	if !reached {
		return nil
	}
	left := [][]string{r.parts}
	if rest != "" {
		for name := range strings.SplitSeq(strings.TrimSuffix(rest, "/"), "/") {
			left = partsAfter(left, name)
		}
	}
	lines := make([]string, 0, len(left))
	for _, parts := range left {
		lines = append(lines, r.line("/", parts))
	}
	return lines
}

func (r ignoreRule) line(start string, parts []string) string {
	line := start + strings.Join(parts, "/")
	if r.negated {
		line = "!" + line
	}
	if r.dirOnly {
		line += "/"
	}
	return line
}

func partsAfter(before [][]string, name string) [][]string {
	var after [][]string
	add := func(parts []string) {
		if len(parts) > 0 && !slices.ContainsFunc(after, func(known []string) bool { return len(known) == len(parts) }) {
			after = append(after, parts)
		}
	}
	for _, parts := range before {
		for parts[0] == anyDepth {
			add(parts)
			if len(parts) == 1 {
				break
			}
			parts = parts[1:]
		}
		if parts[0] != anyDepth && globSegment(parts[0], name, false) {
			add(parts[1:])
		}
	}
	return after
}

func ignoreFileText(file string) ([]byte, error) {
	info, err := os.Lstat(file)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if filepath.Base(file) == ignoreFile {
			return nil, nil
		}
		info, err = os.Stat(file)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR), err == nil && info.IsDir():
		return nil, nil
	case err != nil:
		return nil, err
	case !info.Mode().IsRegular(), info.Size() > maxIgnoreFileBytes:
		return nil, fmt.Errorf("%s isn't a file Zest reads whole", file)
	}
	return os.ReadFile(file)
}
