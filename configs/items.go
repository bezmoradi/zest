package configs

import (
	"fmt"
	"slices"
	"strings"
)

const (
	ItemsKey  = "ui.items"
	itemsHint = "edit its [[ui.items]] tables in the config file by hand"
)

type Item struct {
	Name    string
	Command []string
}

func (d *userDecoder) items(ui map[string]any) error {
	raw, ok := ui["items"]
	if !ok {
		return nil
	}
	tables, err := d.entries(map[string]any{ItemsKey: raw}, ItemsKey)
	if err != nil {
		return err
	}
	for i, table := range tables {
		where := entryName(ItemsKey, i)
		if err := d.entryKeys(where, table, "name", "command"); err != nil {
			return err
		}
		name, err := d.requiredText(where, table, "name")
		if err != nil {
			return err
		}
		if j := slices.IndexFunc(d.user.Items, func(item Item) bool { return item.Name == name }); j >= 0 {
			return d.err("%s: name %q is already the name of %s", where, name, entryName(ItemsKey, j))
		}
		command, err := d.argv(where, table)
		if err != nil {
			return err
		}
		d.user.Items = append(d.user.Items, Item{Name: name, Command: command})
	}
	return nil
}

func checkItems(path string, user User, check func(name string) error) error {
	for i, item := range user.Items {
		if err := check(item.Name); err != nil {
			return userError(path, "%s: %v", entryName(ItemsKey, i), err)
		}
	}
	return nil
}

func itemsValue(c Config) string {
	items := make([]string, len(c.User.Items))
	for i, item := range c.User.Items {
		items[i] = fmt.Sprintf("{ name = %s, command = %s }", Quote(item.Name), quotedArray(item.Command))
	}
	return "[" + strings.Join(items, ", ") + "]"
}
