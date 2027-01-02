package services

import (
	"cmp"
	"slices"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/instructions/ports"
)

type kind struct {
	many string
	most int
}

var (
	skillKind = kind{many: "skills", most: domain.MaxSkills}
	agentKind = kind{many: "agents", most: domain.MaxAgents}
)

type listed interface {
	Listing() domain.Listing
}

type places interface {
	SameFolder(a, b string) bool
}

func onePlace(src places, home, project string, folderIn func(base string) string) bool {
	return home != "" && (src.SameFolder(home, project) || src.SameFolder(folderIn(home), folderIn(project)))
}

func merge[T listed](k kind, user, project []T) (all []T, shadowing map[string]bool, notices []string) {
	shadowing = map[string]bool{}
	all = slices.Clone(user)
	at := map[string]int{}
	for i, item := range user {
		at[item.Listing().Name] = i
	}
	for _, item := range project {
		l := item.Listing()
		i, taken := at[l.Name]
		if !taken {
			all = append(all, item)
			continue
		}
		shadowing[l.Name] = true
		notices = append(notices, Notice("%s: two %s have this name: Zest uses yours in %s and ignores the project's in %s", l.Name, k.many, all[i].Listing().Found, l.Found))
	}
	slices.SortFunc(all, func(a, b T) int {
		x, y := a.Listing(), b.Listing()
		return cmp.Or(cmp.Compare(x.Scope, y.Scope), cmp.Compare(x.Name, y.Name))
	})
	if len(all) > k.most {
		notices = append(notices, Notice("found %d %s, more than the %d Zest lists, so it lists your own first and leaves the rest out", len(all), k.many, k.most))
		all = all[:k.most]
	}
	slices.SortFunc(all, func(a, b T) int { return cmp.Compare(a.Listing().Name, b.Listing().Name) })
	return all, shadowing, notices
}

func firstOfEach[T listed](k kind, dir string, items []T) ([]T, []string) {
	seen := map[string]string{}
	var kept []T
	var notices []string
	for _, item := range items {
		l := item.Listing()
		if first, dup := seen[l.Name]; dup {
			notices = append(notices, Notice("%s: two %s in %s have this name: Zest uses the one in %s and ignores the one in %s", l.Name, k.many, dir, first, l.Found))
			continue
		}
		seen[l.Name] = l.Found
		kept = append(kept, item)
	}
	return kept, notices
}

func checkedText(rules ports.FileRules, scope domain.SkillScope, c domain.Content, paths ...string) (domain.Content, error) {
	if scope == domain.ScopeProject {
		if err := refusal(rules, append(paths, c.Real)...); err != nil {
			return domain.Content{}, err
		}
	}
	return domain.TextContent(c)
}
