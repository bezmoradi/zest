package configs

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	ServerModelField  = "model"
	ServerFormatField = "api"
	ServerModelsField = "models"
	ServerWindowField = "context_window"
	baseURLField      = "base_url"
)

type ServerSettings struct {
	Model  string
	Format string
	Models map[string]ServerModel
}

type ServerModel struct {
	Format string
	Window int
}

func (s ServerSettings) Named() bool { return s.Model != "" }

func (s ServerSettings) FormatOf(model string) string {
	return cmp.Or(s.Format, s.Models[model].Format)
}

func (s ServerSettings) With(model string, known ServerModel) ServerSettings {
	models := maps.Clone(s.Models)
	if models == nil {
		models = map[string]ServerModel{}
	}
	models[model] = known
	s.Models = models
	return s
}

func (s ServerSettings) Windows() map[string]int64 {
	windows := make(map[string]int64, len(s.Models))
	for id, m := range s.Models {
		windows[id] = int64(m.Window)
	}
	return windows
}

func (c Config) serverSettings() []Setting {
	s := c.Server
	if !s.Named() {
		return nil
	}
	server := providerPrefix + c.Provider + "."
	settings := []Setting{
		{Key: server + ServerModelField, Value: Quote(s.Model)},
		{Key: server + ServerFormatField, Note: "unset: each model has its own"},
	}
	if s.Format != "" {
		settings[1] = Setting{Key: server + ServerFormatField, Value: Quote(s.Format)}
	}
	for _, id := range sortedKeys(s.Models) {
		own := server + ServerModelsField + "." + tomlKey(id) + "."
		if format := s.Models[id].Format; format != "" {
			settings = append(settings, Setting{Key: own + ServerFormatField, Value: Quote(format)})
		}
		if window := s.Models[id].Window; window > 0 {
			settings = append(settings, Setting{Key: own + ServerWindowField, Value: strconv.Itoa(window)})
		}
	}
	return settings
}

func (src Sources) isServer(name string) bool {
	return src.Server != nil && src.Providers[name] == nil && conversation.ServerNameProblem(name, nil) == ""
}

func (src Sources) withServers(path string, u User) (Sources, error) {
	known := sortedKeys(src.Providers)
	decoders := maps.Clone(src.Providers)
	for _, name := range sortedKeys(u.Providers) {
		if src.Providers[name] != nil {
			continue
		}
		if !src.isServer(name) {
			return Sources{}, userError(path, "[provider.%s] names neither a provider this Zest has nor a server of yours: %s%s", tomlKey(name), conversation.ServerNameProblem(name, nil), knownList(name, known))
		}
		if lacks := lackedFields(u.Providers[name]); len(lacks) > 0 {
			return Sources{}, userError(path, "[provider.%s] names neither a provider this Zest has nor a whole server of yours, which needs %s too%s", name, strings.Join(lacks, " and "), knownList(name, known))
		}
		decoders[name] = src.Server(name)
	}
	src.Providers = decoders
	return src, nil
}

func lackedFields(table map[string]any) []string {
	return slices.DeleteFunc([]string{baseURLField, ServerModelField}, func(field string) bool {
		return table[field] != nil && table[field] != ""
	})
}

func (src Sources) onlyNeeded(u User, name string) map[string]map[string]any {
	if !src.isServer(name) {
		return nil
	}
	table := u.Providers[name]
	return map[string]map[string]any{name: {baseURLField: table[baseURLField], ServerModelField: table[ServerModelField]}}
}

func (src Sources) savedServers() ([]string, error) {
	paths, err := Locate(src)
	if err != nil {
		return nil, err
	}
	path := paths.UserConfig()
	data, err := readUserFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, userError(path, "%v", err)
	}
	doc, err := decodeDoc(path, data)
	if err != nil {
		return nil, err
	}
	tables, ok := lookup(doc, []string{providerTable})
	if !ok {
		return nil, nil
	}
	named, isTable := tables.(map[string]any)
	if !isTable {
		return nil, nil
	}
	return slices.DeleteFunc(sortedKeys(named), func(name string) bool {
		_, isTable := named[name].(map[string]any)
		return !isTable || !src.isServer(name)
	}), nil
}

func (src Sources) serverOf(key string) (string, bool) {
	rest, ok := strings.CutPrefix(key, providerPrefix)
	if !ok {
		return "", false
	}
	name, _, found := strings.Cut(rest, ".")
	return name, found && src.isServer(name)
}

func (src Sources) checkServerKey(name, key, command string) error {
	servers, err := src.savedServers()
	if err != nil {
		return err
	}
	if !slices.Contains(servers, name) {
		return unknownKeyError(src, key, command)
	}
	own := src.settableKeys([]string{name})
	if slices.Contains(own, key) {
		return nil
	}
	models := providerPrefix + name + "." + ServerModelsField
	if key == models || strings.HasPrefix(key, models+".") {
		hint := "choose the model with `/model`, or edit the file by hand"
		if command == getCommand {
			hint = "`zest config show` prints it"
		}
		return &KeyError{Problem: models + " holds what Zest knows about each model of the server, and a model's name can hold dots: " + hint, own: []string{hint}}
	}
	if near, ok := conversation.Closest(key, own); ok {
		return keyErrorf("unknown key %q; did you mean %q? `zest config show` lists every key", key, near)
	}
	return unknownKeyError(src, key, command)
}
