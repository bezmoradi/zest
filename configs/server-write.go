package configs

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

var chosenModel = []string{"model", "id"}

type fieldChange struct {
	parts   []string
	literal *string
}

func fieldTo(literal string, parts ...string) fieldChange {
	return fieldChange{parts: parts, literal: &literal}
}

func knownModel(name, model string, known ServerModel) []fieldChange {
	own := []string{providerTable, name, ServerModelsField, model}
	var changes []fieldChange
	if known.Format != "" {
		changes = append(changes, fieldTo(Quote(known.Format), append(slices.Clone(own), ServerFormatField)...))
	}
	if known.Window > 0 {
		changes = append(changes, fieldTo(strconv.Itoa(known.Window), append(slices.Clone(own), ServerWindowField)...))
	}
	return changes
}

func SaveServer(ctx context.Context, src Sources, name, address, model string, known ServerModel) error {
	table := []string{providerTable, name}
	return changeServer(ctx, src, name, func(user User) ([]fieldChange, error) {
		if _, taken := user.Providers[name]; taken {
			return nil, &KeyError{Problem: providerPrefix + name + " is in the config file already"}
		}
		return append([]fieldChange{
			fieldTo(Quote(address), append(slices.Clone(table), baseURLField)...),
			fieldTo(Quote(model), append(slices.Clone(table), ServerModelField)...),
		}, knownModel(name, model, known)...), nil
	})
}

func SaveServerModel(ctx context.Context, src Sources, name, model string) error {
	return changeServer(ctx, src, name, func(User) ([]fieldChange, error) {
		return []fieldChange{
			fieldTo(Quote(model), providerTable, name, ServerModelField),
			{parts: chosenModel},
		}, nil
	})
}

func SaveModelFacts(ctx context.Context, src Sources, name, model string, known ServerModel) error {
	return changeServer(ctx, src, name, func(User) ([]fieldChange, error) {
		return knownModel(name, model, known), nil
	})
}

func changeServer(ctx context.Context, src Sources, name string, choose func(user User) ([]fieldChange, error)) error {
	paths, err := Locate(src)
	if err != nil {
		return err
	}
	path := paths.UserConfig()
	var changes []fieldChange
	return changeUser(ctx, src, path, providerPrefix+name, func(data []byte, old User, _ bool) (_ []byte, err error) {
		if changes, err = choose(old); err != nil {
			return nil, err
		}
		for _, change := range changes {
			if data, err = candidate(path, data, change.parts, change.literal); err != nil {
				return nil, err
			}
		}
		return data, nil
	}, func(_ User, data []byte) error {
		return holdsServer(src, paths, name, data, changes)
	})
}

func holdsServer(src Sources, paths Paths, name string, data []byte, changes []fieldChange) error {
	path := paths.UserConfig()
	cfg, err := loadable(src, paths, path, data)
	if err != nil {
		return err
	}
	if src.Startable != nil && cfg.Provider == name {
		if refused := src.Startable(strings.Join(chosenModel, "."), true, cfg); refused != nil {
			return refused
		}
	}
	doc, err := decodeDoc(path, data)
	if err != nil {
		return err
	}
	for _, change := range changes {
		got, held := lookup(doc, change.parts)
		if held != (change.literal != nil) || held && written(got) != *change.literal {
			return notExactly(providerPrefix + name)
		}
	}
	return nil
}

func written(value any) string {
	if text, isText := value.(string); isText {
		return Quote(text)
	}
	return fmt.Sprint(value)
}

func RemoveServer(ctx context.Context, src Sources, name string) error {
	paths, err := Locate(src)
	if err != nil {
		return err
	}
	path, key := paths.UserConfig(), providerPrefix+name
	return changeUser(ctx, src, path, key, func(data []byte, old User, _ bool) ([]byte, error) {
		if old.Provider == name {
			return nil, &KeyError{Problem: name + " is the provider in use: choose another one first"}
		}
		return withoutTables(data, func(parts []string, _ bool) bool {
			return len(parts) >= 2 && parts[0] == providerTable && parts[1] == name
		}, func() error {
			return &EditError{Problem: key + " isn't written as a [" + key + "] table"}
		})
	}, func(_ User, data []byte) error {
		cfg, err := loadable(src, paths, path, data)
		if err != nil {
			return err
		}
		if _, held := cfg.User.Providers[name]; held {
			return notExactly(key)
		}
		return nil
	})
}

func withoutTables(data []byte, match func(parts []string, array bool) bool, none func() error) ([]byte, error) {
	blocks, err := tableBlocks(data, match)
	if err != nil {
		return nil, err
	}
	if len(blocks) == 0 {
		return nil, none()
	}
	var b bytes.Buffer
	last := 0
	for _, block := range blocks {
		b.Write(data[last:block[0]])
		last = block[1]
	}
	b.Write(data[last:])
	if last == len(data) {
		return append(bytes.TrimRight(b.Bytes(), "\n"), '\n'), nil
	}
	return b.Bytes(), nil
}

func tableHeader(table []string) string {
	parts := make([]string, 0, len(table))
	for _, part := range table {
		parts = append(parts, tomlKey(part))
	}
	return "[" + strings.Join(parts, ".") + "]"
}
