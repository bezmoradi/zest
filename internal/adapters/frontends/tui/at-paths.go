package tui

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	pieceAtNameCost     = 1
	pieceInsideNameCost = 3
)

type projectPath struct {
	path   string
	folded string
}

type looseMatch struct {
	path string
	cost int
}

func foldCase(s string) string {
	return strings.Map(unicode.ToLower, s)
}

func withFolders(files []string) []projectPath {
	paths := make([]projectPath, 0, len(files))
	listed := map[string]bool{}
	for _, f := range files {
		for i, r := range f {
			if r != '/' || listed[f[:i+1]] {
				continue
			}
			listed[f[:i+1]] = true
			paths = append(paths, projectPath{path: f[:i+1], folded: foldCase(f[:i+1])})
		}
		paths = append(paths, projectPath{path: f, folded: foldCase(f)})
	}
	return paths
}

func pathsFor(paths []projectPath, token string) []string {
	typed := foldCase(agentdomain.MentionTyped(token))
	letters := []rune(typed)
	var first, rest []string
	var loose []looseMatch
	for _, p := range paths {
		isFolder := strings.HasSuffix(p.path, "/")
		switch {
		case isFolder && agentdomain.Mention(p.path) == token:
		case strings.HasPrefix(p.folded, typed):
			first = append(first, p.path)
		case strings.Contains(p.folded, typed):
			rest = append(rest, p.path)
		case inOrder(p.folded, letters):
			loose = append(loose, looseMatch{path: p.path, cost: looseCost([]rune(p.folded), letters)})
		}
	}
	exact := append(first, rest...)
	if len(exact) == 1 && agentdomain.Mention(exact[0]) == token {
		return nil
	}
	slices.SortStableFunc(loose, func(a, b looseMatch) int {
		return cmp.Or(cmp.Compare(a.cost, b.cost), cmp.Compare(len(a.path), len(b.path)))
	})
	for _, l := range loose {
		exact = append(exact, l.path)
	}
	return exact
}

func inOrder(path string, letters []rune) bool {
	next := 0
	for _, r := range path {
		if next < len(letters) && r == letters[next] {
			next++
		}
	}
	return next == len(letters)
}

func looseCost(path, letters []rune) int {
	const unreachable = 1 << 30
	before := make([]int, len(path))
	for n, letter := range letters {
		now := make([]int, len(path))
		cheapestEarlier := unreachable
		if n == 0 {
			cheapestEarlier = 0
		}
		for i, r := range path {
			now[i] = unreachable
			if r == letter {
				now[i] = cheapestEarlier + pieceCost(path, i)
				if n > 0 && i > 0 {
					now[i] = min(now[i], before[i-1])
				}
			}
			if n > 0 {
				cheapestEarlier = min(cheapestEarlier, before[i])
			}
		}
		before = now
	}
	return slices.Min(before)
}

func pieceCost(path []rune, at int) int {
	if at == 0 || !unicode.IsLetter(path[at-1]) && !unicode.IsDigit(path[at-1]) {
		return pieceAtNameCost
	}
	return pieceInsideNameCost
}

func completedMention(path string) string {
	mention := agentdomain.Mention(path)
	if strings.HasSuffix(mention, "/") {
		return mention
	}
	return mention + " "
}
