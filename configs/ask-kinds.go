package configs

import (
	"context"
	"fmt"
	"slices"

	"github.com/pelletier/go-toml/v2"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const AskKindsKey = "permissions.autopilot_asks"

type AskKindsChange struct {
	Path  string
	Wrote bool
}

func AskKind(name string) (asks.Kind, error) {
	kind, known := asks.Named(name)
	if !known {
		return asks.Kind{}, &ValueError{Problem: asks.Unknown(name) + "; nothing was written"}
	}
	return kind, nil
}

func SetAskKinds(ctx context.Context, src Sources, change func(inForce asks.Set) asks.Set) (AskKindsChange, error) {
	done, err := editWith(ctx, src, AskKindsKey, func(f userFile) (*string, any, error) {
		user, _, err := f.user()
		if err != nil {
			return nil, nil, err
		}
		before := user.AskKinds()
		after := change(before)
		if slices.Equal(after, before) {
			if src.Writing != nil {
				was := user
				otherwise := kindsOtherwise(before, change)
				was.AutopilotAsks = &otherwise
				src.Writing(was, user)(true)
			}
			return nil, nil, errUnchanged
		}
		literal, want := askKindsValue(after)
		return &literal, want, nil
	})
	return AskKindsChange{Path: done.Path, Wrote: done.Wrote}, err
}

func kindsOtherwise(held asks.Set, change func(inForce asks.Set) asks.Set) asks.Set {
	on, kept := change(asks.Set{}), change(asks.All())
	otherwise := asks.Set{}
	for _, kind := range asks.All() {
		if !kept.Has(kind) || held.Has(kind) && !on.Has(kind) {
			otherwise = otherwise.With(kind)
		}
	}
	return otherwise
}

func askKindsValue(kinds asks.Set) (literal string, value []any) {
	value = make([]any, len(kinds))
	for i, name := range kinds.Names() {
		value[i] = name
	}
	return quotedArray(kinds.Names()), value
}

func parseAskKinds(text string) (literal string, value any, err error) {
	var doc map[string]any
	if toml.Unmarshal([]byte(inlineLead+text), &doc) != nil || len(doc) != 1 {
		return "", nil, &ValueError{Problem: fmt.Sprintf("%s takes an array of kinds, such as [\"publish\", \"cloud\"], got %q; nothing was written", AskKindsKey, text)}
	}
	kinds, problem := decodeAskKinds(doc["v"])
	if problem != "" {
		return "", nil, &ValueError{Problem: problem + "; nothing was written"}
	}
	literal, value = askKindsValue(kinds)
	return literal, value, nil
}

func decodeAskKinds(raw any) (kinds asks.Set, problem string) {
	list, isList := raw.([]any)
	if !isList {
		return nil, AskKindsKey + " must be an array of kinds, got " + show(raw)
	}
	kinds = asks.Set{}
	for _, item := range list {
		name, isText := item.(string)
		if !isText {
			name = show(item)
		}
		kind, known := asks.Named(name)
		if !known {
			return nil, AskKindsKey + ": " + asks.Unknown(name)
		}
		if kinds.Has(kind) {
			return nil, AskKindsKey + " names " + Quote(name) + " twice"
		}
		kinds = kinds.With(kind)
	}
	return kinds, ""
}
