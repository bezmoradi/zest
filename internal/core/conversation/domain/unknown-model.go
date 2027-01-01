package domain

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	AssumedWindow    = 200_000
	cautiousWindow   = 32_768
	CautiousTrigger  = cautiousWindow / 4 * 3
	modelListStays   = 30 * time.Second
	dearestTokenUSD  = 0.01
	dearestAnswerUSD = 1_000_000

	longestModelName = 60
	unpricedStrength = "Price not available, so its cost is an estimate"
)

type ModelChoice struct {
	ID       string
	Name     string
	Strength string
	Plain    string
	Unpriced bool
	Free     bool
	Tools    ToolUse
}

type ToolUse int

const (
	ToolsNotSaid ToolUse = iota
	ToolsListed
	ToolsMissing
)

func (u ToolUse) Usable() bool {
	return u != ToolsMissing
}

func FreeModel(input, output int64) bool {
	return input == 0 && output == 0
}

func BelievableTokenPrice(usd, tokens float64) bool {
	return usd >= 0 && usd <= tokens*dearestTokenUSD
}

func BelievableAnswerCost(usd float64) bool {
	return usd >= 0 && usd <= dearestAnswerUSD
}

func ModelListFresh(readAt, now time.Time) bool {
	return now.Sub(readAt) < modelListStays
}

func WindowOf(known, listed int64) int64 {
	return cmp.Or(max(known, 0), max(listed, 0), AssumedWindow)
}

func CompactWithin(asked int, window int64) int64 {
	return min(int64(asked), window/4*3)
}

func UnknownSize(model, key string, compactsAt int64) string {
	if compactsAt == 0 {
		return fmt.Sprintf("Zest doesn't know the context size of %s, so it can't tell when the conversation is full; set %s to the size in tokens", model, key)
	}
	return fmt.Sprintf("Zest doesn't know the context size of %s, so it compacts the conversation at about %s tokens; set %s to the size in tokens", model, GroupDigits(compactsAt), key)
}

func MiddlePriced[M any](models map[string]M, price func(M) int64) (middle M, any bool) {
	if len(models) == 0 {
		return middle, false
	}
	ids := slices.SortedFunc(maps.Keys(models), func(a, b string) int {
		return cmp.Or(cmp.Compare(price(models[a]), price(models[b])), strings.Compare(a, b))
	})
	return models[ids[len(ids)/2]], true
}

func OfferedModels(own, listed []ModelChoice) []ModelChoice {
	offered := slices.Clone(own)
	ids, names := map[string]bool{}, map[string]bool{}
	for _, m := range own {
		ids[m.ID], names[m.Name] = true, true
	}
	plain, free := maps.Clone(ids), map[string]bool{}
	for _, m := range listed {
		plain[m.ID], free[m.ID] = true, m.Free
	}
	for i, m := range offered {
		offered[i].Free = free[m.ID]
	}
	var added []ModelChoice
	for _, m := range listed {
		if ids[m.ID] || !m.Tools.Usable() || m.Plain != "" && m.Plain != m.ID && plain[m.Plain] || ModelProblem(m.ID) != "" {
			continue
		}
		if m.Name = shownModelName(m.Name); m.Name == "" || names[m.Name] {
			m.Name = shownModelName(m.ID)
		}
		if m.Unpriced {
			m.Strength = unpricedStrength
		}
		ids[m.ID], names[m.Name] = true, true
		added = append(added, m)
	}
	slices.SortStableFunc(added, func(a, b ModelChoice) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return append(offered, added...)
}

func shownModelName(name string) string {
	printable := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, name)
	shown := []rune(strings.Join(strings.Fields(printable), " "))
	if len(shown) > longestModelName {
		return string(shown[:longestModelName-1]) + "…"
	}
	return string(shown)
}
