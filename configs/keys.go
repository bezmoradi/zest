package configs

import (
	"bytes"
	"errors"
	"io/fs"
	"slices"
	"strings"
)

const keysKey = "ui.keys"

type KeySetting struct {
	Name string
	Key  string
}

func (c *Config) applyKeys(path string, src Sources) error {
	c.Keys = slices.Clone(src.OwnKeys)
	d := &userDecoder{path: path}
	if c.User.Keys != nil {
		table, isTable := c.User.Keys.(map[string]any)
		if !isTable {
			return refusedKey(keysKey, d.err("%s must be a table, such as [%s], got %s", keysKey, keysKey, show(c.User.Keys)))
		}
		if err := c.chooseKeys(d, table); err != nil {
			return err
		}
	}
	setting, problem := src.CheckKeys(c.CommandsKey, c.Keys)
	if problem != nil {
		return refusedKey(setting, d.err("%v", problem))
	}
	return nil
}

func (c *Config) chooseKeys(d *userDecoder, table map[string]any) error {
	names := make([]string, len(c.Keys))
	for i, own := range c.Keys {
		names[i] = own.Name
	}
	if unknown, found := unknownKey(table, names...); found {
		return refusedKey(keysKey+"."+unknown, d.keys(keysKey, table, names...))
	}
	for i, name := range names {
		raw, set := table[name]
		if !set {
			continue
		}
		key, isText := raw.(string)
		if !isText {
			return refusedKey(keysKey+"."+name, d.err("%s.%s must be a string, got %s", keysKey, name, show(raw)))
		}
		c.Keys[i].Key = key
	}
	return nil
}

func refusedKey(key string, err error) error {
	if refused, ok := errors.AsType[*UserConfigError](err); ok {
		refused.key = key
	}
	return err
}

func (src Sources) withWayBack(err error) error {
	refused, ok := errors.AsType[*UserConfigError](err)
	if !ok || refused.key == "" {
		return err
	}
	data, readErr := readUserFile(refused.Path)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	link := "; "
	if strings.HasSuffix(refused.Problem, "?") {
		link = " "
	}
	if without, editErr := editValue(data, strings.Split(refused.key, "."), nil); editErr != nil || bytes.Equal(without, data) {
		return userError(refused.Path, "%s%s`zest config unset` can't take it back: edit %s by hand", refused.Problem, link, refused.Path)
	}
	return userError(refused.Path, "%s%s`%s` takes it back", refused.Problem, link, src.UnsetCommand(refused.key))
}

func (src Sources) holdsWrongKey(key string) (bool, error) {
	if key != keysKey && !strings.HasPrefix(key, keysKey+".") {
		return false, nil
	}
	paths, err := Locate(src)
	if err != nil {
		return false, err
	}
	path := paths.UserConfig()
	data, err := readUserFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, userError(path, "%v", err)
	}
	doc, err := decodeDoc(path, data)
	if err != nil {
		return false, err
	}
	value, held := lookup(doc, strings.Split(key, "."))
	_, isTable := value.(map[string]any)
	return held && !isTable, nil
}

func (c Config) keySettings() []Setting {
	settings := make([]Setting, len(c.Keys))
	for i, own := range c.Keys {
		settings[i] = Setting{Key: keysKey + "." + own.Name, Value: Quote(own.Key)}
	}
	return settings
}
