package gitdir

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	patchReadLimit = 8 << 20
	sectionStart   = "diff --git "
	hunkStart      = "@@ "
	binarySection  = "\nBinary files "
	typeChanged    = "T"
	rawFields      = 5
)

var notTextAbove = fmt.Sprintf("core.bigFileThreshold=%dm", domain.DiffedFileMiB)

var patchOptions = []string{"-p", "--no-renames", "--no-color", "--no-ext-diff", "--no-textconv"}

func (r *Repo) Diff(ctx context.Context, from, to, path string) (diff string, err error) {
	release, err := r.hold(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	defer func() { err = onlyTooLong(err) }()
	ctx, cancel := withLimit(ctx, domain.SnapshotTimeLimit)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return "", err
	}
	fromTree, err := treeOf(from)
	if err != nil {
		return "", err
	}
	toTree, err := treeOf(to)
	if err != nil {
		return "", err
	}
	args := slices.Concat([]string{"diff-tree", "-r"}, patchOptions, []string{fromTree, toTree})
	if path != "" {
		args = append(args, "--", path)
	}
	out, err := g.run(ctx, nil, args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (r *Repo) FileDiffs(ctx context.Context, from, to string) (diffs []domain.FileDiff, err error) {
	release, err := r.hold(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	defer func() { err = onlyTooLong(err) }()
	ctx, cancel := withLimit(ctx, domain.SnapshotTimeLimit)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return nil, err
	}
	older, err := r.layoutOf(ctx, g, from)
	if err != nil {
		return nil, err
	}
	newer, err := r.layoutOf(ctx, g, to)
	if err != nil {
		return nil, err
	}
	changes, err := r.diff(ctx, g, older, newer)
	if err != nil || len(changes) == 0 {
		return nil, err
	}
	lines, err := linesBetween(ctx, g, older.tree, newer.tree)
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		c := changes[name]
		d := domain.FileDiff{
			Path:   name,
			Change: c.how(),
			Before: domain.FileState{Mode: unixMode(older.modes.of(name)), Link: c.oldMode == linkEntry},
			After:  domain.FileState{Mode: unixMode(newer.modes.of(name)), Link: c.newMode == linkEntry},
		}
		section, listed := lines[name]
		switch {
		case c.oldMode == unread || c.newMode == unread || c.newMode == closed:
			d.NoLines = domain.NotRead
		case c.onlyMode():
			d.NoLines = domain.NoLinesChanged
		case !listed:
			d.NoLines = domain.PastTheLimit
		default:
			d.Lines, d.NoLines = section.text, section.none
		}
		diffs = append(diffs, d)
	}
	return diffs, nil
}

type fileLines struct {
	text string
	none domain.NoLines
}

func linesBetween(ctx context.Context, g *git, from, to string) (map[string]fileLines, error) {
	names, err := g.run(ctx, nil, "diff-tree", "-r", "-z", "--no-renames", "--raw", from, to)
	if err != nil {
		return nil, err
	}
	patch, cut, err := g.runUpTo(ctx, patchReadLimit, slices.Concat([]string{"-c", notTextAbove, "diff-tree", "-r"}, patchOptions, []string{from, to})...)
	if err != nil {
		return nil, err
	}
	if cut {
		patch = patch[:bytes.LastIndexByte(patch, '\n')+1]
	}
	sections := splitSections(string(patch))
	fields := strings.Split(string(names), "\x00")
	lines, room := map[string]fileLines{}, domain.DiffRoom{}
	for i := 0; i+1 < len(fields) && len(sections) > 0; i += 2 {
		meta := strings.Fields(fields[i])
		if len(meta) < rawFields {
			return nil, fmt.Errorf("git diff-tree printed a line Zest can't read: %q", fields[i])
		}
		count := 1
		if meta[rawFields-1] == typeChanged {
			count = 2
		}
		count = min(count, len(sections))
		shown := linesOf(sections[:count])
		if sections = sections[count:]; cut && len(sections) == 0 {
			shown.none = domain.PastTheLimit
		}
		var whole bool
		if shown.text, whole = room.Keep(shown.text); !whole {
			shown.none = domain.PastTheLimit
		}
		lines[fields[i+1]] = shown
	}
	return lines, nil
}

func splitSections(patch string) []string {
	var sections []string
	for patch != "" {
		end := strings.Index(patch, "\n"+sectionStart)
		if end < 0 {
			return append(sections, patch)
		}
		sections = append(sections, patch[:end+1])
		patch = patch[end+1:]
	}
	return sections
}

func linesOf(sections []string) fileLines {
	var text strings.Builder
	for _, section := range sections {
		header, hunks, found := strings.Cut(section, "\n"+hunkStart)
		if found {
			text.WriteString(hunkStart + hunks)
		} else if strings.Contains(header, binarySection) {
			return fileLines{none: domain.NotText}
		}
	}
	if text.Len() == 0 {
		return fileLines{none: domain.NoLinesChanged}
	}
	return fileLines{text: text.String()}
}
